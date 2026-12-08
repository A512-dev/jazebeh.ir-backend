# 08 Persian invoice templates and Chromium rendering

Commit 7: `Add Persian invoice templates and Chromium rendering`.

## Template and resources

Add `templates/transaction_invoice_fa.html`, `transaction_invoice.css`, `invoice_resources.go`, and the embedded font/logo/stamp under `templates/invoice_assets/`. Render a Persian RTL A4 landscape invoice using saved values, sorted by saved item position. Escape customer text, embed resources as data URIs, preserve visible zeroes, omit absent optional sections, and format Persian digits. Use exact big-integer multiplication to display whole-toman amounts in rials without overflow. Print styling supports repeated table headers and continuation across pages.

Use the printable data projection for HTML. Revision hashing and its tests are introduced with saved PDF metadata rather than required by this standalone renderer.

## Chromium service

`app/services/transaction_invoice_pdf_service.go` adds the renderer and `Close` lifecycle. Each render uses a headless Chromium process/target. The final concurrency limit is one active render per instance; waiting observes the request context. Resolve Chromium from explicit path, `CHROMIUM_EXECUTABLE`, or common executable names, then validate launch and embedded resources.

Block HTTP/HTTPS/FTP/file subresources, wait for fonts and images, disable page JavaScript before printing, render backgrounds in A4 landscape, close contexts on exit, and reject invalid PDF headers/end markers. Do not log invoice HTML/PDF contents. Add chromedp/cdproto and their indirect dependency/checksums in `go.mod` and `go.sum`. API startup wiring belongs to the next commit.

The final renderer explicitly uses `--no-sandbox` for the target container. The Arshia section in `TODO.md` records restoring browser isolation through a private renderer or narrower runtime policy. Earlier sandbox-enabled instructions and the earlier two-slot limit are superseded.

## Recorded verification

The original notes record passing signature/output validation, cancelled slot waits, and executable-resolution tests in `transaction_invoice_pdf_service_test.go`. Temporary HTML probes exercised complete/incomplete data and embedded resources. The real Chromium integration test eventually passed in the production image as `appuser` under the target restrictions.

A separate diagnostic image with `pdftotext` checked normalized Persian extracted text; production does not include that utility, and the final restricted-container check verified PDF output and embedded Persian resources without text extraction. Broader visual/layout cases were not fully established. Run renderer/browser checks for the constructed commit; none were rerun while consolidating the notes.

## Verification on the regrouped branch

`go build ./...` and the focused service/template checks passed. The real Chromium integration test passed on the host (with embedded Persian resources; pdftotext unavailable). A newly compiled static test binary also passed in the existing production Chromium image with no network, a read-only root, no-new-privileges, writable temporary mounts, and no added capability.
