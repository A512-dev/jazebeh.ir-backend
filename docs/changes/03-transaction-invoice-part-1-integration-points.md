# 03 — Transaction invoice Part 1 integration points

## Goals for this step

- Confirm the existing transaction model, payment-admin flow, transaction repository, authorization registry, router, customer fields, migration conventions, and numeric/date dependencies.
- Find every current read and write path for `customer_invoice_uuid`, including the transaction attachment flow and deposit-receipt approval flow.
- Record the database transaction and lock behavior of each relevant path.
- Verify that the public API uses transaction UUIDs while persistence updates the numeric transaction ID.
- Preserve the working tree and make no application, model, migration, or API changes in this step.

## What changed in this step

Only this Part 1 change note was added. No source code, migration, generated API documentation, or configuration was changed.

The working tree was clean before inspection. The latest numbered change note was `02-deposit-receipt-notes.md`; the next note is therefore `03`. The current migration head is `0175_add_note_to_deposit_receipts.sql`.

## Confirmed integration points

### Transaction and customer data

- `models.Transaction` is `models/transaction.go:49`. Its persistence identity is numeric `ID uint`; its external lookup identity is `UUID uuid.UUID`. It stores the transaction amount as an unsigned integer in tomans and stores metadata as JSONB. Transactions are soft-deleted with `DeletedAt`.
- `models.Customer` is `models/customer.go:10`. Relevant buyer defaults are `CompanyName`, `NationalID`, `CompanyPhone`, `CompanyAddress`, `PostalCode`, `RepresentativeFirstName`, `RepresentativeLastName`, and `RepresentativeMobile`.
- The transaction model has a `Customer` relation, but the invoice work must keep invoice content separate and must not update either transaction or customer records except for the existing external metadata-link path being reviewed for exclusivity.

### Transaction UUID versus numeric ID

- The existing admin request is `dto.AdminAddInvoiceToTransactionRequest` in `app/dto/payment_dto.go:286`; it accepts `transaction_uuid` as a UUID string.
- `PaymentFlowImpl.AddInvoiceToTransaction` validates and resolves that string with `TransactionRepository.ByUUID` at `business_flow/payment_admin_flow.go:664-689`.
- `TransactionRepository.ByUUID` queries the `uuid` column in `repository/transaction_repository.go:67-80`.
- After resolving the row, the write calls `TransactionRepository.UpdateMetadata(txCtx, trx.ID, ...)` at `business_flow/payment_admin_flow.go:715-724`; `UpdateMetadata` persists by numeric `id` in `repository/transaction_repository.go:88-99`.
- Therefore the existing API contract uses transaction UUIDs while persistence uses the numeric transaction ID, as required for the new invoice API.

### Current `customer_invoice_uuid` reads and writes

| Path | Location | Behavior | Transaction and lock state |
| --- | --- | --- | --- |
| Attach an issued external invoice to a transaction | `business_flow/payment_admin_flow.go:653-728` | Active write: loads transaction metadata, rejects a different existing UUID, assigns `meta["customer_invoice_uuid"]`, and writes the JSON metadata. | Wrapped in `repository.WithTransaction` (`business_flow/payment_admin_flow.go:683`), which begins/commits a GORM transaction (`repository/base.go:310-335`). `ByUUID` is an ordinary read; no `SELECT FOR UPDATE`, explicit transaction-row lock, or other lock is currently taken before the check/write. |
| Carry an existing external UUID into the resulting transaction metadata | `business_flow/payment_flow.go:969-985` | Reads `m["customer_invoice_uuid"]` from payment-request metadata and copies it into the transaction metadata created by the payment callback. This is propagation of an already-present value, not a separate admin-link request. | The surrounding payment callback performs its own payment transaction work, but this inspection found no shared transaction-row lock specifically protecting the new-invoice/external-link decision. |
| Read for transaction history/admin response | `business_flow/payment_flow.go:1548` and `business_flow/payment_admin_flow.go:1112-1124, 1092-1100` | Reads the metadata value and exposes it as `CustomerInvoiceUUID`; no write. | Read-only. |
| Deposit-receipt approval | `business_flow/payment_admin_flow.go:778-917` | No active `customer_invoice_uuid` write exists today. The request field, validation, advisory-lock call, duplicate check, metadata assignment, and audit interpolation are commented out at lines `792-825` and `866`, `912-913`, `931`, and `950`. Approval currently writes deposit-receipt/payment-request metadata without this field. | Approval is wrapped in `repository.WithTransaction` at line `799`, but the receipt lookup is not row-locked and no transaction-row lock is taken. The intended `LockCustomerInvoiceUUID` call is commented out. |
| Deposit-receipt invoice helpers | `repository/payment_request_repository.go:290-309` | `LockCustomerInvoiceUUID` uses a transaction-scoped advisory lock keyed by the external UUID; `IsCustomerDepositInvoiceUUIDAlreadyLinked` checks approved deposit-receipt payment-request metadata. | These helpers exist but are not called by the current approval path. They lock by external UUID, not by the transaction row, so they are not yet the common lock required by the invoice exclusivity plan. |

The active direct write found by source search is `meta["customer_invoice_uuid"] = customerInvoiceUUID` in `business_flow/payment_admin_flow.go:715`. The callback path can also persist the same key when it propagates a value already present in payment-request metadata. The deposit-receipt approval path is a discovered latent/disabled writer rather than an active writer and must be handled explicitly when exclusivity is implemented.

### Admin route and authorization integration

- Admin payment routes are grouped under `/api/v1/admin/payments` and protected by admin authentication plus `AdminAuthorize()` in `app/router/routes.go:495-506`.
- The existing transaction external-invoice attachment endpoint is `POST /api/v1/admin/payments/transactions/invoice`.
- Its route permission is `PermissionPaymentInvoiceAttach` in `app/authorization/registry.go:39`; the permission catalog and default role mappings are in `app/authorization/roles.go:22-52, 71-102`.
- Deposit-receipt status approval is `POST /api/v1/admin/payments/deposit-receipts/status` and uses `PermissionPaymentReceiptReview`.
- New invoice CRUD routes will need matching route registrations and a deliberate existing permission bucket or a new invoice-specific bucket, following these conventions.

### Migration conventions

- The repository uses ordered PostgreSQL files with matching up/down files where rollback is safe. The migration README says the next unused ordinal after `0175` is `0176`.
- `migrations/run_all_up.sql` and `migrations/run_all_down.sql` are the aggregate runners. The up runner currently ends with `0175`; the down runner begins with the reverse `0175` entry but follows the checked-in canonical order, including historical exceptions.
- `scripts/migration-manifest.sh` validates the up manifest and rejects missing, duplicated, or incorrectly named entries. Deployment also has tracker-based pending migration tooling; this step did not modify any runner or tracker.

### Jalali date and exact decimal dependencies

- `go.mod` has no existing Jalali/Persian date package and no exact decimal package such as `shopspring/decimal`.
- Existing code uses `time.Time` and standard-library `math/big` in unrelated authentication/scheduler code; no existing invoice-ready Jalali or fixed-point decimal abstraction was found.
- Part 3 will therefore need an explicit dependency/design decision for Tehran Jalali dates and exact decimal quantities. No dependency was added in Part 1.

## Checks completed

- Graphify was built and queried for the payment, transaction, customer, authorization, router, migration, and invoice symbols. The HTML localization substep could not reach its external asset because DNS/network access was unavailable; the code graph and report were generated before that final localization failure.
- Direct source inspection confirmed all `customer_invoice_uuid` references outside generated documentation and identified the active writer, propagation reader/writer, read-only response mappings, and commented deposit-receipt approval path.
- Direct source inspection confirmed the existing transaction UUID-to-numeric-ID boundary and current transaction/lock behavior.
- No application code was changed in Part 1.
- PostgreSQL migration/application checks were intentionally not run because Part 1 is inspection-only and must not implement the migration yet.
- The Part 1 acceptance checks are satisfied: the external UUID read/write locations are recorded above, the UUID-to-numeric-ID boundary is confirmed, and the Part 1 implementation itself made no application-code changes.

## Handoff to Part 2

Part 2 can begin only after confirmation. It should add the `0176` invoice schema migration pair, register both files in the aggregate runners, add invoice and line-item models/repositories, and use a transaction-row lock strategy that can later be shared by invoice creation and every external UUID linking path.
