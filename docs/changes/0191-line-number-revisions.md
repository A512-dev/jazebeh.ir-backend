# 0191 Line number revisions

Status: implementation complete; the full test suite has an unrelated invoice handler failure described below. Deploy migration 0191 together with the application version that writes revisions.

The migration creates a snapshot table and backfills revision 1 while preserving existing line IDs and customer assignments. Existing overwritten values cannot be recovered. Rolling back deletes revision history.

Revisions increment only for changes to price factor, provider, usage type, or smart-targeting color selection. Name, priority and active-status changes update the current snapshot; past snapshots remain unchanged. Customers and campaigns use the current line.

## Batch 1 — Database and model

Added `models/line_number_revision.go`, migration 0191 and its rollback, and registered both migrations in the manifests and migration guide. The unique `(line_number_id, revision)` constraint provides the history index. The rollback deletes revision history.

Validation: `go test ./models` passed. Applied migration 0191 to an isolated PostgreSQL 18 instance with a representative existing inactive line and customer assignment; revision 1 retained the line ID, UUID, active state, assignment and price factor. A duplicate revision insert was rejected by the unique constraint.

Next: Batch 2, transactional repository operations and integration tests. The isolated test server uses a temporary cluster on port 55439.

## Batch 2 — Repository transactions

Added transactional initial snapshots, locked partial updates, ordered atomic batch updates and revision retrieval in the line repository. The create-or-update and price-factor flows now pass partial updates so concurrent changes do not overwrite unrelated fields. Duplicate creation is detected and the flow retries against the existing line. The line and assignment read queries continue to use the stable current row.

Validation: `go test ./business_flow ./repository` passed. `TestLineNumberRevisionPostgres` passed against the isolated PostgreSQL 18 instance, covering initial creation, duplicate creation, all revision-triggering fields, precision, inactive customer reads, batch rollback, duplicate batch IDs and concurrent updates.

## Batch 3 — Admin history flow

Added the revision response DTO and `AdminLineNumberFlow.ListRevisions`, including unknown-line handling. Existing admin write flows were adapted in batch 2 to submit partial updates. Customer and campaign reads continue to use the current `line_numbers` row; the smart-targeting SQL join is unchanged.

Validation: `go test ./business_flow ./repository` passed, including history mapping and unknown-line tests. The PostgreSQL coverage recorded in batch 2 checks current customer access and concurrent updates.

## Batch 4 — Admin HTTP endpoint

Added `GET /api/v1/admin/line-numbers/{uuid}/revisions` with UUID validation and 404 for unknown lines. The existing GET line-number prefix already grants `PermissionLineNumberRead` to this route; a permission test covers the concrete path. Added handler tests and generated Swagger with `make swag` using a writable Go cache. Reviewed the generated route and DTO changes.

Validation: the focused revision handler test, `go test ./app/router ./app/authorization`, and Swagger generation passed. The full `go test ./app/handlers` run failed in the unrelated existing `TestTransactionInvoiceHandlers/invalid_invoice_number` case (HTTP 200 instead of 400).

## Batch 5 — Final verification

Fixed `SaveBatch` to participate in an existing transaction; the PostgreSQL integration test verifies that an enclosing rollback removes both the line and its initial snapshot. The migration down script was tested against the temporary database and retained the original line and customer assignment while dropping revision history.

Validation: `go test ./repository ./business_flow ./app/router ./app/authorization` and the focused revision handler test passed. The PostgreSQL revision integration test passed. `go test ./...` passed every package except `app/handlers`, where the unrelated `TestTransactionInvoiceHandlers/invalid_invoice_number` returned HTTP 200 instead of 400. Swagger was regenerated and reviewed. `make graphify-update` refreshed the code graph. No further line-revision implementation work is pending; investigate the separate invoice test failure before relying on a fully green suite.
