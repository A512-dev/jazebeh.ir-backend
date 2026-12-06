# 04 — Transaction invoice Part 2 database and models

## Goals for this step

- Add the next ordered up/down migrations for transaction invoices and ordered line items.
- Register both migration files in the aggregate migration runners.
- Store invoice numbers from a never-recycled global PostgreSQL sequence and enforce one active invoice per transaction with a partial unique index.
- Represent signed whole-toman amounts and exact decimal quantities without floating-point conversion.
- Add Go models and repository methods for atomic creation, active lookup, atomic content/line replacement, and soft deletion.
- Keep invoice number and transaction association immutable during updates.

## What changed

### Database schema

- Added `migrations/0176_create_transaction_invoices.sql`.
- Added `migrations/0176_create_transaction_invoices_down.sql`.
- Added sequence `transaction_invoice_number_seq` with `BIGINT`, increment one, and `NO CYCLE`.
- Added `transaction_invoices` with:
  - `BIGSERIAL` primary key;
  - unique generated `BIGINT` invoice number;
  - `transaction_id` foreign key to `transactions(id)`;
  - created, updated, and soft-delete timestamps;
  - nullable Jalali date text slot;
  - nullable seller, buyer, bank, and account fields;
  - nullable signed `BIGINT` service subtotal, tax, charges, and payable total.
- Added `transaction_invoice_items` with an invoice foreign key, positive one-based position, nullable draft content, PostgreSQL `NUMERIC` quantity, signed `BIGINT` money fields, and unique `(invoice_id, position)` ordering.
- Economic numbers are intentionally out of scope for now: `seller_economic_number` and `buyer_economic_number` are not stored in this version.
- Line-item `unit` defaults to `unit` when omitted, and `unit_price` defaults to `1,000,000` tomans when omitted.
- `line_total` stores the calculated line amount: quantity multiplied by unit price, rounded to a whole toman, minus the discount amount.
- Added the partial unique index `uk_transaction_invoices_active_transaction_id` on `transaction_id` where `deleted_at IS NULL`.
- The down migration drops line items, invoices, and the sequence. It does not recycle numbers in the normal soft-delete path.

### Migration registration

- Registered `0176_create_transaction_invoices.sql` at the end of `migrations/run_all_up.sql`.
- Registered `0176_create_transaction_invoices_down.sql` at the beginning of `migrations/run_all_down.sql`.
- The migration manifest validator reports 178 up files, with the new migration as the final entry; both new includes occur exactly once.

### Go models

- Added `models.TransactionInvoice` in `models/transaction_invoice.go`.
- Added `models.TransactionInvoiceItem` in the same file.
- Invoice money fields use `*int64`, preserving signed whole-toman values and distinguishing SQL `NULL` from zero.
- Invoice dates and item quantities use nullable strings. Dates are reserved for validated `YYYY-MM-DD` Jalali values; quantities are persisted through PostgreSQL `NUMERIC` and are not converted through `float`.
- Item positions are assigned by repository array order as one-based row numbers.

### Repository

- Added `repository.TransactionInvoiceRepository` and `TransactionInvoiceRepositoryImpl`.
- `Create` inserts the invoice and line items atomically and lets PostgreSQL supply the invoice number.
- `ByTransactionID` returns only the active invoice and preloads items ordered by position; normal GORM soft-delete behavior hides deleted invoices.
- `UpdateWithItems` updates only invoice content fields and replaces the complete ordered item collection in one transaction. It does not update `invoice_number` or `transaction_id`.
- `SoftDelete` sets `deleted_at` and releases the active-transaction partial-index slot while retaining the invoice number and item history.
- Repository methods honor an existing repository transaction context and avoid opening a nested transaction.

## Checks performed

- `gofmt` completed for the new Go files.
- `GOCACHE=/tmp/jazebeh-go-cache go test ./models ./repository` passed.
- `GOCACHE=/tmp/jazebeh-go-cache go vet ./models ./repository` passed.
- `git diff --check` passed.
- Migration manifest registration was checked: both `0176` includes are present exactly once.
- `make graphify-update` completed and refreshed the code graph after indexed source changes. The graph HTML export also completed offline.

## Database checks unavailable

- The configured non-Docker development PostgreSQL is `127.0.0.1:5432/yamata_development`, but the installed `18/main` cluster is stopped. This sandbox cannot start it as the cluster owner (`nobody`) and cannot use `sudo` because no-new-privileges is enabled.
- A temporary PostgreSQL cluster under `/tmp` was attempted for an isolated check, but local PostgreSQL startup/socket access is blocked by the sandbox. No configured or temporary database was modified.
- Consequently, the following checks remain pending: applying and rolling back `0176` against PostgreSQL; proving the active duplicate rejection; proving replacement after soft deletion; and proving sequence values continue increasing across deletion.
- The full repository test command was also attempted with a writable temporary Go cache. Affected packages passed, but unrelated existing tests in `app/handlers` and `app/scheduler` failed because sandbox network binding for `httptest` IPv6 listeners is prohibited.

## Handoff to Part 3

Part 3 can begin after confirmation. It should add invoice-specific request/response types, Tehran Jalali defaults, customer buyer defaults, exact decimal calculation rules, optional-field semantics, and calculation override/recalculation behavior on top of this schema and repository layer.
