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
  A dispatch-time access check is future work.
- Added `LINE_NUMBER_NOT_ASSIGNED` (403) and `LINE_NUMBER_UNAVAILABLE` (400)
  client errors, including mapping through `handleCampaignFlowError` and
  `CampaignTestPreviewError`.

## Assignment repository

- Added a dedicated repository for listing assignments with customer, line and
  active-status filters, ordered pagination, existence checks, insertion, single
  deletion and transactional customer-wide removal.
- Duplicate inserts use the customer/line unique constraint; other database
  failures are returned to callers. Inactive lines may be assigned.
- Added PostgreSQL integration coverage for filters, pagination, missing records,
  concurrent duplicates and removals.

Validation: focused customer-access business-flow tests passed. The repository
integration test compiled but was skipped because no PostgreSQL DSN was available;
starting an isolated PostgreSQL instance was blocked by the sandbox.
