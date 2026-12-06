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
