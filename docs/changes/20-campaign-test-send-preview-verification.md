# 20. Campaign test-send preview gate — verification

## Summary

Verify the guarded test-send preview flow added in
[19-campaign-test-send-preview-gate.md](19-campaign-test-send-preview-gate.md)
and record the Milestone 8 implementation ledger.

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

## Documentation

- Extended `docs/changes/18-campaign-automatic-review-design.md` with the
  Milestone 8 behavior, safety boundaries, test coverage, validation results
  and remaining limitations.

## Validation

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

## Remaining limitations

- `CAMPAIGN_REVIEW_TEST_ENABLED` stays disabled by default; the legacy path is
  unchanged when it is off.
- An `uncertain` delivery and a claim that was never advanced are terminal for
  the idempotency key. The operator runbook added in
  [21-campaign-test-send-edge-timeout-and-recovery.md](21-campaign-test-send-edge-timeout-and-recovery.md)
  resolves them manually; there is no audited admin API.
