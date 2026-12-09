# 04 Transaction invoice calculations and lifecycle

Commit 3: `Implement transaction invoice calculations and lifecycle rules`.

## Defaults and calculations

`business_flow/transaction_invoice_calculation_flow.go` implements the final rules directly:

- Default the invoice date to today's Jalali date in Tehran through `utils/jalali.go`. Default payable to the transaction amount unless an explicit value/clear or a complete calculation replaces it.
- Default buyer details from saved customer company/representative/contact data. Explicit request values, including null, win. Seller and bank details remain unset unless supplied, except account holder defaults to `شرکت راه‌کارهای هدفمند خلاق`.
- Default item unit to `unit` and unit price to 1,000,000 tomans. When total is omitted and quantity/price are available, calculate total exactly and round to a whole toman, half away from zero.
- Calculate `line_total = total - discount_amount` and subtotal from line totals. Submitted `line_total` and `service_subtotal` are tolerated but do not override server calculations.
- Default tax to 10% of subtotal with the established rounding rule; calculate payable from subtotal, tax, and charges. Same-request explicit tax/payable values win. Later dependency edits recalculate omitted dependents, and incomplete inputs clear dependent values on update.

Optional-field mapping and copies live in `transaction_invoice_mapping.go`. Omitted fields/items are preserved, null clears supported values, and supplied item arrays replace items in order. Exact quantity arithmetic and signed-integer overflow checks prevent float conversion or silent overflow.

## Lifecycle and exclusivity

`transaction_invoice_flow.go` coordinates create/read/update/soft-delete through repositories. Creation requires an existing non-deleted transaction, without a type/status restriction. Both an active structured invoice and an uploaded external invoice association block creating the other invoice type.

Invoice creation, edits, deletion, and existing-transaction external attachment use the same parent-row update lock and transaction context, then re-read before checking/writing. Invalid external metadata fails rather than bypassing exclusivity. After soft deletion, either a replacement structured invoice or an external link is permitted.

The payment callback can carry an external UUID while inserting a new transaction. The deposit-receipt approval path's UUID-writing code remains disabled. Existing invoice issuance requests reject uploaded or active structured invoices before cooldown/SMS processing; customer-wide cooldown and release after SMS failure remain intact.

Include the flow/repository dependency injection, business errors, and constructor callers needed for compilation. Customer snapshot methods and saved-PDF invalidation are added in their later commits.

## Recorded verification

`business_flow/transaction_invoice_flow_test.go`, `business_flow/invoice_issue_cooldown_test.go`, and `utils/jalali_test.go` cover defaults, exact calculations, explicit values/clears, item preservation/replacement/order, conflicts, persistence calls, overflow, date boundaries, issuance guards, and cooldown behavior. The original notes record passing focused package checks and the race-enabled unit suite. Isolated PostgreSQL lifecycle/concurrency evidence is consolidated with the admin API note.

The regrouped commit still needs its own build and relevant tests. Historical manual-line-total and client-subtotal override descriptions have been superseded by the rules above.

## Verification on the regrouped branch

`go build ./...` and focused invoice/Jalali/payment validation tests passed. `TestTransactionInvoiceFlowPersistsThroughRepository` also passed against an isolated temporary PostgreSQL 18 cluster. Receipt-test constructor calls were updated in this commit; the audit-dependent cooldown test accompanies the next admin/audit commit.
