# 06 Proforma unit pricing and quantity

Commit 5: `Add unit pricing and quantities to proforma previews`.

## Changes

Both receipt-based and amount-based previews in `business_flow/payment_flow.go` share language normalization and the preview builder. Empty language defaults to English; English/Persian selection is normalized and invalid languages fail.

The service object now includes its description, unit, unit price, and decimal-string quantity. Unit is `unit` in English and `واحد` in Persian. The Persian service description is `بازاریابی عملکردی بر پایه پیام کوتاه`.

Use the invoice default unit price of 1,000,000 tomans. Quantity represents the pre-tax service amount divided by that unit price as a decimal string with unnecessary trailing zeroes removed. Receipt previews retain their invoice number; amount-only previews use `-`. Existing tax-inclusive amount and buyer/seller preview fields remain available.

## Included changes and verification

Group the shared preview refactor, localized fields, and quantity formatting in this commit, using the invoice defaults supplied by the earlier lifecycle commit. The two previous proforma notes are consolidated here.

The previous proforma notes did not record a dedicated focused test command. When constructing this commit, verify both preview sources, languages, and quantity formatting and run the affected payment checks. The later branch release notes record passing builds and the maintained unit suite, but those results do not separately establish each proforma case. No application checks were rerun during this documentation update.

## Verification on the regrouped branch

`go build ./...` and focused invoice/proforma/payment validation tests passed. This commit contains only the shared preview refactor, service unit/pricing/quantity additions, and this note; existing invoice behavior remains covered by its focused tests.
