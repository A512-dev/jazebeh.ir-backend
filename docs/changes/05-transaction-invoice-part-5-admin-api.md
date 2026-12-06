# 05 — Transaction invoice part 5: admin API

## Step 1: Admin endpoints

Goal: expose invoice creation, lookup, update, and soft deletion through the existing admin API conventions.

- Added POST `/api/v1/admin/payments/transaction-invoices` and GET, PUT, and DELETE `/api/v1/admin/payments/transaction-invoices/:transaction_uuid`.
- Reused the admin authentication and authorization middleware and assigned the existing `payment:invoice_attach` permission to all four routes.
- Wired the repository-backed invoice flow into the admin payment handler. Handlers parse JSON and UUIDs, use request timeouts, and map missing records and conflicts to HTTP responses.
- Added focused handler and route-permission tests. Remaining work includes strict rejection of immutable update fields, fuller validation/error checks, generated API documentation, and end-to-end authorization tests in subsequent steps.
- Reviewed existing admin handlers and aligned method documentation, request-binding error details, and server-error logging with their conventions. Generated API documentation remains for step 4.
- Placed the transaction invoice methods in `payment_admin_handler.go` alongside the other payment admin handlers.
- Updated the isolated handler tests to use the registered API paths; they still use a test Fiber app and do not test router middleware.

## Step 2: Immutable fields

- Update requests now reject `invoice_number`, `transaction_id`, and `transaction_uuid`, including explicit nulls and case variants, before invoking the flow.
- Added handler tests for all three fields. Mutable requests remain accepted.

## Step 3: Input and error responses

- Reject malformed decimal quantity strings and invoice dates that do not use `YYYY-MM-DD` format. Calendar validity is not yet checked.
- Return HTTP 400 for amount overflow, HTTP 404 for missing transactions or invoices, and HTTP 409 for invoice conflicts. Active invoice reads use the repository's soft-delete scope.
- Added focused tests for invalid inputs, amount overflow, and missing transactions. PostgreSQL-backed deleted-invoice lookup remains covered by the part 4 lifecycle tests only indirectly.

## Step 4: API documentation

- Documented the four routes, invoice conflicts, Jalali date format, tomans, manual line totals, 10% default tax, overrides, item replacement, and soft deletion in Swagger annotations.
- Added schema annotations so optional request fields are described as JSON values instead of internal presence-wrapper objects. Swagger 2 represents item entries as generic objects; their field names and units are documented in the items description.
- Regenerated `docs/docs.go`, `docs/swagger.json`, and `docs/swagger.yaml` with the repository's pinned swag version. Authentication and full API verification remain in the part 5 checks.

## Part 5 checks

- Added authorization middleware coverage for unauthenticated, finance, and support requests to the invoice route; added handler coverage for CRUD, validation, immutable fields, missing records, and conflicts.
- Authentication coverage now exercises the admin authentication, admin identity, and authorization middleware chain in an isolated Fiber app with token and admin test doubles. It does not instantiate the full application router.
- A PostgreSQL-backed handler lifecycle test was removed at the user's request. Handler tests use a mocked flow; database-backed conflict and lifecycle checks remain in the business-flow integration tests.
- Seller and buyer economic-number fields remain absent by the existing schema decision recorded in part 3. Date validation checks format rather than Jalali calendar validity.
