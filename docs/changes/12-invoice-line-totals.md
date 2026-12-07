# 12. Invoice line totals after discounts

Invoice items now have an editable `total`, defaulted from quantity multiplied by unit price and rounded to a whole toman. The server calculates `line_total` as total minus discount; submitted `line_total` values are accepted and ignored. Invoice subtotals sum line totals, with tax and charges applied as before.

Migration 0178 preserves existing line totals and backfills the editable total from line total plus discount. The migration fails atomically if a backfilled value exceeds BIGINT. Deploy the migration before the application and use `total` to edit the pre-discount amount.

The service subtotal is calculated from line totals and any supplied `service_subtotal` is ignored. New invoices default `account_holder` to شرکت راه‌کارهای هدفمند خلاق; explicit values and null remain supported.
