# 10 Private PDF storage and revision metadata

Commit 9: `Add private PDF storage and revision metadata`.

## Schema and revision identity

Migration 0181 adds `transaction_invoice_pdfs` with UUID metadata ID, invoice ID, printable revision digest, relative path, optional SHA-256 checksum, timestamps, and `staging`, `ready`, or `delete_pending` status. A partial unique index permits only one live staging/ready row per invoice/revision; a status/update index supports cleanup. Register both migration directions after 0180. Rollback drops metadata and leaves files for separate removal.

Add `models/transaction_invoice_pdf.go`, the PDF repository interface, and `transaction_invoice_pdf_repository.go` operations for ready lookup, staging, promotion, retirement, and bounded cleanup selection/deletion. Repository writes use the active transaction context where available.

`templates/invoice_resources.go` derives SHA-256 from the same printable projection used for HTML. Sort items by saved position, distinguish absent amounts from zero, and exclude timestamps, item/row IDs, transaction UUID, and undisplayed item total. Invoice ID remains a separate key, so replacement rows cannot reuse an earlier invoice's PDF solely because printable content matches.

## Private file storage and locks

Add storage-root validation, `TransactionInvoicePDFStore`, and filesystem locks under `app/services`. Secure directories to mode 0700 and files to 0600; validate writable root and path containment. Publish through a signature-checked temporary file, sync/close, atomic rename, and directory sync. Failed writes remove partial temporary files; reads verify PDF signature and metadata checksum. Removal handles both final/temporary files and is idempotent when the directory has disappeared.

Create `.locks/000.lock` through `.locks/255.lock` once. Invoice ID modulo 256 selects a persistent inode; never remove or replace lock files. Exclusive nonblocking flock retries every 10 ms with context cancellation, while cleanup can try once without waiting. Processes sharing the volume coordinate through the same lock set.

## Recorded verification

Previous notes record passing repository/model/service checks and digest tests for printable edits, stable ordering/equivalent rows, and absent-versus-zero values. Store tests exercised shared-volume reuse, permissions, corrupt signatures/checksums, path traversal, interrupted publication, removal, lock contention/cancellation, and reusable persistent locks. Later isolated PostgreSQL 18 verification covered 0181 up/down, live revision uniqueness, promotion, and cleanup.

Keep the relevant service/storage/digest tests and metadata assertions with this commit. These checks predate regrouping; repeat focused checks and isolated schema validation. No application tests were rerun for documentation consolidation.

## Verification on the regrouped branch

`go build ./...` and focused model/repository/service/template checks passed, including private storage permissions, atomic writes, checksum/path rejection, locks, and revision digests. Migration 0181 was applied and rolled back in a disposable PostgreSQL schema; staging/ready uniqueness and reuse of a retired revision key were verified.
