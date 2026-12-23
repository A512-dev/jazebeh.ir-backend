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

## Assignment flow

- Added request and response DTOs and a flow for listing, assigning,
  deassigning and clearing customer line assignments.
- Batch items are processed independently in input order, including duplicate,
  missing-record and database-error outcomes. Repository errors are retained
  internally alongside per-item results.
- List pagination defaults to page 1 and 50 items, caps page size at 100 and
  rejects overflowing offsets. Clear responses use `removed_count`.
- Added focused flow tests. Tests and Graphify were not run for this batch at
  the user's request.

## Assignment HTTP endpoints

- Wired list, batch assign, batch deassign and clear-by-customer handlers to the
  existing admin authentication and authorization middleware.
- Validates input and pagination, returns ordered batch results with HTTP 200
  even when individual items have internal errors, and maps clear errors to 404
  or 500. Clear responses report `removed_count`.
- Added handler coverage. Tests and Graphify were not run at the user's request.

## Assignment authorization

- Granted the dedicated assignment permission to all existing admin roles while
  retaining account loading, active checks and explicit permission denies.
- Mapped the assignment routes through the central route registry using the
  standard method+prefix matching used by every other admin route; the DELETE
  prefix covers both batch deassign and the single customer clear path.
  Inventory permissions remain unchanged.
- Added authorization and route coverage. Focused authorization and route tests
  passed, and Graphify was refreshed.

## API reference

All four routes require an authenticated, active admin with the dedicated
`line-number-assignment:manage` permission; inventory permissions are separate.

- `GET /api/v1/admin/line-number-assignments` accepts optional `customer_id`,
  `line_number_id`, `is_active`, `page` and `page_size` query parameters and
  returns `items`, `page`, `page_size` and `has_more`.
- `POST /api/v1/admin/line-number-assignments` accepts an `items` array of
  customer and line ID pairs. Each result is `assigned`, `already_assigned`,
  `customer_not_found`, `line_number_not_found` or `internal_error`.
- `DELETE /api/v1/admin/line-number-assignments` accepts the same request body;
  successful outcomes are `deassigned` or `already_deassigned`.
- `DELETE /api/v1/admin/line-number-assignments/{customer_id}` removes every
  assignment for the customer and returns `customer_id` and `removed_count`.
  A missing customer returns 404; database failures return 500.

Batch results preserve request order and are returned with HTTP 200 after
processing, including when a pair has an `internal_error`. Invalid bodies,
zero IDs, invalid filters and invalid pagination return 400. The generated
Swagger files include only the new assignment paths and schemas from the
regenerated output; unrelated generated changes were omitted. The JSON and YAML
artifacts were parsed to check their syntax. Tests and Graphify were not run at
the user's request.

## Scheduled delivery follow-up

- Recorded a possible dispatch-time assignment and active-status check in the
  existing TODO list. No dispatch behavior was changed.
- Added scheduler provider-resolution tests for inactive lines, missing-line
  fallback and lookup errors. Tests and Graphify were not run at the user's
  request.
