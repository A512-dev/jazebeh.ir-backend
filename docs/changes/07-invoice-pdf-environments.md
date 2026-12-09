# 07 Invoice PDF development and production environments

Commit 6: `Configure invoice PDF development and production environments`.

## Environment and container changes

Keep the development, production, and Docker changes together before API startup begins to require Chromium:

| File | Change |
|---|---|
| `config/development.env.example` | Document optional `CHROMIUM_EXECUTABLE`, add `TRANSACTION_INVOICE_PDF_STORAGE_ROOT=./data/transaction-invoice-pdfs`, and provide a mock deposit-reviewer example. |
| `config/production.go` | Load `Scheduler.TransactionInvoicePDFStorageRoot` from `TRANSACTION_INVOICE_PDF_STORAGE_ROOT`, defaulting to `data/transaction-invoice-pdfs`. |
| `docker-compose.beta.yml` | Set private storage to `/data/transaction-invoice-pdfs` on the data mount and container `HOME` to `/tmp`. |
| `docker/Dockerfile.production` | Install Alpine Chromium, verify the executable and setuid helper, create the PDF directory for `appuser`, and set `CHROMIUM_EXECUTABLE=/usr/bin/chromium`. |
| `docs/DEVELOPMENT.md` | Document local Chromium setup, private storage, and focused browser verification. |

Private storage is prepared here; its writable/private validation is implemented in the storage commit. Startup begins requiring Chromium with the customer download API and requiring private storage with saved-PDF runtime integration.

## Deployment settings

The target API container keeps its existing `appuser`, read-only root, `no-new-privileges`, writable `/tmp` and `/var/cache`, and no added `SYS_ADMIN` capability. The current renderer uses `--no-sandbox`, documented with the renderer commit and tracked in `TODO.md`. Installing the setuid helper does not mean Chromium's sandbox is enabled at runtime.

Diagnostic sandbox-enabled runs required broader capability settings and do not describe the target deployment. Coordinate backend deployment with the separate frontend invoice-download integration.

## Recorded verification

The previous PDF note records successful production image builds and real Chromium/PDF verification as `appuser` under the target restrictions after setting `HOME=/tmp` and selecting the current renderer flag. An isolated API used a dedicated data volume with mock configuration and synthetic invoices. The saved-file/restart results are recorded in [note 11](11-invoice-pdf-reuse-invalidation.md).

These results predate regrouping. Check configuration/image setup for this commit; repeat browser/runtime checks once those implementations are present. No image build or application test was rerun for this Markdown consolidation.

## Verification on the regrouped branch

`go build ./...`, `go test ./config -count=1`, and `docker compose -f docker-compose.beta.yml config --no-interpolate --no-env-resolution --quiet` passed. Compose validation did not resolve environment files or print secret values. The Dockerfile changes are preserved from the reviewed branch; renderer/runtime integration is verified with the later PDF commits.
