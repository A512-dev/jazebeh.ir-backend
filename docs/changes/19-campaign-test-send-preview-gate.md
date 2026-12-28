# 19. Campaign test-send preview gate — implementation and verification

## Summary

The gated preview path used by `POST /api/v1/campaigns/:uuid/test-send` is
enabled only when `CAMPAIGN_REVIEW_TEST_ENABLED` is on. The legacy best-effort
path remains unchanged when the flag is off. This note consolidates the
implementation, verification and edge-timeout records for Milestone 8; the
milestone history remains in
[18-campaign-automatic-review-design.md](18-campaign-automatic-review-design.md).

## Behavior

- Every gated request must present a bounded `Idempotency-Key` (128 characters,
  not bytes).
- The flow claims one `campaign_review_preview_attempts` row per customer and
  key before preview preparation or provider work. The claim freezes the
  campaign UUID, normalized recipient, campaign-spec fingerprint and input
  snapshot.
- Preparation renders the exact test body, the fake short link and the billed
  factors. The review runs against that exact body and never writes a regular
  campaign review, campaign status, approval progress or notification row.
- Delivery is allowed only after a completed review returns `approved` with a
  complete score. The repository's `ClaimDelivery` transition is single use.
- Immediately before claiming delivery, the flow reloads the campaign and
  compares its identity, sendable status, and request fingerprint with the
  attempt. If inputs changed during review, the completed review is invalidated
  with a technical diagnostic and the preview is not sent; retries cannot
  revive that attempt.
- A failure before contact or a definitive provider rejection records `failed`.
  An ambiguous response after contact records `uncertain`. Both outcomes replay for the same key.
- Duplicate requests replay the stored outcome. A key reused with a changed
  campaign, recipient or campaign specification returns an idempotency
  conflict.
- The customer-wide cooldown remains in force for the gated path. A terminal
  attempt for one key therefore requires a new idempotency key after the
  cooldown has elapsed.

## Code changes

- Added the preview orchestration, fingerprint, preparation and delivery
  state machine in `business_flow/campaign_test_send_preview.go`.
- Added `CampaignReviewPreviewFlow` and the exact-body review implementation in
  `business_flow/campaign_review_flow.go`.
- Added guarded preparation, review and delivery transitions to
  `repository/campaign_review_repository.go`.
- Wired the gate and preview repository through `main.go`, campaign-flow fields
  and the handler. Responses now expose `review_id`, `review_result` and
  `duplicate`; stable preview errors map to 400, 409, 422, 429, 502 and 503.
- Regenerated the Swagger output for the conditional header, response fields
  and error statuses.
- Added a route-specific `location ~ ^/api/v1/campaigns/[^/]+/test-send$`
  block to `docker/nginx/sites-available/yamata-beta.conf` and
  `docker/nginx/sites-available/staging.conf.template`. The 300-second
  connect/send/read budget is ordered before the shorter general campaign
  route.
- Extended `scripts/test_staging_edge_config.py` to assert the directive on
  both templates and verify the specific route is evaluated before the general
  `campaigns/[^/]+$` route.

## Safety notes

- The flag remains disabled by default.
- Provider dispatch in the gated path is synchronous with a detached 60-second
  timeout so the final delivery state can be persisted.
- An accepted provider call whose delivery state cannot be persisted returns
  success with a warning instead of inviting a duplicate send.
- Audit writes are best effort and tolerate a nil audit repository.
- `CAMPAIGN_REVIEW_TEST_TIMEOUT` must stay below the 300-second route-specific
  proxy budget and below the server write timeout. Operators raising it must
  raise the Nginx route and relevant server timeouts together.

## Tests added

- `business_flow/campaign_test_send_preview_test.go`
  - Campaign-spec fingerprint normalization and change detection.
  - Required and bounded idempotency keys.
  - Preparation round trips that preserve the exact body and billed factors.
  - Stored-outcome replay for accepted, blocked and uncertain attempts.
  - Preparation failure and review failure/invalid result are terminal without
    a review or delivery claim.
  - An approved complete review claims delivery once, sends once, and a replay
    returns the stored duplicate.
  - Campaign edits during review invalidate the completed approval and stop
    before the guarded delivery claim.
  - Provider errors are classified as `failed` before contact and `uncertain`
    after provider code is entered.
  - Failed delivery is recorded once and never resent; approved but incomplete
    reviews never deliver; blocked delivery is stable; SMS parts use the exact
    delivered body without adding the opt-out suffix twice.
- `business_flow/campaign_test_send_cooldown_test.go`
  - The customer-wide cooldown uses an atomic SET-NX claim and falls back to
    the requested TTL when TTL lookup is unavailable.
  - With the preview flag disabled, the legacy path still sends without an
    idempotency key, writes its audit record, claims no preview attempt, and
    enforces the existing cooldown.
- `repository/campaign_review_repository_integration_test.go`
  - Added the `preview transitions are guarded and single use` subtest. It
    races two claims for the same customer/key and verifies one winner and one
    `ErrCampaignReviewPreviewAttemptExists`; then rejects repeated preparation,
    review and delivery claims, rejects an invalid delivery record, and
    persists `uncertain` delivery while preserving approved review facts.
  - Added coverage that changed inputs invalidate a completed review and make
    a later delivery claim fail while preserving the approved result for audit.
- `scripts/test_staging_edge_config.py`
  - Asserts the 300-second send/read directives in both Nginx templates and
    that the `/test-send` location is evaluated before the general campaign
    route.

## Documentation updates

- Recorded the Milestone 8 behavior, tests, edge timeout, validation and
  remaining manual-only recovery limitation in
  [18-campaign-automatic-review-design.md](18-campaign-automatic-review-design.md).
- Corrected the configuration guides to say review and preview are implemented
  but remain disabled pending deployment verification.

## Validation

- Follow-up stale-input guard: focused preview tests and their race-enabled run
  pass; the business-flow and handler packages compile. The PostgreSQL
  integration test command skipped because
  `YAMATA_CAMPAIGN_REVIEW_TEST_POSTGRES_DSN` is not set in this environment.
- `make graphify-update`: pass after the indexed Go changes.
- `go build ./...`, `go vet` on the changed packages, `gofmt` on edited Go
  files and `git diff --check`: pass.
- `go test ./business_flow/... ./repository/... -count=1`: pass.
- `make ci-test-unit` (`go test -race` for DTO, middleware, scheduler and
  business-flow packages): pass.
- `go test ./models/... ./app/services/... ./app/handlers/... ./config/...
  -count=1`: pass.
- Focused preview/cooldown tests with `-race`: pass.
- `TestCampaignReviewRepositoryIntegration -race` against the development
  PostgreSQL server: pass, including the new guarded-transition subtest.
- `python3 -m unittest scripts/test_staging_edge_config.py -v`: pass (5 tests).
- `nginx -t` could not run in this environment because neither `nginx` nor
  `openresty` is installed; the edge-config test verifies the directive and
  ordering instead.

## Remaining limitations

- `CAMPAIGN_REVIEW_TEST_ENABLED` stays disabled by default; the legacy path is
  unchanged when it is off.
- An `uncertain` delivery and a claim that was never advanced are terminal for
  the idempotency key. Recovery is manual and ticket-driven; there is no
  audited admin API.
- No automatic lease recovery exists for a process crash after a claim. A stale
  pre-provider attempt is abandoned rather than re-driven, and `delivery_state`
  is never reset to `not_started`.
- A terminal attempt always requires a new idempotency key; the existing row is
  retained for audit.
- Admin review APIs, summary diagnostics and final deployment verification
  remain for milestones 9–10.
