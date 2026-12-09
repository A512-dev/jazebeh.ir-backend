# 11 Saved invoice PDF reuse and invalidation

Commit 10: `Reuse and invalidate saved invoice PDF revisions`.

## Download and publication flow

`business_flow/transaction_invoice_pdf_flow.go` coordinates authorized snapshots, metadata, the private store, and renderer. After the initial authorized snapshot transaction ends, compute its printable revision and return verified ready-file bytes on a hit. A saved-file hit does not launch Chromium for that request.

Misses admit up to nine requests per instance; Chromium still permits one active render. Acquire the invoice file lock, reload the authorized snapshot, and recheck ready metadata to avoid duplicate work. Replacement invoice IDs require their corresponding lock. Retire corrupt/missing ready rows before replacement. The existing 30-second request deadline covers queueing, locking, and rendering.

Render under the file lock, create a staging row, and publish synced PDF bytes. Then use a short authorized shared-lock transaction to compare the latest invoice ID and printable digest and promote the matching staged metadata with its checksum. Browser rendering and disk writes occur outside that database transaction. A changed revision retires the staged row and retries once; failed promotion/publication marks it for later cleanup where possible. Preserve ownership/missing-invoice HTTP mappings after rechecks.

## Invalidation and runtime integration

Admin updates calculate the persisted printable revision and mark obsolete live rows delete-pending inside the same transaction. Identical printable content retains its revision. Soft deletion marks all invoice PDFs delete-pending atomically with deleting the invoice. Metadata failures roll back the invoice change; physical removal is deferred to the cleanup commit.

Add the PDF runtime owner, inject the persistence flow through the handler, remove the temporary handler renderer adapter, and update `main.go` construction/close hooks. Startup now requires the private storage prepared by the environment commit as well as working Chromium. Include publication/reuse/revision-change/queue tests and relevant admin invalidation integration cases.

## Recorded verification

Earlier focused tests passed for publication, byte reuse after reopening a store, no extra renderer call on hits, revision-change retirement, and queue saturation. Later isolated PostgreSQL release checks verified unchanged/changed edits and deletion metadata behavior.

A mock production-image API with isolated PostgreSQL/Redis and synthetic invoices recorded:

| Request | Result |
|---|---|
| Initial download | 200; 303,649 bytes; 0.859531 seconds. |
| Download after API restart with the same volume | 200; identical bytes; 0.022777 seconds; one ready metadata row. |
| Saved-file request with a test-only browser launch counter | Identical bytes; 0.050031 seconds; zero Chromium launches during the request. |

Startup browser validation was counted separately. These are single observations, not a sustained benchmark. Temporary containers, volumes, network and services were removed/stopped. The results predate regrouping and were not rerun during consolidation; verify the constructed commit before merging it.

## Verification on the regrouped branch

`go build ./...` and focused saved-PDF/handler/service/template checks passed with the isolated PostgreSQL DSN. The run exposed a pre-existing fixture gap: the repository-backed lifecycle test lacked the PDF metadata table now used by invalidation. This commit fixes that test fixture by applying migration 0181 into its connection-local temporary schema. Production code remains identical to the reviewed branch; publication, reuse, queue bounds, and atomic admin retirement checks pass.
