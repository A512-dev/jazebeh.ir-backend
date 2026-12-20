# 36 Customer-scoped line numbers

Line numbers are scoped to each customer through the existing
`customer_line_numbers` assignment table. Existing customers and line numbers
are backfilled up to fixed ID cutoffs (including inactive lines); rows created
after the cutoff are not auto-assigned.

Changes:

- Uses the existing migration and `LineNumberRepository` customer access
  queries, which classify unavailable lines separately from unassigned lines.
- `GET /api/v1/line-numbers/active` now requires the authenticated customer and
  returns only active lines assigned to that customer while preserving the
  response shape.
- Campaign creation, update, finalization, cost calculation, both test-send
  paths, and Smart Targeting line-derived eligibility now validate that the
  sender is active and assigned to the owning customer before provider work.
- Test sends re-check assignment before synchronous dispatch and again inside
  asynchronous provider callbacks, so a revoked assignment cannot reach an SMS
  provider.
- The SMS scheduler retains its existing provider lookup and PayamSMS fallback.
  It does not re-check customer assignment or active status before dispatch;
  a campaign can therefore be sent after access is revoked or a line is disabled.
  A possible dispatch-time check is recorded in Arshia's TODO list.
- Added `LINE_NUMBER_NOT_ASSIGNED` (403) and `LINE_NUMBER_UNAVAILABLE` (400)
  client errors, including mapping through `handleCampaignFlowError` and
  `CampaignTestPreviewError`.

Validation: focused Go tests are reported with the review commit.
