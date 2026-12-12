# 19. Campaign test-send preview gate — implementation

## Summary

Add the gated preview path used by `POST /api/v1/campaigns/:uuid/test-send`
when `CAMPAIGN_REVIEW_TEST_ENABLED` is on. The legacy best-effort path remains
unchanged when the flag is off.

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
- A provider failure before contact records `failed`; a failure after provider
  code is entered records `uncertain`. Neither state is retried automatically.
- Duplicate requests replay the stored outcome. A key reused with a changed
  campaign, recipient or campaign specification returns an idempotency
  conflict.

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

## Safety notes

- The flag remains disabled by default.
- Provider dispatch in the gated path is synchronous with a detached 60-second
  timeout so the final delivery state can be persisted.
- An accepted provider call whose delivery state cannot be persisted returns
  success with a warning instead of inviting a duplicate send.
- Audit writes are best effort and tolerate a nil audit repository.

## Follow-ups

- Add a route-specific Nginx timeout for `/test-send`; the 120-second preview
  budget can exceed the generic proxy timeout.
- Document an operator path for `uncertain` deliveries and for attempts claimed
  before any transition was recorded.
