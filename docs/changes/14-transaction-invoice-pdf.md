# 14. Customer transaction invoice PDF

## Goal

Return the customer's saved structured invoice as a Persian PDF. Persist each
rendered revision privately so later authorized downloads reuse its bytes.
Keep admin invoice creation, editing, retrieval, and deletion on their existing
JSON contracts. Preserve existing uploaded invoice file downloads.

## Endpoint contract

| Request | Successful response |
|---|---|
| `GET /api/v1/payments/transaction-invoices/{transaction_uuid}` | PDF attachment |
| Existing `/api/v1/admin/payments/transaction-invoices` routes | Existing JSON responses |
| `GET /api/v1/admin/payments/invoice-assets/{asset}` | Admin-only image; `asset` is `logo` or `stamp` |

- The customer endpoint has no JSON invoice or HTML fallback.
- Errors keep using the existing JSON error envelope.
- Customer PDF success headers: `Content-Type: application/pdf`,
  `Content-Disposition: attachment; filename="invoice-<transaction_uuid>.pdf"`,
  `Cache-Control: no-store`, and `X-Content-Type-Options: nosniff`.
- Keep `no-store` before customer authentication in the router so unsuccessful
  requests are also uncached.

## Scope and invariants

- Use `business_flow.TransactionInvoiceFlow.GetForCustomerByTransactionUUID`
  as the saved invoice source. It checks customer status, transaction
  ownership, and active invoice state, and reads invoice content consistently
  under a transaction lock.
- Keep the returned snapshot internal. Finish the database transaction before
  PDF rendering begins.
- Render saved invoice values; do not recalculate totals or replace saved
  seller or buyer information with current defaults.
- Keep invoice calculations and the existing admin API contracts unchanged.
- Use the PDF metadata model and repository for persisted render revisions.
- Keep uploaded invoice file endpoints and behavior unchanged.
- Store generated PDFs privately under
  `/data/transaction-invoice-pdfs`; do not create public URLs. Do not log
  invoice HTML, PDF bytes, or customer financial details.
- PostgreSQL tracks PDF revision metadata and cleanup state.

## Implementation steps

| Step | Status | Scope |
|---|---|---|
| 1 | Complete | Record contract and scope in this note. |
| 2 | Complete | Reuse `GetForCustomerByTransactionUUID` as the sole customer lookup; its owner and active-invoice checks run before a saved DTO snapshot is returned. `repository.WithTransaction` commits before the flow method returns, so rendering can begin after the lock and database transaction are finished. The snapshot remains an internal handoff to the renderer. |
| 3 | Complete | Added a Persian RTL A4 landscape template and stylesheet, embedded the frontend logo, stamp, and invoice font, and added HTML rendering with escaping, saved-position item ordering, Persian digits, and overflow-safe toman-to-rial conversion. |
| 4 | Implemented; browser integration verified | Added injectable Chromium PDF renderer with bounded concurrency, request-context slot waits, resource blocking, cleanup, and output validation. The production-image integration test generated a valid PDF under `appuser`; see Step 7 for the container sandbox capability. |
| 5 | Complete | Injected the renderer into `PaymentHandler`; valid customer requests now return PDF bytes with the specified attachment and safety headers, while lookup and renderer failures keep JSON errors. |
| 6 | Complete | Added the admin-only embedded logo/stamp endpoint, registered it in the admin payments group, and mapped it to the existing invoice permission. |
| 7 | Complete | Construct and validate the renderer at startup, inject it into the payment handler, close it after HTTP shutdown, install Chromium and its setuid sandbox helper in the production image, configure `CHROMIUM_EXECUTABLE`, expose `Content-Disposition` through CORS, and document local/runtime setup. |
| 8 | Pending | Update Swagger, tests, and documentation; run requested checks and refresh Graphify. |
| 9 | Pending | Coordinate backend deployment with the separate frontend implementation. |

## 15. Save and reuse customer invoice PDFs

| Milestone / step | Status | Scope |
|---|---|---|
| 1.1 | Complete | Add migration `0179` for PDF metadata, live revision uniqueness, and cleanup indexing; register both migration directions. |
| 1.2 | Complete | Extract the renderer's printable data projection and calculate a stable SHA-256 revision digest from it. |
| 1.3 | Complete | Add transaction-aware repository operations for ready revisions, staging/promotion, retirement, and bounded cleanup candidates. |
| 2.1 | Complete | Configure the PDF storage root, create it for `appuser` in the production image, and validate it is writable at startup. |
| 2.2 | Complete | Build secure atomic file publication, path containment, and checksum-verified reads. |
| 2.3 | Complete | Add 256 persistent lock files selected by invoice ID modulo 256, with nonblocking flock and context-aware retry. |
| 3.1 | Complete | Look up and serve a verified ready PDF only after the authorized invoice snapshot has been loaded and its transaction has ended. |
| 3.2 | Complete | Bound render queueing, lock and recheck on misses, and retire corrupt/missing ready files. |
| 3.3 | Complete | Stage, publish, and promote rendered PDFs with revision recheck and one retry. |
| 3.4 | Complete | Retire obsolete PDF rows inside admin edit and deletion transactions. |
| 4.1 | Complete | Clean up retired and stale staged PDFs at startup and every minute. |
| 4.2 | Complete | Update Swagger and run release checks, including isolated PostgreSQL. |
| 4.3 | Complete | Verify production-image downloads across a restart, measure first/repeat latency, and count Chromium launches on a saved-file hit. |

### Milestone 1.1 checkpoint

Added `transaction_invoice_pdfs` with UUID metadata IDs, invoice row IDs,
revision digests, relative paths, SHA-256 fields, the requested status values,
and timestamps. A partial unique index prevents duplicate `staging` or `ready`
rows for one invoice revision; a status/update-time index supports cleanup
scans. The migration is registered at the end of the up manifest and the
beginning of the down manifest. Rolling the schema back drops metadata only;
persisted files need separate removal.

Validation: reviewed both manifests against the migration files. Database
execution and uniqueness checks remain pending in Milestone 4.

### Milestone 1.2 checkpoint

`RenderHTML` and `RevisionDigest` now use the same printable invoice projection.
The projection sorts items by saved position, keeps absent numeric values
distinct from explicit zero, and omits timestamps, item IDs, invoice row ID,
transaction UUID, and the unused item `total`. The invoice row ID remains a
separate part of the future metadata lookup key, so replacement invoices do
not reuse a previous row's PDF even when their printable content matches.

Validation: `go test ./templates` passed. Coverage confirms printable edits
change the digest, recreating equivalent printable rows preserves it despite
new database IDs and different input ordering, and absent money differs from
zero. Graphify was refreshed after the source and test changes.

### Milestone 1.3 checkpoint

Added PDF metadata status constants and a GORM model, plus repository methods
to find a ready revision, insert a staged row, promote it with the final
checksum, mark outdated revisions or all invoice PDFs for deletion, and list
cleanup candidates. Repository methods use the existing transaction from
`TxContextKey` when present; otherwise staging and promotion manage their own
short transaction. Cleanup candidate batches are capped at 100 and include
`delete_pending` rows or staging rows older than the supplied cutoff.

Validation: `GOCACHE=/tmp/jazebeh-go-cache go test ./repository ./models`
passed. The default host Go build cache was read-only, so the focused command
used a writable temporary cache. PostgreSQL behavior is still scheduled for
the isolated database verification in Milestone 4. Graphify was refreshed
after the indexed source changes.

### Milestone 2.1 checkpoint

Added `TRANSACTION_INVOICE_PDF_STORAGE_ROOT` to production configuration,
Compose (`/data/transaction-invoice-pdfs`), and the development environment
example (`./data/transaction-invoice-pdfs`). The production image creates the
directory and gives it to `appuser` with the existing `/data` ownership setup.
Application startup creates or secures the configured root as mode `0700`,
checks that it is a directory and writable, and removes its temporary probe.

Validation: `GOCACHE=/tmp/jazebeh-go-cache go test ./app/services ./config`
passed, including checks for private directory permissions, probe cleanup,
and rejecting a file path. `git diff --check` passed. Graphify was refreshed
after the indexed source and test changes.

### Milestone 2.2 checkpoint

Added `TransactionInvoicePDFStore`. Invoice directories use mode `0700`; PDF
and temporary files use `0600`. Writes stream to `.<pdf-id>.tmp`, validate
the PDF signature, sync and close the file, atomically rename it to the final
path, then sync the containing directory. A failed write removes its partial
temporary file and never publishes a final file. Reads resolve paths beneath
the configured root, then verify both the `%PDF-` signature and metadata
SHA-256. Removal also deletes the matching temporary path and is idempotent
when the invoice directory has already disappeared.

Validation: `GOCACHE=/tmp/jazebeh-go-cache go test ./app/services` passed.
Coverage verifies two store instances share bytes on one volume, directory
and file permissions, invalid signatures/checksums, path traversal rejection,
and interrupted writes leaving neither partial nor final files. Graphify was
refreshed after the source and test changes.

### Milestone 2.3 checkpoint

Store initialization creates the persistent `.locks/000.lock` through
`.locks/255.lock` set with mode `0600` inside a mode `0700` directory. Invoice
IDs select a lock by modulo 256. Lock acquisition uses nonblocking exclusive
`flock` and retries every 10 ms while observing context cancellation. Lock
files are never removed, so processes sharing the volume coordinate on stable
inodes. The API starts a dedicated transaction-invoice PDF runtime, which owns
the store and renderer and registers its close operation with the server's
generic shutdown hooks. PDF components are not fields on `Application`.

Validation: `GOCACHE=/tmp/jazebeh-go-cache go test ./app/services .` passed.
Coverage checks that two store instances contend on the same modulo-selected
lock, canceled waits return promptly, all 256 files persist with private
permissions, and a released lock can be acquired again. Graphify was refreshed
after the source and test changes.

### Milestone 3.1 checkpoint

After the authorized invoice flow returns its saved snapshot, the customer
PDF business flow computes the shared printable revision digest and queries
the PDF metadata repository. The business flow coordinates persistence,
private storage and rendering behind the handler. A
hit reads through the private store, which checks the file signature and
metadata checksum, then returns those exact bytes with the existing attachment
headers. A miss continues through the existing renderer path; staging and
cross-request coordination remain in the next steps. Admin contracts and
uploaded invoice downloads are unchanged.

Validation: `GOCACHE=/tmp/jazebeh-go-cache go test ./app/handlers -run
TestGetTransactionInvoiceHandler` passed. Root and receipt-note handler tests
also passed. A broader `app/handlers` test run stopped in an unrelated short
link test because the sandbox disallowed opening its local TCP listener.

### Milestone 3.2 checkpoint

PDF misses admit at most nine requests per instance and Chromium allows one
active render. Under the invoice lock the flow reloads the authorized snapshot,
rechecks the ready revision, and marks missing or corrupt ready records for
cleanup. A replacement invoice causes the flow to acquire the replacement's
lock before continuing. Authentication and not-found errors from the reload
retain their existing HTTP mappings. The 30-second request deadline covers
queueing, locking and rendering. Publication is implemented in Step 3.3, so
misses at this checkpoint still render without saving.

Validation: focused service, handler, business-flow and root package checks
passed, including queue saturation and existing lock-cancellation coverage.
Graphify was refreshed after the indexed changes.

### Milestone 3.3 checkpoint

On a miss, the flow renders under the invoice file lock, inserts a `staging`
metadata row, and publishes the synced PDF. A short authorized invoice
transaction holds the existing shared transaction lock while comparing the
persisted invoice ID and printable revision and promoting the matching staged
row with its checksum. Rendering and disk writes happen before that database
transaction. A changed revision retires the staged row and retries once; a
deleted invoice propagates the existing not-found response. Failed publication
and promotion attempt to mark the row for cleanup, with stale staging cleanup
remaining available for interrupted processes.

Validation: focused invoice flow, handler, and service tests and the root
package passed. New flow coverage confirms publication, reuse after reopening
the store with no additional renderer call, and retirement when the revision
changes. PostgreSQL transaction behavior and concurrent end-to-end downloads
remain for the release verification. Graphify was refreshed.

### Milestone 3.4 checkpoint

Within the admin update transaction, the flow reloads the persisted invoice
and its saved items after the update, computes its printable revision, and
marks older live PDF revisions `delete_pending`. Identical printable content
keeps its existing revision. The admin delete transaction marks all live PDF
rows for that invoice `delete_pending` after soft deletion. A metadata update
failure rolls back the associated invoice change.

Validation: focused Go invoice tests and the root package passed. The isolated
PostgreSQL integration test now applies migration `0179` and covers unchanged
edits, printable edits, and deletion, but it was not run because no isolated
test DSN was configured and Docker socket access was denied. Database-backed
verification remains pending in Milestone 4. Graphify was refreshed.

### Milestone 4.1 checkpoint

The API starts a cleanup worker immediately and runs it every minute; its
shutdown hook cancels and joins the worker. Each pass considers up to 100
`delete_pending` records or `staging` records older than two minutes. Cleanup
tries the invoice lock without waiting, rereads metadata under the lock,
validates the expected path, removes both temporary and final files, and then
deletes eligible metadata. File or metadata errors leave the row for retry and
do not stop the pass. Ready files have no expiry. Invoice deletion and marking
its metadata remain atomic as confirmed by the user; file removal is separate.

Validation: focused service, repository, scheduler, business-flow and root
package checks passed. A cleanup test confirms an invalid path leaves metadata
for retry, a held invoice lock is skipped, and a later pass removes the file
and metadata. Isolated PostgreSQL verification remains pending. Graphify was
refreshed.

### Milestone 4.2 checkpoint

Swagger now describes the customer endpoint's PDF attachment and JSON errors;
the generated Swagger files and their schema assertion were updated. An
isolated PostgreSQL 18 cluster under `/tmp` verified migration `0179` up and
down, duplicate live revision rejection, metadata promotion and cleanup, and
the admin update and deletion integration cases. The cluster was stopped after
the checks.

Validation: `make swag`, focused invoice tests with `-race`, `make ci-test-unit`,
`make build`, and `git diff --check` passed. The unit suite needed local socket
access for scheduler HTTP tests; the initial sandboxed run was denied and the
retry with access passed. The Go build printed a read-only module stat-cache
warning but completed successfully. `make graphify-update` was run. Production
container and live download verification remain in Step 4.3.

### Milestone 4.3 checkpoint

The production image built successfully using `docker/Dockerfile.production`.
Running its Chromium as `appuser` with the target Compose settings
(`no-new-privileges`, read-only root, `/tmp` and `/var/cache` tmpfs, no added
capability) failed: with a writable `HOME=/tmp`, Chromium reported that the
setuid sandbox could not gain privileges and namespace creation was denied.
With the image's default home on the read-only filesystem, its crash reporter
failed before that sandbox check. A diagnostic run adding `SYS_ADMIN` while
retaining `no-new-privileges` and setting `HOME=/tmp` opened `about:blank` with
Chromium's sandbox enabled. This diagnostic does not represent the target
Compose settings; no Compose security settings were changed.

Following the user's decision, the renderer now launches Chromium with
`--no-sandbox`, and the API Compose service sets `HOME=/tmp`. The container
continues to run as `appuser` with a read-only root and `no-new-privileges`,
without adding `SYS_ADMIN`. Chromium's browser processes no longer receive its
own sandbox isolation and share the API container's access to its environment
and mounted files. The production image rebuilt, and the real Chromium PDF
integration test passed as `appuser` with those Compose restrictions and no
added capability. The test validated PDF output and embedded Persian resources;
`pdftotext` was not installed for extracted-text verification.
`TODO.md` tracks restoring Chromium sandbox isolation and evaluating a private
renderer or a narrower runtime policy.

An isolated production-image API, PostgreSQL, and Redis were started with mock
configuration and synthetic customer and invoice data. The API ran as `appuser`
with a read-only root, `no-new-privileges`, writable `/tmp` and `/var/cache`,
`HOME=/tmp`, and a dedicated `/data` volume. The first authenticated download
returned HTTP 200 and 303,649 bytes in 0.859531 seconds. After restarting the API
with the same volume, the repeat download returned HTTP 200 and identical bytes
in 0.022777 seconds; PostgreSQL contained one ready PDF record. A further
saved-file request after recreating the API with a test-only Chromium launch
counter returned the same bytes in 0.050031 seconds and recorded **zero**
Chromium launches during that request. Startup's Chromium validation was
counted separately before the request. These timings are single observations,
not a sustained load benchmark. The test containers, volume, network, and
temporary host services were removed or stopped afterward.

Changes are committed in small batches by implementation step after user approval.
Steps 8 and 9 remain pending.

### Step 2 checkpoint

Source inspection confirmed that the flow validates the UUID and active
customer, verifies transaction ownership, rechecks ownership under the shared
transaction lock, loads the active invoice, and builds the response from the
saved invoice values. `repository.WithTransaction` commits before returning;
the renderer can therefore receive the snapshot after the database transaction
has ended. No flow or model changes were needed for this step.

Validation: Graphify query and direct source inspection of
`business_flow/transaction_invoice_flow.go`, `repository/base.go`, and the
current customer handler. No tests run; no code behavior changed.

### Step 3 checkpoint

Added `templates/transaction_invoice_fa.html`,
`templates/transaction_invoice.css`, and `templates/invoice_resources.go`, plus
the three private resources under `templates/invoice_assets/`. The Go renderer
embeds all assets and renders logo, stamp, and font as data URIs; customer text
passes through `html/template` escaping. Persian digits preserve saved Jalali
date values, money uses `big.Int` for exact toman-to-rial multiplication,
optional sections are omitted, zero amounts remain visible, item rows sort by
saved position, and the gross-total cells remain blank. Print styles repeat
table headers and allow descriptions and tables to continue across pages.

Validation: a temporary `go run` probe rendered both a populated and an
incomplete DTO, each with Persian invoice text and embedded image/font data.
No network resources are referenced. The temporary probe is not part of the
repository. Graphify was refreshed after the indexed source change. Permanent
rendering coverage remains in Step 8.

### Step 4 checkpoint

Added `app/services/transaction_invoice_pdf_service.go` and its focused tests.
Each render uses its own headless Chromium process and target; a two-slot
semaphore bounds concurrent jobs, and waiting for a slot observes the caller's
request context. The renderer embeds document resources, blocks HTTP, HTTPS,
FTP, and file subresource requests, waits for fonts and image decoding,
disables page JavaScript before printing, requests A4 landscape output with
backgrounds, closes allocator and browser contexts on all exits, and rejects
missing or malformed PDF signatures. It does not persist PDFs or log invoice
content.

Validation: focused tests passed for PDF validation, cancellation while waiting
for a render slot, and invalid executable rejection. The real Chromium
integration test was added but skipped because this environment has no
Chromium executable. Therefore the real-browser output checkpoint is not yet
verified. Graphify was refreshed after these source and test changes.

### Step 5 checkpoint

`PaymentHandler` now receives a `TransactionInvoicePDFRenderer`, canonicalizes
the already-validated transaction UUID for the attachment filename, and calls
the renderer only after the customer flow returns an authorized saved snapshot.
The existing 30-second request context includes renderer slot waiting. PDF
headers are set only after a successful render; renderer failures return the
existing generic 500 JSON envelope. The router still applies `no-store` before
authentication. `main.go` passes a nil renderer until Step 7 constructs and
wires the runtime service.

Validation: focused handler tests passed for PDF bytes and headers, renderer
errors, existing authorization/lookup mappings, and not invoking the renderer
after lookup failure. The nested receipt handler tests passed, and the root
package compiled. Graphify was refreshed after these source and test changes.
The implementation still depends on Step 7 runtime wiring.

### Step 6 checkpoint

Added `GET /api/v1/admin/payments/invoice-assets/:asset` to the existing admin
payments group, behind admin authentication and authorization middleware. The
handler accepts only `logo` and `stamp`, maps each to a fixed embedded path,
and returns `image/png`, `Cache-Control: no-store`, and
`X-Content-Type-Options: nosniff`. Unsupported values return 404. The route
uses the existing `PermissionPaymentInvoiceAttach` permission; no customer or
static route was added.

Validation: focused asset tests passed for both embedded files, unsupported
names, and path-like values. Router authorization tests passed for anonymous,
invalid, customer, support, and finance tokens; permission mapping and existing
admin invoice JSON handler tests passed. Graphify refresh is recorded after
source updates.

### Step 7 checkpoint

`main.go` now constructs the renderer during application initialization, which
validates both embedded resources and launches the configured Chromium binary.
The payment handler receives that service, and graceful shutdown closes active
render contexts after HTTP shutdown. The production image installs Alpine
Chromium and verifies its setuid sandbox helper, sets
`CHROMIUM_EXECUTABLE=/usr/bin/chromium`, and runs the service as `appuser`.
CORS exposes `Content-Disposition`; `config/development.env.example` and
`docs/DEVELOPMENT.md` describe local browser setup.

Validation: the production image rebuilt successfully. The renderer package's
real Chromium integration test passed in that image as `appuser` with Chromium's
sandbox enabled and the container granted `SYS_ADMIN` to permit sandbox
namespaces. A temporary verification image with `pdftotext` confirmed that
Chromium generated Persian invoice text and the expected 1,250 rial values from
125 stored toman. `pdftotext` represents some joined Persian characters in a visual-order
variant and inserts Unicode direction controls; the integration test strips
those controls and checks extracted Persian text. That normalized assertion
passes. Visual PDF inspection and broader rendering cases remain in Step 8. The production image itself does not include `pdftotext`. Docker's
default seccomp/capability profile prevented Chromium sandbox startup, so the
runtime must grant `SYS_ADMIN` or supply a narrower seccomp policy that permits
Chromium's sandbox namespaces. No sandbox-disabling flag was used.
