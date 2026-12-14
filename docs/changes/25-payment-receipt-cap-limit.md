# Deposit receipt amount cap

Deposit receipt submissions now accept at most 8,800,000,000 toman including tax per receipt. At the current 10% tax rate, that is 8,000,000,000 toman before tax. Gateway and admin wallet payments keep the shared tax-inclusive cap of 2,200,000,000 toman (2,000,000,000 toman before tax).

## Affected endpoints

- `POST /api/v1/payments/deposit-receipts` accepts receipt amounts up to 8,800,000,000 toman and rejects higher amounts with a validation error.
- `POST /api/v1/payments/charge-wallet` and `GET /api/v1/payments/proforma/preview-by-amount` keep the 2,200,000,000 toman tax-inclusive cap.
- `POST /api/v1/admin/payments/charge-wallet` and `POST /api/v1/admin/payments/charge-wallet/preview` keep the 2,200,000,000 toman tax-inclusive cap.

## Implementation

`utils.MaxDepositReceiptAmountWithTax` holds the receipt cap of 8,800,000,000 toman, and `utils.MaxPaymentAmountWithTax` holds the gateway/admin cap of 2,200,000,000 toman. The customer payment handler registers the `max_deposit_receipt_amount` validator alias for receipts and keeps `max_payment_amount` for gateway requests. The admin payment handler keeps only `max_payment_amount`. `dto.SubmitDepositReceiptRequest.Amount` uses `max_deposit_receipt_amount`; the other payment DTOs continue to use `max_payment_amount`.

Payment DTO `maximum` tags and the regenerated Swagger files document both caps. `app/handlers/payment_limit_test.go` verifies the lower and per-path upper boundaries, including that receipts accept 8,800,000,000 toman and reject 8,800,000,001 toman, while gateway and admin requests reject amounts above 2,200,000,000 toman.
