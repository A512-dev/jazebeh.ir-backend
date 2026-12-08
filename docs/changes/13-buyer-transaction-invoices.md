# 13. Buyer transaction invoice access

## Progress

| Patch | Status | Changes made | Validation | Next action / blocker |
|---|---|---|---|---|
| P00 | Complete | Created this resumable record; fixed behavior and ordered patches are captured below. | `git status --short`: clean before this file; `git diff --`: no existing diff. Related invoice notes reviewed. | P01: add shared transaction lock. |
| P01 | Complete | Added `LockTransactionForShare` using the active transaction context and a `FOR SHARE` query; added missing-context test. | `go test ./repository -run 'TestLockTransactionFor(Update|Share)RequiresTransaction' -count=1`: passed (required escalation because sandbox blocked Go cache). `go build ./...`: passed. | P02: customer-aware invoice flow; awaiting user confirmation. |
| P02 | Complete | Added customer-aware invoice flow with UUID/customer validation, active-customer and ownership checks, shared-lock transaction/recheck, response mapping, consistency comment, and foreign-owner sentinel. Recording rejection tests verify invoice contents are not read for invalid UUID/customer, missing/inactive customer, missing transaction, foreign ownership, and customer/transaction repository failures. | `go test ./business_flow -run 'TransactionInvoice|GetForCustomerByTransactionUUID' -count=1`: passed (escalated due sandbox Go cache restriction). `go build ./...`: passed. `make graphify-update`: passed; graph and HTML refreshed. | Await user confirmation before commit or P03. |
| P03 | Complete | Added customer payment handler interface/dependency and constructor argument; wired `main.go` and updated existing constructor calls. Added authenticated-owner handler method with UUID validation, 30-second context, response/error mapping, internal logging, and Swagger annotations. Added fake-flow tests for success, all HTTP error categories, invalid UUID/auth inputs, call arguments, and no-store response header. | `go test ./app/handlers -run 'GetTransactionInvoiceHandler|PaymentAmountValidation|ProformaPreview' -count=1`: passed. `go test ./app/handlers/tests -run 'Payment' -count=1`: passed (no tests matched). `go build ./...`: passed. `make graphify-update`: passed; graph and HTML refreshed. | Await user confirmation before commit or P04. |
| P04 | Complete | Registered customer invoice GET route with a route-specific middleware setting `Cache-Control: no-store` before customer authentication. Added a code comment explaining that invoice data is sensitive and authentication may return 401 before the handler. Extended full-router auth coverage for missing, invalid, expired, revoked and valid customer tokens and verified the header on each response. Existing admin auth cases remain covered. | `go test ./app/router -run 'TransactionInvoiceFullRouterAuthorization' -count=1`: passed. `make graphify-update`: passed; graph and HTML refreshed before the comment-only clarification. | Await user confirmation before commit or P05. |
| P05 | Complete | Added nullable `transaction_invoice_id` to history DTO, reused the existing model projection with an updated comment, and added a soft-delete-filtered left join/projection to customer history. Qualified transaction filters and ordering; converter copies the ID without item lookups. Added JSON mapping coverage for numeric ID, explicit null, and unchanged uploaded UUID omission behavior. | `go test ./business_flow -run 'TransactionHistoryItemStructuredInvoiceIDJSON' -count=1`: passed. `go build ./...`: passed (escalated due sandbox Go cache restriction). `make graphify-update`: passed; graph and HTML refreshed. PostgreSQL query execution remains scheduled for P07. | Await user confirmation before commit or P06. |
| P06 | Complete | Wired `TransactionInvoiceRepository` into `PaymentFlowImpl` construction and added an active structured-invoice eligibility check after transaction ownership and before cooldown/SMS. Moved cache availability check after invoice eligibility. Added tests for uploaded/structured invoice blocking, deleted/absent structured invoices, foreign ownership, repository failure, customer-wide cooldown across transactions, and SMS-failure cooldown cleanup using a test-only go-redis hook. | `go test ./business_flow -run 'InvoiceIssue(RequestChecksBothInvoiceTypesBeforeCooldown|CooldownIsCustomerWideAndReleasedOnSMSError)' -count=1`: passed (escalated due sandbox Go cache restriction). `go build ./...`: passed (escalated). `make graphify-update`: passed; graph and HTML refreshed. | Await user confirmation before commit or P07. |
| P07 | Complete | Disposable PostgreSQL 16 on localhost port 55432; each test creates a unique disposable schema and cleans it up. Fixture applies migrations 0176/0178. Coverage includes complete buyer response equality with saved values, incomplete invoice visibility, empty `items: []`, explicit zero values after admin updates, exact decimal quantity and money values, active/deleted/replacement/uploaded-only/absent history invoice IDs, source/type/status/date filters, descending order and pagination/count preservation, concurrent shared readers, reader waiting behind admin update and seeing committed replacement, admin update waiting behind a shared lock, bounded read cancellation with subsequent lock acquisition, and two history queries (count plus page) regardless of eight additional transactions. Existing invoice exclusivity lifecycle tests also pass. | `YAMATA_TRANSACTION_INVOICE_TEST_POSTGRES_DSN='host=127.0.0.1 port=55432 user=postgres dbname=postgres sslmode=disable' go test ./business_flow -run 'TransactionInvoice.*Postgres' -count=1`: passed. `go build ./...`: passed. `make graphify-update`: passed; graph and HTML refreshed. | Await user confirmation before commit or P08. |
| P08 | Complete | Regenerated Swagger outputs with the repository-pinned swag v1.16.6 binary. Added assertions for the customer route, `TransactionInvoiceResponse` success schema, and history invoice-ID property. Added success/403 response examples and the frontend action table plus handling guidance for IDs, nullable/zero/empty values, exact money/quantity/date formats, large integers, safe text rendering, saved-value authority, updates, stale history and issuance conflicts. | `go test ./app/dto -run 'TransactionInvoiceSwaggerItems' -count=1`: passed (escalated due sandbox Go cache restriction). `/home/user/go/bin/swag init -g main.go -o docs`: passed. `git diff --check`: passed. `make swag` itself could not find the installed binary because `/home/user/go/bin` is not on PATH; direct pinned binary generation succeeded. | Await user confirmation before commit or P09. |
| P09 | Complete | Formatted all changed Go source/test files; ran full focused package validation including the isolated PostgreSQL integration; ran maintained race-enabled unit suite; built all Go packages; refreshed Graphify; reviewed whitespace and final status. Work remains uncommitted for P09 pending confirmation. | `gofmt -w` on changed Go files: passed. `YAMATA_TRANSACTION_INVOICE_TEST_POSTGRES_DSN='host=127.0.0.1 port=55432 user=postgres dbname=postgres sslmode=disable' go test ./repository ./business_flow ./app/dto ./app/handlers ./app/handlers/tests ./app/router -count=1`: passed. `make ci-test-unit`: passed after escalation; initial sandbox run failed because scheduler httptest could not bind localhost. `go build ./...`: passed. `make graphify-update`: passed. `git diff --check`: passed. `git status --short`: clean before this progress update. Disposable PostgreSQL container stopped. | Await user confirmation before P09 commit. |

## Fixed behavior and interfaces

- Add `GET /api/v1/payments/transaction-invoices/:transaction_uuid` for the authenticated active transaction owner, regardless of type or status.
- Return the existing `APIResponse` envelope containing `TransactionInvoiceResponse`, preserving saved values and showing incomplete invoices immediately.
- Coordinate buyer reads and admin writes with shared/exclusive locks on the parent transaction row. Do not recalculate or fill missing values.
- The route sets `Cache-Control: no-store`, including authentication failures. HTTP results: success 200; malformed UUID 400; absent/invalid authentication or absent/inactive customer 401; foreign owner 403; missing transaction or active invoice 404; repository/transaction/lock failure 500.
- Either uploaded or active structured invoice blocks issuance requests. Preserve history restrictions, filters, ordering, pagination and counts; uploaded downloads, SMS content, customer-wide 24-hour cooldown and admin endpoint behavior remain unchanged.
- No frontend implementation, schema migration, publishing workflow, revision history or PDF generation.

## Ordered patch checklist

Implement in order and stop after each patch for user confirmation. Patches are work units, not commits; no commit is authorized.

- **P00:** Establish this progress record. Complete.
- **P01:** Add `LockTransactionForShare` beside the update lock; require an active transaction and use `SELECT id FROM transactions WHERE id = ? FOR SHARE`. Test missing transaction context and build.
- **P02:** Add the customer-aware invoice flow with UUID/customer validation, active customer and ownership checks, shared lock, rechecks, and active invoice mapping. Test rejection paths and build.
- **P03:** Add handler interface/dependency/constructor wiring, HTTP mapping, Swagger annotations, and focused tests.
- **P04:** Register the authenticated customer route with route-specific no-store middleware before authentication. Test success, auth failures and header behavior.
- **P05:** Project active structured invoice IDs into customer history without changing result constraints or adding per-item reads. Test mapping/JSON and build.
- **P06:** Block issuance when either invoice exists, preserving cooldown/SMS behavior. Test eligibility and cooldown paths.
- **P07:** Verify reads, history query behavior and lock concurrency against isolated PostgreSQL using `YAMATA_TRANSACTION_INVOICE_TEST_POSTGRES_DSN`; mark blocked if unavailable.
- **P08:** Regenerate Swagger, add assertions, and document frontend handling, JSON semantics, errors and action table.
- **P09:** Format, build, run required focused and unit checks, refresh Graphify, inspect diff/status, and record exact results. Leave uncommitted.

## Existing unrelated changes

At P00 inspection, `git status --short` was empty and `git diff --` contained no changes. The IDE had `payment_admin_handler.go` and `transaction_invoice_dto.go` open, but no working-tree edits were present.

## Validation state

P00 was validated by inspecting the clean working tree and reviewing `docs/changes/12-invoice-line-totals.md` and `docs/changes/05-transaction-invoice-part-5-admin-api.md`. No build or tests were required or run for this documentation-only patch. All implementation checks remain not run.

## Buyer endpoint examples

Success (`200`):

```json
{"success":true,"message":"Transaction invoice retrieved successfully","data":{"id":42,"invoice_number":9001,"transaction_uuid":"00000000-0000-0000-0000-000000000001","service_subtotal":121456,"tax":0,"charges":0,"payable_total":0,"items":[]}}
```

Foreign owner (`403`):

```json
{"success":false,"message":"Transaction belongs to another customer","error":{"code":"FORBIDDEN"}}
```

## Frontend guidance

| Available invoice | Frontend action |
|---|---|
| Structured ID | Fetch JSON by transaction UUID; display read-only; offer Print / Save as PDF; hide issuance request |
| Uploaded-file UUID | Use existing media download; hide issuance request |
| Neither | Offer issuance request |

- `transaction_invoice_id` is a discovery hint; fetch by transaction UUID.
- Nullable content fields are omitted. Zero and empty values remain explicit. Empty items serialize as `[]`.
- Money uses integer tomans; quantities use decimal strings; invoice dates use Jalali `YYYY-MM-DD`.
- Handle large JSON integers losslessly.
- Saved content is authoritative; rendering must not invent missing amounts.
- Render invoice text safely; never interpret it as HTML.
- Subsequent fetches reflect admin changes.
- A stale history item can return `404`; refresh history. Refresh similarly after an issuance conflict.
- Existing history filters may exclude some invoice-bearing transactions.
