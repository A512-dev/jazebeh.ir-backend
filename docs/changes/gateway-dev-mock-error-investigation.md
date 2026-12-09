# Gateway "backend error" reported against the local dev environment

Investigation note only; no application code changed.

## Conclusion

The local development backend cannot drive a real payment gateway by design, and the
current frontend always redirects to the real Atipay gateway. The gateway therefore
receives a mock token and a placeholder callback URL, which the frontend (and the
gateway error page) surfaces as a backend error. Nothing in the local backend is
returning an unexpected 5xx.

## Local environment facts

- The running process (`APP_ENV=development`) was started with
  `EXTERNAL_SERVICES_MODE=mock`, so `config.LoadProductionConfig` sets
  `cfg.Atipay.Mock = true` (`config/production.go:984`).
- `LoadProductionConfig` rejects live mode outside production: development and staging
  must use `EXTERNAL_SERVICES_MODE=mock` (`config/production.go:644-649`). Local dev
  therefore can never call the real gateway, even with credentials.
- `ATIPAY_API_KEY` and `ATIPAY_TERMINAL` are empty in `.env`, `.env.beta` and
  `env.template`; the get-token URL is hard-coded to
  `https://mipg.atipay.net/v1/get-token` (`business_flow/payment_flow.go:460`).
- `DOMAIN` is not set in `.env.development`, so the payment redirect URL falls back to
  `https://your-domain.com/...` (`config/production.go:814`).
- In mock mode the callback route is registered behind customer authentication
  (`app/router/routes.go:596-602`), and `PaymentCallback` re-checks the owning customer
  (`business_flow/payment_flow.go:562-566`).

## Evidence from the local dev database

`payment_requests` rows 6-10 were created on 2026-12-09 16:31 and are still `pending`:

- `atipay_token` = `mock-INV-<uuid>`, `atipay_status` = `OK`.
- `redirect_url` = `https://your-domain.com/api/v1/payments/callback/INV-<uuid>`.
- Amounts 220,000,000 / 550,000,000 / 1,100,000,000 / 2,200,000,000 match the frontend
  recommended presets (200M / 500M / 1B / 2B) plus the 10% tax the wallet page adds.
- `expires_at` is 30 minutes after creation.

No payment failure is recorded: `audit_log` contains 7 `wallet_charge_completed`, 1
`payment_callback_processed` and no `wallet_charge_failed`. The only failed audit rows
are unrelated `admin_campaign_approved` entries ("schedule time is too soon").

Live checks against the running server:

- `GET /api/v1/health` returns 200.
- `POST /api/v1/payments/callback/INV-...` without a bearer token returns
  `401 MISSING_AUTHORIZATION_HEADER`, because mock mode protects the callback route.
- `go test ./business_flow -run 'TestAuthorizeMockPaymentCustomer|TestValidateChargeWalletRequest|TestPaymentCallback|TestChargeWallet'`
  and `go test ./app/handlers -run 'TestPaymentAmountValidation|TestProformaPreviewRejectsAmountAboveLimit|TestPaymentCallback'`
  pass.

## Root cause of the reported gateway error

1. `POST /api/v1/payments/charge-wallet` succeeds locally and returns a mock token
   (`callAtipayGetToken` returns `mock-<invoice>` when `atipayCfg.Mock` is true,
   `business_flow/payment_flow.go:401`). It also returns only the token, not a URL.
2. `src/pages/WalletPage.tsx:181-193` in `jazebeh.ir-frontend` always posts that token to
   `https://mipg.atipay.net/v1/redirect-to-gateway`. The frontend has no branch for
   `mock-` tokens, which `docs/DEVELOPMENT.md` (line 152) and `docs/STAGING.md` (line 25)
   already require for non-production environments.
3. Atipay rejects the unknown token, so the browser shows the gateway's error page. If a
   callback is attempted directly, the backend answers with a 401/4xx/5xx JSON error
   instead of the result HTML page.

This is the documented limitation, not a regression: mock payments must be completed
through a local mock-payment flow that calls the callback with the owning customer's
bearer token, and the browser must not be sent to the real gateway.

## Suggested follow-ups (not implemented)

- Frontend: detect tokens prefixed with `mock-` and complete the payment locally by
  calling `POST /api/v1/payments/callback/<invoice>` with the customer bearer token
  (path invoice and `reservation_number` must match), then show the local result page.
- Set `DOMAIN=http://127.0.0.1:8080` in `.env.development` so stored redirect URLs are
  usable in local traces.
- If real gateway end-to-end testing is required, it needs a production-configured
  deployment with real `ATIPAY_API_KEY`/`ATIPAY_TERMINAL`, because development is pinned
  to mock mode.
- Clean up the five stale `pending` payment requests, or let them expire, before
  repeating wallet tests.
