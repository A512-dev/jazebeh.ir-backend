# Admin transaction invoice detach

The admin transaction list now returns `transaction_invoice_id` as the active structured invoice ID or `null`, alongside the existing optional uploaded-file UUID. The structured invoice document endpoint still uses the transaction UUID and requires `payment:invoice_attach`; the list continues to require `payment:read`.

`DELETE /api/v1/admin/payments/transactions/{transaction_uuid}/invoice` requires `payment:invoice_attach`. It removes the current uploaded-file association while preserving the file, financial data, and unrelated metadata. It returns `detached: false` for an already-empty association and reports conflicts for structured invoices, or invalid stored associations. Detach attempts reaching the flow produce one best-effort audit record.

Apply migration `0177_add_admin_detach_invoice_audit_action.sql` before deploying this backend. Its down migration is deliberately a no-op. Swagger was generated from the `github.com/swaggo/swag` v1.16.6 module.

Validation includes handler error mapping and null responses, real-router authorization, affected package tests, the race-enabled CI unit suite, and isolated PostgreSQL tests for replacement and duplicate detaches, malformed associations, large nested numbers, and list/detail invoice ID agreement. Further PostgreSQL coverage for commit failure, zero affected rows, all lock orderings, and comprehensive pagination/filter scenarios remains outstanding.

The detach request identifies only the transaction and removes its current uploaded invoice association; no invoice UUID or request body is required.

Detach auditing uses the shared admin audit helper, records one outcome per attempt, and logs audit persistence failures without changing the operation result. The flow implementation is in `business_flow/payment_admin_flow.go`.
