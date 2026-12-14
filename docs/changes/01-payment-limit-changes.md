# Payment amount limit changes

The maximum tax-inclusive amount for the gateway and admin payment requests increased from 1,000,000,000 to 2,200,000,000 toman. At the current 10% tax rate, a payment of 2,200,000,000 toman adds 2,000,000,000 toman to the customer's free balance before any agency-discount credit. Deposit receipt submissions were later raised to their own 8,800,000,000 toman tax-inclusive cap; see `25-payment-receipt-cap-limit.md`.

## Affected endpoints

- `POST /api/v1/payments/charge-wallet` accepts an Atipay wallet charge up to the new maximum.
- `POST /api/v1/payments/deposit-receipts` accepts a receipt amount up to 8,800,000,000 toman.
- `POST /api/v1/admin/payments/charge-wallet` and `POST /api/v1/admin/payments/charge-wallet/preview` accept amounts up to the new maximum.
- `GET /api/v1/payments/proforma/preview-by-amount` rejects amounts above the new maximum with `INVALID_AMOUNT`.

The payment request fields continue to represent amounts including tax. Existing minimum and increment rules continue to apply. Receipt approval uses the existing receipt amount. The existing tax and agency-discount credit calculations continue to apply, and crypto payments are outside this change.

## Implementation

`utils.MaxPaymentAmountWithTax` holds the gateway/admin limit, and `utils.MaxDepositReceiptAmountWithTax` holds the deposit receipt limit. The customer and admin payment handlers register the `max_payment_amount` validator alias using the former constant, and the customer payment handler registers `max_deposit_receipt_amount` for receipts. The amount-only proforma preview checks the gateway/admin constant directly. Payment DTO tags and the checked-in Swagger documents also contain the maximum for API documentation.

The gross limit reflects the current tax rate and needs to be updated if the tax rate changes. The DTO documentation tags and checked-in Swagger documents also need to match any future limit change.

## Verification

`app/handlers/payment_limit_test.go` checks the lower and per-path upper validation boundaries for the gateway, receipt, admin charge, and admin preview requests. It also checks the pre-tax calculations at each maximum and verifies that an over-limit amount-only proforma request returns HTTP 400.

The `app/handlers` and `business_flow` test packages passed after the change. The tests do not establish the cause of the reported `WALLET_CHARGING_BY_ADMIN_FAILED` response for a 10,000 toman admin charge, which remains unverified.
