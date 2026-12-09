# 12 Obsolete invoice PDF cleanup

Commit 11: `Clean up obsolete invoice PDF files`.

## Background cleanup

`business_flow/transaction_invoice_pdf_cleanup.go` selects up to 100 delete-pending records or staging rows older than two minutes. For each candidate, try the same invoice file lock without waiting, reread metadata, recheck eligibility and invoice/path identity, remove temporary/final files, then delete eligible metadata.

Skip held locks. File or metadata errors leave the row available for retry and do not stop the pass. Ready PDFs do not expire. Invoice deletion and metadata retirement are atomic; physical removal is separate.

`app/scheduler/transaction_invoice_pdf_cleanup_scheduler.go` runs a pass immediately and every minute. Register it in `main.go`; shutdown cancels and joins the worker. Include cleanup retry/held-lock tests and the remaining PDF PostgreSQL lifecycle assertions.

## Recorded release verification

The implementation notes record passing cleanup/service/repository/scheduler/business-flow/root checks. A focused cleanup test verified invalid paths retain metadata, held locks skip removal, and a later pass removes files and metadata. An isolated PostgreSQL 18 cluster verified migration 0181 up/down, uniqueness, promotion, cleanup, and admin invalidation/deletion.

The later release checkpoint recorded passing Swagger generation, focused invoice tests with race detection, `make ci-test-unit`, `make build`, and `git diff --check`, plus Graphify refresh. Tests needing local HTTP listeners passed after local socket access was available. Production-image setup, rendering, and download/restart verification is summarized in [note 07](07-invoice-pdf-environments.md), [note 08](08-persian-invoice-pdf-renderer.md), and [note 11](11-invoice-pdf-reuse-invalidation.md).

These results apply to the original branch and must be repeated as appropriate on the reconstructed commits. This Markdown consolidation reran no application/database/browser checks. Broader visual rendering cases and separate frontend deployment coordination remain follow-up work; restoring Chromium sandbox isolation is tracked in `TODO.md`.

## Verification on the regrouped branch

The final build, complete focused invoice/receipt/payment checks (including isolated PostgreSQL), and `make ci-test-unit` with race detection passed. Cleanup retry, held-lock behavior, metadata lifecycle, and migration up/down checks passed. Production/config/schema/assets/generated APIs match arshiaDev exactly; the only non-note difference is the isolated fixture correction documented in commit 10. The consolidated overview indexes all 11 commits and preserves the original file inventory.

All 11 committed revisions also built independently in a disposable worktree. The main working copy now uses the review branch; `make graphify-update` refreshed its graph/report/offline viewer. Temporary verification worktrees were removed and the isolated PostgreSQL cluster was stopped.
