# 38 Admin customer line-number assignments

Admins can manage customer-to-line-number assignments through a dedicated API.
The endpoints only change assignment rows; they do not create, edit, deactivate,
or otherwise mutate line-number inventory.

Endpoints:

- `GET /api/v1/admin/line-number-assignments` returns a paginated list of
  assignments joined with line-number fields. Optional filters are
  `customer_id`, `line_number_id`, and `is_active`. Pagination defaults to
  `page=1` and `page_size=50`; `page_size` is capped at 100. Invalid filters or
  pagination values return HTTP 400 with `VALIDATION_ERROR`.
- `POST /api/v1/admin/line-number-assignments` accepts an ordered `items` array
  of `{customer_id, line_number_id}` pairs and returns one result per item in
  request order. Per-pair statuses are `assigned`, `already_assigned`,
  `customer_not_found`, `line_number_not_found`, and `internal_error`.
- `DELETE /api/v1/admin/line-number-assignments` accepts the same ordered batch
  payload in the request body and returns one result per item in request order.
  Per-pair statuses are `deassigned`, `already_deassigned`,
  `customer_not_found`, `line_number_not_found`, and `internal_error`.
- `DELETE /api/v1/admin/line-number-assignments/{customer_id}` removes every
  assignment owned by that customer and returns the customer ID with the number
  of removed rows. An existing customer with no assignments succeeds with
  `removed` set to zero; a missing customer returns HTTP 404 with
  `CUSTOMER_NOT_FOUND`.

Batch items are processed independently. Missing customers or line numbers are
reported per item without aborting the batch. A storage failure marks that item
`internal_error` and fails the request with HTTP 500 using
`LINE_NUMBER_ASSIGNMENT_FAILED` or `LINE_NUMBER_DEASSIGNMENT_FAILED`; any partial
results are included in the error `details.results` array. Invalid payloads
(empty items or non-positive IDs) return HTTP 400 with `VALIDATION_ERROR`.

Authorization uses the dedicated `line-number-assignment:manage` permission.
It is granted to all admin roles so assignments can be managed without granting
line-number inventory write access; inventory mutations continue to require
their existing write permission. Unauthenticated and inactive-admin responses
retain the existing authorization middleware behavior.

Swagger annotations in `app/handlers/admin_line_number_assignment_handler.go`
describe the query filters, DELETE request body, per-item result statuses, and
clear-by-customer behavior. Generated artifacts in `docs/docs.go`,
`docs/swagger.json`, and `docs/swagger.yaml` were regenerated with `make swag`.
