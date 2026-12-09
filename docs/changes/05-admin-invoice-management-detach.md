# 05 Admin invoice management and audited detach

Commit 4: `Expose admin invoice management and audited detach`.

## API behavior

Use the existing admin authentication/authorization chain and `payment:invoice_attach` permission:

| Method | Path under `/api/v1/admin/payments` | Behavior |
|---|---|---|
| POST | `/transaction-invoices` | Create a structured invoice for a transaction UUID. |
| GET | `/transaction-invoices/{transaction_uuid}` | Return the active saved invoice as JSON. |
| PUT | `/transaction-invoices/{transaction_uuid}` | Edit mutable content and optionally replace items. |
| DELETE | `/transaction-invoices/{transaction_uuid}` | Soft-delete the structured invoice. |
| DELETE | `/transactions/{transaction_uuid}/invoice` | Detach the current uploaded-file association. |

Updates reject `invoice_number`, `transaction_id`, and `transaction_uuid`, including null and case variants. Malformed quantities/dates and amount overflow return 400, missing transactions/invoices return 404, and invoice conflicts return 409. Dates require the `YYYY-MM-DD` format; Jalali calendar validity is not checked. Economic-number fields are intentionally absent.

Admin transaction lists expose active `transaction_invoice_id` or null, alongside the existing uploaded-file UUID. Lists retain `payment:read`; structured invoice detail uses transaction UUID and the invoice permission. Optional/null/empty semantics and final calculations follow [note 04](04-transaction-invoice-calculations-lifecycle.md). Empty item responses use an array.

## Uploaded invoice detach and audit

Detach identifies only the transaction; it needs no body or invoice UUID. Remove only `customer_invoice_uuid`, preserving its uploaded file, unrelated JSON metadata, and financial values. Empty associations succeed with `detached: false`; structured invoices conflict and malformed stored associations fail. The implementation locks and rechecks the transaction before changing metadata.

Each attempt reaching the flow emits one best-effort audit outcome. `models/audit_log.go` adds the action constant; `business_flow/audit_logging.go` returns serialization/save errors. Detach logs audit persistence failures without changing the operation result. Migration 0179, supplied by the schema commit, must already be applied.

Previously, `logAdminAction` discarded JSON serialization and audit repository save errors. It now returns serialization errors without attempting a save, and returns the repository's save error to its caller. The detach flow reports either error in the application log while retaining the detach operation's result. Other existing callers continue to ignore the returned error, and a nil audit repository still returns nil without saving. Audit logging therefore remains best effort; a successful detach does not guarantee a saved audit record.

## Included files and documentation

Group the corresponding changes in `payment_admin_handler.go`, `payment_admin_flow.go`, payment DTOs, transaction/model list projections, authorization registry, router, repository targeted metadata removal, and `main.go`. Include admin handler/detach, audit, permission/middleware/router tests and applicable PostgreSQL assertions. Regenerate the three Swagger artifacts for these routes and typed item schemas; add only the admin assertions from the shared Swagger test at this stage.

## Recorded verification and limits

The implementation notes record passing focused package/handler tests, real-router authorization with token/admin test doubles, generated-schema assertions, the race-enabled unit suite, and builds. Isolated PostgreSQL tests exercised competing invoice/external-link attempts, increasing replacement numbers, post-delete eligibility, repeated detaches, invalid associations, preservation of large nested JSON numbers, and list/detail ID agreement.

Handler tests use flow stubs; a PostgreSQL-backed handler test was removed at the user's request. Comprehensive detach commit-failure/zero-row/filter/pagination and every lock ordering were not established by those checks. Verify the constructed commit against isolated PostgreSQL and rerun its relevant tests; this documentation consolidation performed no application tests.

## Verification on the regrouped branch

Pinned swag v1.16.6 regenerated the three API artifacts. The build and focused authorization/DTO/handler/middleware/router/business-flow tests passed. Isolated PostgreSQL lifecycle/exclusivity/detach and repository-backed flow checks passed. Shared receipt and payment-limit tests were adapted with the admin handler constructor.
