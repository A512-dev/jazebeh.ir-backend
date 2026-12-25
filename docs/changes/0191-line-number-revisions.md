# 0191 Line number revisions

Status: incomplete. Do not deploy the migration until revision writes and reads are implemented.

The migration creates a snapshot table and backfills revision 1 while preserving existing line IDs and customer assignments. Existing overwritten values cannot be recovered. Rolling back deletes revision history.

Next: implement transactional line creation and partial updates, revision listing, the admin endpoint and authorization, tests, Swagger generation, and Graphify refresh. Revisions should increment only for changes to price factor, provider, usage type, or smart-targeting color selection. Other changes update the current snapshot.

## Batch 1 — Database and model

Added `models/line_number_revision.go`, migration 0191 and its rollback, and registered both migrations in the manifests and migration guide. The unique `(line_number_id, revision)` constraint provides the history index. The rollback deletes revision history.

Validation: `go test ./models` passed. Applied migration 0191 to an isolated PostgreSQL 18 instance with a representative existing inactive line and customer assignment; revision 1 retained the line ID, UUID, active state, assignment and price factor. A duplicate revision insert was rejected by the unique constraint.

Next: Batch 2, transactional repository operations and integration tests. The isolated test server uses a temporary cluster on port 55439.
