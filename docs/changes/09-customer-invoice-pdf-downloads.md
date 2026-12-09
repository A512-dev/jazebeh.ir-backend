# 09 Customer invoice PDF downloads

Commit 8: `Expose customer invoice PDF downloads`.

## Customer API

`GET /api/v1/payments/transaction-invoices/{transaction_uuid}` returns the active transaction owner's saved structured invoice as a PDF attachment. There is no customer JSON/HTML success fallback; admin structured invoice endpoints retain JSON and uploaded-file downloads keep their existing behavior.

| Header | Successful response |
|---|---|
| `Content-Type` | `application/pdf` |
| `Content-Disposition` | `attachment; filename="invoice-<transaction_uuid>.pdf"` |
| `Cache-Control` | `no-store` |
| `X-Content-Type-Options` | `nosniff` |

Set no-store before customer authentication so failed requests also remain uncached. Expose `Content-Disposition` through CORS. Errors use the existing JSON envelope: malformed UUID 400, missing/invalid authentication or inactive/missing customer 401, foreign transaction owner 403, absent transaction/active invoice 404, and internal failure 500. Set PDF headers only on success and keep renderer errors generic.

## Snapshot, discovery, and runtime

Add shared parent transaction locks and an authorized saved-invoice snapshot flow. Check the active customer and ownership before reading invoice contents, recheck under the lock, and read header/items consistently against admin writes. End the short database transaction before rendering; never fill missing saved fields or recalculate saved amounts for display.

Customer history exposes `transaction_invoice_id` as an active structured ID or null through a soft-delete-filtered join, preserving filters, count/order/pagination and bounded query count. The ID is a discovery hint; fetch by transaction UUID. The earlier lifecycle commit already blocks issuance when either invoice type exists.

Wire `main.go`, the handler dependencies, constructor callers, renderer startup/validation, and graceful shutdown together. Add protected `GET /api/v1/admin/payments/invoice-assets/{asset}` for only `logo` or `stamp`, using `payment:invoice_attach`, PNG content, no-store/nosniff, and 404 for unsupported values.

## Frontend handling

| Available invoice | Action |
|---|---|
| Structured ID | Download the PDF using transaction UUID and hide issuance request. |
| Uploaded-file UUID | Use the existing media download and hide issuance request. |
| Neither | Offer issuance request. |

Refresh stale history after missing invoices or issuance conflicts. History filters can exclude some invoice-bearing transactions. Admin JSON uses whole-toman integers, decimal-string quantities, Jalali date strings, explicit zero/empty values, omitted nullable content, and `items: []`; handle large integers losslessly and display text safely. Customer downloads render saved values, including incomplete invoices.

## Recorded verification

Original notes record passing customer/asset handler tests, full-router authentication/authorization with token/admin stubs, history mapping/JSON checks, Swagger assertions, focused packages, builds, and the race-enabled unit suite. Isolated PostgreSQL checks verified saved/incomplete values, history filters/counts/pagination, exact quantities, shared readers, reader/writer ordering and cancellation, replacement/deletion, and two history queries independent of page size.

Include the corresponding portions of handler, router, middleware, repository-lock, history, Swagger, and PostgreSQL tests with the feature. The recorded results are historical; validate the regrouped commit and regenerate Swagger for the final PDF contract.

## Verification on the regrouped branch

`go build ./...` passed. Swagger was regenerated with pinned swag v1.16.6; its final output matches the reviewed branch. Customer/asset handler, router/middleware authorization, history, snapshot, issuance, and receipt/payment validation tests passed, including isolated PostgreSQL customer-read, history-query, lock-concurrency, and lifecycle checks. This commit activates the final PDF contract directly; the handler package adapts the standalone renderer until saved revisions are integrated, keeping the adapter and DTO out of main.go.
