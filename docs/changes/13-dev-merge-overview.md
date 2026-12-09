# 13 Dev merge overview

At the reviewed December 8, 2026 tip, `arshiaDev` contains **54 commits after the last shared merge**, producing **104 files with a net difference: 73 added and 31 modified**. Git reports **10,340 added lines and 266 removed lines**, plus three new binary assets. These counts precede the uncommitted documentation consolidation. The changes build out receipt notes and a structured transaction invoice system, then extend it with customer PDF downloads and private saved PDF revisions.

This overview describes the final branch contents, including later changes that supersede earlier implementations. It is the inventory for preparing sensible commits onto `dev`; it does not merge or rewrite either branch.

## Comparison boundary

- Baseline: `b19986cbf78bb2397dc623ee2058db2f71c795d6` (`dev` and locally cached `arshiaOrigin/dev`), the merge into `arshiaDev` on **December 5, 2026 at 12:44:38 Tehran time**.
- Reviewed tip: `4f07fa20953e2df4f47f1bb7a3e1b210835c6f12` (`arshiaDev`), `Milestone 4 step 3: Verify saved PDF downloads`.
- `git merge-base dev arshiaDev` equals the baseline. Local `dev` is an ancestor of the reviewed tip; there are zero commits unique to `dev` and 54 unique to `arshiaDev`.
- The working tree was clean when the review began. The 104-file inventory below describes the fixed reviewed tip, before this documentation consolidation. Current commit notes and their index are listed separately below.
- Scope is the local branches and cached remote references. Remote branches were not fetched.

Reproduce the inventory with `git diff --name-status b19986cb 4f07fa20` and the history with `git log --reverse --oneline b19986cb..4f07fa20`. Using the fixed hashes keeps this review reproducible after branches move.

## Final behavior by area

| Area | Final behavior | Main dependencies |
|---|---|---|
| Receipt notes | Customers can submit an optional note of up to 2,000 characters; customer/admin lists return saved notes, including empty notes. | DTO, receipt model, payment flows/handlers, migration 0177, focused tests and API docs. |
| Structured admin invoices | Admins can create, read, edit, and soft-delete an invoice associated with a transaction. Saved headers/items preserve null versus omitted values. Dates default to the current Jalali date in Tehran. | Invoice DTOs/models/repository, calculation and mapping helpers, admin handlers/routes/permissions, migration 0178. |
| Invoice amounts | Item `total` is editable and defaults from quantity × unit price when available. `line_total` is calculated after discount, and subtotal sums line totals. Supplied subtotal/line-total fields do not override these calculations. Tax defaults to 10%; explicit tax/payable overrides follow request and dependency rules. | Calculation flow, DTO compatibility, tests, migration 0180. |
| Invoice exclusivity and detach | Uploaded external invoices and active structured invoices exclude each other. Parent transaction locks serialize writes. Admins can detach an uploaded association without deleting the file; structured invoices use their own deletion flow. Detach is audited. | Shared payment/admin flow changes, transaction locks/repository, audit helper/model, migration 0179. |
| Proforma previews | Receipt-based and amount-based previews share construction and language validation, include unit/unit price/decimal-string quantity, and use updated Persian service wording. | Existing payment flow and invoice default constants. |
| Customer access and discovery | History and admin lists expose the active structured invoice ID. Only the active transaction owner can download its invoice. Issuance requests reject either existing invoice type before cooldown processing. | Authorized snapshot flow, shared read locks, history joins/mapping, handler/router tests. |
| PDF rendering | Customer success responses are Persian PDF attachments; admin invoice APIs keep JSON. Embedded assets, an RTL template, and Chromium render saved values. No-store applies before customer authentication; CORS exposes the download filename. | Templates/assets, chromedp dependencies, renderer, protected admin assets, runtime wiring, production image. |
| Saved PDF revisions | Authorized downloads reuse a verified PDF for the same printable revision. Misses use filesystem locks and bounded rendering; publication rechecks authorization/revision. Edits/deletion retire old PDFs. Cleanup runs at startup and every minute. | PDF model/repository, private store, locks, publication flow, cleanup scheduler, migration 0181 and persistent storage configuration. |

## Changes that supersede earlier work

These are confirmed examples of changed decisions, rather than a claim that every historical hunk has been audited:

1. **Customer JSON becomes customer PDF.** `67e11acd` introduced a JSON invoice response. `09e56b39` replaced customer success responses with PDF attachments. The customer lookup/ownership checks remain useful; the intermediate JSON response and its examples should not define the final customer contract. Admin invoice JSON remains current.
2. **Manually entered line totals become derived amounts.** The earlier implementation and original part 3 note describe editable `line_total` and explicit subtotal overrides. `bbbbca62` establishes editable pre-discount `total`, calculated `line_total`, server-calculated subtotal, and migration 0180. The final rules are consolidated in [note 04](04-transaction-invoice-calculations-lifecycle.md). Preserve omitted/null/update handling while grouping the final amount behavior.
3. **Rendering every download becomes revision reuse.** Later PDF milestones add ready-file reuse, coordinated misses, staging/promotion, retirement, and cleanup. A final commit sequence can introduce rendering and then persistence deliberately without retaining all the intermediate checkpoint commits.
4. **Chromium sandbox configuration changes.** `329f49f1` explicitly kept Chromium's sandbox enabled. `07602829` switches to `--no-sandbox` for the target production container and sets its home to `/tmp`. The Dockerfile still installs/verifies the sandbox helper. `TODO.md` records restoring stronger renderer isolation as unfinished deployment work; older sandbox-enabled statements do not describe the current renderer setting.
5. **A temporary documentation filename disappears through a rename.** History touches 105 distinct paths. `docs/changes/04-transaction-invoice-part-2-database-models.md` was added in `2299a23f`, then renamed to `docs/changes/03.1-transaction-invoice-part-2-database-models.md` in `b08018e5`. Both branches lack the old path, so it contributes no net file change. The resulting note is included below.

No commit subjects in this range explicitly identify a revert. No other historically touched path has returned completely to its baseline contents. This does **not** mean every earlier behavior survives: the examples above show why the final diff is more useful than replaying commit subjects.

The original 15 change notes included intermediate contracts, pending markers, and repeated validation checkpoints. They have now been consolidated into the 11 commit notes below. The replacement notes describe final behavior, preserve relevant historical validation and limitations, and remove obsolete JSON success examples, manual-line-total rules, and sandbox-enabled deployment instructions. The original texts remain in Git history.

## Complete file inventory

`A` means added relative to the merge baseline; `M` means modified. Line counts describe the original reviewed baseline-to-tip diff, not the uncommitted note consolidation. Original note paths are retained as historical labels; their adjacent links point to the consolidated replacements. No files were deleted or renamed in that original baseline-to-tip diff.

### Application and HTTP layer

27 files.

| Status | File | Lines | Change |
|---|---|---|---|
| M | [app/authorization/registry.go](../../app/authorization/registry.go) | +7 / −0 | Register invoice CRUD, uploaded-invoice detach, and private asset routes under the existing invoice permission. |
| M | [app/authorization/registry_test.go](../../app/authorization/registry_test.go) | +20 / −0 | Check permission mappings for invoice and asset routes. |
| M | [app/dto/payment_dto.go](../../app/dto/payment_dto.go) | +46 / −34 | Add receipt notes, customer/admin transaction invoice IDs, and the uploaded-invoice detach response. |
| A | [app/dto/transaction_invoice_dto.go](../../app/dto/transaction_invoice_dto.go) | +151 / −0 | Add invoice create/update/read types, presence-aware optional fields, line items, and Swagger request shapes. |
| A | [app/dto/transaction_invoice_dto_test.go](../../app/dto/transaction_invoice_dto_test.go) | +71 / −0 | Check omitted, null, zero, empty-string, and empty-item-array distinctions. |
| A | [app/dto/transaction_invoice_swagger_test.go](../../app/dto/transaction_invoice_swagger_test.go) | +77 / −0 | Check generated invoice schemas, customer PDF contract, history IDs, and tolerated calculated fields. |
| A | [app/handlers/payment_admin_detach_invoice_test.go](../../app/handlers/payment_admin_detach_invoice_test.go) | +78 / −0 | Check uploaded-invoice detach responses and error mapping. |
| M | [app/handlers/payment_admin_handler.go](../../app/handlers/payment_admin_handler.go) | +220 / −6 | Wire structured invoice CRUD and uploaded-invoice detach; reject immutable association/number fields on updates; document receipt notes. |
| A | [app/handlers/payment_admin_invoice_assets_handler.go](../../app/handlers/payment_admin_invoice_assets_handler.go) | +33 / −0 | Serve embedded logo and stamp images through the protected admin API. |
| A | [app/handlers/payment_admin_invoice_assets_handler_test.go](../../app/handlers/payment_admin_invoice_assets_handler_test.go) | +52 / −0 | Check image bytes, content types, cache headers, and unknown assets. |
| M | [app/handlers/payment_handler.go](../../app/handlers/payment_handler.go) | +96 / −7 | Add the authenticated customer PDF download handler and dependencies; document receipt-note submission/listing. |
| M | [app/handlers/payment_limit_test.go](../../app/handlers/payment_limit_test.go) | +3 / −3 | Adapt existing payment-limit tests to the expanded payment handler constructor. |
| A | [app/handlers/payment_transaction_invoice_test.go](../../app/handlers/payment_transaction_invoice_test.go) | +132 / −0 | Check customer PDF responses, headers, authorization/lookup errors, and renderer failure. |
| A | [app/handlers/tests/payment_receipt_note_test.go](../../app/handlers/tests/payment_receipt_note_test.go) | +167 / −0 | Check note submission, validation, and customer/admin receipt-list responses. |
| A | [app/handlers/transaction_invoice_admin_handler_test.go](../../app/handlers/transaction_invoice_admin_handler_test.go) | +75 / −0 | Check invoice CRUD handlers and rejection of immutable update fields. |
| A | [app/middleware/transaction_invoice_authorization_test.go](../../app/middleware/transaction_invoice_authorization_test.go) | +55 / −0 | Check admin invoice authorization against existing payment permissions. |
| M | [app/router/routes.go](../../app/router/routes.go) | +13 / −0 | Register customer/admin invoice, detach, and asset routes; set customer no-store before authentication; expose Content-Disposition through CORS. |
| A | [app/router/transaction_invoice_auth_test.go](../../app/router/transaction_invoice_auth_test.go) | +258 / −0 | Exercise customer and admin authorization through the actual router. |
| A | [app/scheduler/transaction_invoice_pdf_cleanup_scheduler.go](../../app/scheduler/transaction_invoice_pdf_cleanup_scheduler.go) | +34 / −0 | Run PDF cleanup at startup and every minute, with cancellation on shutdown. |
| A | [app/services/transaction_invoice_pdf_lock.go](../../app/services/transaction_invoice_pdf_lock.go) | +146 / −0 | Coordinate rendering and cleanup with 256 persistent filesystem locks and cancellable waits. |
| A | [app/services/transaction_invoice_pdf_runtime.go](../../app/services/transaction_invoice_pdf_runtime.go) | +40 / −0 | Own startup, store/renderer access, and renderer shutdown as one runtime component. |
| A | [app/services/transaction_invoice_pdf_service.go](../../app/services/transaction_invoice_pdf_service.go) | +274 / −0 | Render Persian invoice HTML with Chromium; validate startup/output, restrict resources, bound concurrency, and use the current no-sandbox deployment setting. |
| A | [app/services/transaction_invoice_pdf_service_test.go](../../app/services/transaction_invoice_pdf_service_test.go) | +126 / −0 | Check renderer validation, cancellation, executable resolution, and opt-in real Chromium rendering. |
| A | [app/services/transaction_invoice_pdf_storage_validation.go](../../app/services/transaction_invoice_pdf_storage_validation.go) | +47 / −0 | Create and validate a private writable PDF storage root. |
| A | [app/services/transaction_invoice_pdf_storage_validation_test.go](../../app/services/transaction_invoice_pdf_storage_validation_test.go) | +38 / −0 | Check storage permissions, probe cleanup, and invalid root paths. |
| A | [app/services/transaction_invoice_pdf_store.go](../../app/services/transaction_invoice_pdf_store.go) | +264 / −0 | Publish PDFs atomically, restrict paths/permissions, verify checksums, and remove final/temporary files. |
| A | [app/services/transaction_invoice_pdf_store_test.go](../../app/services/transaction_invoice_pdf_store_test.go) | +228 / −0 | Check shared-volume reuse, invalid/corrupt paths/files, failed writes, deletion, lock cancellation, and lock reuse. |

### Business flows

18 files.

| Status | File | Lines | Change |
|---|---|---|---|
| M | [business_flow/audit_logging.go](../../business_flow/audit_logging.go) | +7 / −4 | Return audit serialization/save errors so callers can observe failures; existing callers can retain best-effort behavior. |
| A | [business_flow/audit_logging_test.go](../../business_flow/audit_logging_test.go) | +48 / −0 | Check audit context fields and propagation of save errors. |
| M | [business_flow/errors.go](../../business_flow/errors.go) | +21 / −15 | Add invoice ownership, existence, exclusivity, association, and calculation-overflow errors. |
| A | [business_flow/invoice_issue_cooldown_test.go](../../business_flow/invoice_issue_cooldown_test.go) | +111 / −0 | Check customer-wide issuance cooldown and release after SMS failure. |
| M | [business_flow/payment_admin_flow.go](../../business_flow/payment_admin_flow.go) | +152 / −26 | Map receipt notes/admin invoice IDs; serialize external invoice attachment; add idempotent uploaded-invoice detach with audit logging. |
| M | [business_flow/payment_flow.go](../../business_flow/payment_flow.go) | +83 / −131 | Persist/list receipt notes; expose history invoice IDs; share proforma construction and add unit/price/quantity; reject issuance when either invoice type exists. |
| A | [business_flow/tests/payment_receipt_note_test.go](../../business_flow/tests/payment_receipt_note_test.go) | +108 / −0 | Check receipt-note mapping in customer/admin business flows. |
| A | [business_flow/transaction_history_invoice_id_test.go](../../business_flow/transaction_history_invoice_id_test.go) | +49 / −0 | Check history serialization of present and absent structured invoice IDs. |
| A | [business_flow/transaction_invoice_calculation_flow.go](../../business_flow/transaction_invoice_calculation_flow.go) | +258 / −0 | Implement invoice defaults, exact quantity calculations, editable pre-discount totals, calculated line totals/subtotal, tax/payable dependencies, and overflow checks. |
| A | [business_flow/transaction_invoice_exclusivity_integration_test.go](../../business_flow/transaction_invoice_exclusivity_integration_test.go) | +607 / −0 | Exercise PostgreSQL invoice lifecycle, external/structured exclusivity, locking, buyer ownership, detach, and history projections. |
| A | [business_flow/transaction_invoice_flow.go](../../business_flow/transaction_invoice_flow.go) | +331 / −0 | Coordinate invoice CRUD and authorized snapshots with transaction locks; retire PDF revisions on edit/deletion. |
| A | [business_flow/transaction_invoice_flow_test.go](../../business_flow/transaction_invoice_flow_test.go) | +903 / −0 | Cover defaults, optional values, calculations, updates/items, persistence, ownership, exclusivity, and issuance checks. |
| A | [business_flow/transaction_invoice_mapping.go](../../business_flow/transaction_invoice_mapping.go) | +191 / −0 | Map optional request fields, defaults, ordered items, response snapshots, and safe copies. |
| A | [business_flow/transaction_invoice_pdf_cleanup.go](../../business_flow/transaction_invoice_pdf_cleanup.go) | +57 / −0 | Recheck cleanup candidates under invoice locks and remove retired/stale-staging files and metadata. |
| A | [business_flow/transaction_invoice_pdf_cleanup_test.go](../../business_flow/transaction_invoice_pdf_cleanup_test.go) | +75 / −0 | Check cleanup retry after file-removal failure. |
| A | [business_flow/transaction_invoice_pdf_flow.go](../../business_flow/transaction_invoice_pdf_flow.go) | +171 / −0 | Reuse verified ready PDFs; coordinate misses; render/stage/publish/promote with authorized revision rechecks and a retry for changed revisions. |
| A | [business_flow/transaction_invoice_pdf_flow_test.go](../../business_flow/transaction_invoice_pdf_flow_test.go) | +130 / −0 | Check publication/reuse, changed revisions, and bounded queue saturation. |
| A | [business_flow/transaction_invoice_pdf_postgres_test.go](../../business_flow/transaction_invoice_pdf_postgres_test.go) | +103 / −0 | Check PDF migrations, metadata lifecycle, uniqueness, and cleanup against isolated PostgreSQL. |

### Models and repositories

10 files.

| Status | File | Lines | Change |
|---|---|---|---|
| M | [models/audit_log.go](../../models/audit_log.go) | +1 / −0 | Add the uploaded-invoice detach audit action constant. |
| M | [models/deposit_receipt.go](../../models/deposit_receipt.go) | +1 / −0 | Add persisted receipt note field. |
| M | [models/transaction.go](../../models/transaction.go) | +3 / −0 | Add read-only transaction_invoice_id projection for history/admin lists, excluded from migrations. |
| A | [models/transaction_invoice.go](../../models/transaction_invoice.go) | +63 / −0 | Add invoice header and ordered item models with nullable saved fields. |
| A | [models/transaction_invoice_pdf.go](../../models/transaction_invoice_pdf.go) | +29 / −0 | Add saved PDF metadata model and staging/ready/delete-pending statuses. |
| M | [repository/interfaces.go](../../repository/interfaces.go) | +22 / −0 | Define invoice and PDF metadata persistence contracts. |
| A | [repository/transaction_invoice_lock_test.go](../../repository/transaction_invoice_lock_test.go) | +18 / −0 | Require an active database transaction for shared/update invoice locks. |
| A | [repository/transaction_invoice_pdf_repository.go](../../repository/transaction_invoice_pdf_repository.go) | +156 / −0 | Implement ready/staged revision operations, promotion, retirement, and bounded cleanup queries/deletion. |
| A | [repository/transaction_invoice_repository.go](../../repository/transaction_invoice_repository.go) | +188 / −0 | Persist invoice headers/items atomically, load active invoices, preserve omitted items, replace supplied items, and soft-delete. |
| M | [repository/transaction_repository.go](../../repository/transaction_repository.go) | +48 / −7 | Add shared/update parent locks, active invoice joins for customer/admin lists, and targeted external invoice metadata removal. |

### Migrations

13 files.

| Status | File | Lines | Change |
|---|---|---|---|
| A | [migrations/0177_add_note_to_deposit_receipts.sql](../../migrations/0177_add_note_to_deposit_receipts.sql) | +9 / −0 | Add non-null receipt note text with an empty-string default. |
| A | [migrations/0177_add_note_to_deposit_receipts_down.sql](../../migrations/0177_add_note_to_deposit_receipts_down.sql) | +9 / −0 | Remove receipt note column on rollback. |
| A | [migrations/0178_create_transaction_invoices.sql](../../migrations/0178_create_transaction_invoices.sql) | +89 / −0 | Create invoice numbering sequence, soft-deletable invoice headers, ordered items, and one-active-invoice-per-transaction index. |
| A | [migrations/0178_create_transaction_invoices_down.sql](../../migrations/0178_create_transaction_invoices_down.sql) | +10 / −0 | Drop invoice tables and numbering sequence. |
| A | [migrations/0179_add_admin_detach_invoice_audit_action.sql](../../migrations/0179_add_admin_detach_invoice_audit_action.sql) | +2 / −0 | Add the uploaded-invoice detach action to the audit enum. |
| A | [migrations/0179_add_admin_detach_invoice_audit_action_down.sql](../../migrations/0179_add_admin_detach_invoice_audit_action_down.sql) | +1 / −0 | Document intentional no-op rollback for the PostgreSQL enum value. |
| A | [migrations/0180_add_invoice_item_total.sql](../../migrations/0180_add_invoice_item_total.sql) | +7 / −0 | Add editable item total and backfill from existing line total plus discount. |
| A | [migrations/0180_add_invoice_item_total_down.sql](../../migrations/0180_add_invoice_item_total_down.sql) | +4 / −0 | Remove item total and restore the preceding schema comment. |
| A | [migrations/0181_create_transaction_invoice_pdfs.sql](../../migrations/0181_create_transaction_invoice_pdfs.sql) | +27 / −0 | Create PDF revision metadata, lifecycle status constraint, live-revision uniqueness, and cleanup index. |
| A | [migrations/0181_create_transaction_invoice_pdfs_down.sql](../../migrations/0181_create_transaction_invoice_pdfs_down.sql) | +8 / −0 | Drop PDF metadata; generated files need separate removal. |
| M | [migrations/README.md](../../migrations/README.md) | +27 / −5 | Update schema reference and ordered migration inventory through 0181. |
| M | [migrations/run_all_down.sql](../../migrations/run_all_down.sql) | +15 / −0 | Register rollback migrations in reverse dependency order. |
| M | [migrations/run_all_up.sql](../../migrations/run_all_up.sql) | +15 / −0 | Register migrations 0177 through 0181 in deployment order. |

### Templates and date utilities

9 files.

| Status | File | Lines | Change |
|---|---|---|---|
| A | [templates/invoice_assets/invoice-font.otf](../../templates/invoice_assets/invoice-font.otf) | binary | Add embedded font for Persian invoice rendering. |
| A | [templates/invoice_assets/logo.png](../../templates/invoice_assets/logo.png) | binary | Add embedded invoice logo. |
| A | [templates/invoice_assets/stamp.png](../../templates/invoice_assets/stamp.png) | binary | Add embedded invoice stamp. |
| A | [templates/invoice_resources.go](../../templates/invoice_resources.go) | +265 / −0 | Embed assets/templates; produce escaped printable HTML, Persian numbers, rial display amounts, stable item order, and printable revision digests. |
| A | [templates/invoice_resources_test.go](../../templates/invoice_resources_test.go) | +71 / −0 | Check revision digest sensitivity, stable ordering, and absent-versus-zero amounts. |
| A | [templates/transaction_invoice.css](../../templates/transaction_invoice.css) | +53 / −0 | Style the Persian RTL A4 landscape invoice layout. |
| A | [templates/transaction_invoice_fa.html](../../templates/transaction_invoice_fa.html) | +108 / −0 | Add printable saved-invoice markup for seller/buyer, items, amounts, bank details, logo, and stamp. |
| A | [utils/jalali.go](../../utils/jalali.go) | +56 / −0 | Convert Gregorian dates to Jalali and obtain today's invoice date in Tehran. |
| A | [utils/jalali_test.go](../../utils/jalali_test.go) | +26 / −0 | Check Gregorian-to-Jalali conversion at representative date boundaries. |

### Runtime configuration and dependencies

7 files.

| Status | File | Lines | Change |
|---|---|---|---|
| M | [config/development.env.example](../../config/development.env.example) | +6 / −0 | Add Chromium executable guidance, private PDF storage root, and a mock admin deposit reviewer. |
| M | [config/production.go](../../config/production.go) | +5 / −0 | Load TRANSACTION_INVOICE_PDF_STORAGE_ROOT into scheduler configuration. |
| M | [docker-compose.beta.yml](../../docker-compose.beta.yml) | +2 / −0 | Configure private PDF storage under the data mount and set container HOME to /tmp. |
| M | [docker/Dockerfile.production](../../docker/Dockerfile.production) | +8 / −4 | Install Chromium and verify its executable/sandbox helper; create private PDF data directory; configure CHROMIUM_EXECUTABLE. |
| M | [go.mod](../../go.mod) | +3 / −0 | Add chromedp, cdproto, and their new indirect JSON dependency. |
| M | [go.sum](../../go.sum) | +6 / −0 | Add checksums for the new Chromium client dependencies. |
| M | [main.go](../../main.go) | +33 / −2 | Wire invoice repositories/flows/handlers, start PDF runtime and cleanup, and close runtime during shutdown or failed initialization. |

### Documentation and follow-up work

20 files.

| Status | File | Lines | Change |
|---|---|---|---|
| M | [TODO.md](../../TODO.md) | +10 / −0 | Record outstanding Chromium sandbox isolation work. |
| M | [docs/DEVELOPMENT.md](../../docs/DEVELOPMENT.md) | +12 / −0 | Document Chromium, private PDF storage, and focused renderer verification. |
| A | `docs/changes/02-deposit-receipt-notes.md` → [02](02-deposit-receipt-notes.md) | +52 / −0 | Record receipt-note contract, implementation, and verification. |
| A | `docs/changes/03-transaction-invoice-part-1-integration-points.md` → [03](03-transaction-invoice-models-repositories.md), [04](04-transaction-invoice-calculations-lifecycle.md) | +76 / −0 | Record original invoice integration points and staged implementation plan. |
| A | `docs/changes/03.1-transaction-invoice-part-2-database-models.md` → [03](03-transaction-invoice-models-repositories.md) | +79 / −0 | Record invoice schema/models and migration verification; renamed from the temporary 04-prefixed note. |
| A | `docs/changes/03.2-transaction-invoice-part-3.md` → [04](04-transaction-invoice-calculations-lifecycle.md) | +33 / −0 | Record DTOs, calculations, defaults, and update semantics, including intermediate rules later superseded. |
| A | `docs/changes/04-transaction-invoice-part-4-exclusivity.md` → [04](04-transaction-invoice-calculations-lifecycle.md), [05](05-admin-invoice-management-detach.md) | +52 / −0 | Record external/structured invoice exclusivity and locking. |
| A | `docs/changes/05-transaction-invoice-part-5-admin-api.md` → [05](05-admin-invoice-management-detach.md) | +37 / −0 | Record admin invoice endpoints and handler validation. |
| A | `docs/changes/06-transaction-invoice-part-6-verification.md` → [05](05-admin-invoice-management-detach.md), [12](12-invoice-pdf-cleanup.md) | +27 / −0 | Record invoice verification work and its scope at that stage. |
| A | `docs/changes/07-transaction-invoice-schema-router-verification.md` → [05](05-admin-invoice-management-detach.md), [09](09-customer-invoice-pdf-downloads.md) | +11 / −0 | Record schema, generated API documentation, and router checks. |
| A | `docs/changes/08-transaction-invoice-detach.md` → [05](05-admin-invoice-management-detach.md) | +13 / −0 | Record uploaded-invoice detach behavior and admin list discovery IDs. |
| A | `docs/changes/09-invoice-detach-audit.md` → [03](03-transaction-invoice-models-repositories.md), [05](05-admin-invoice-management-detach.md) | +5 / −0 | Record detach audit error handling and migration 0179. |
| A | `docs/changes/10-changes until proforma and invoice are done.md` → [06](06-proforma-unit-pricing-quantity.md) | +8 / −0 | Record shared proforma construction, localized units, and Persian service wording. |
| A | `docs/changes/11-proforma-quantity.md` → [06](06-proforma-unit-pricing-quantity.md) | +5 / −0 | Record proforma unit price and decimal-string quantity. |
| A | `docs/changes/12-invoice-line-totals.md` → [03](03-transaction-invoice-models-repositories.md), [04](04-transaction-invoice-calculations-lifecycle.md) | +7 / −0 | Record final editable total/calculated line total semantics, subtotal authority, and migration 0180. |
| A | `docs/changes/13-buyer-transaction-invoices.md` → [04](04-transaction-invoice-calculations-lifecycle.md), [09](09-customer-invoice-pdf-downloads.md) | +80 / −0 | Record buyer access, discovery, issuance guards, and verification; its original JSON success contract is superseded by the PDF contract now in note 09. |
| A | `docs/changes/14-transaction-invoice-pdf.md` → [07](07-invoice-pdf-environments.md), [08](08-persian-invoice-pdf-renderer.md), [09](09-customer-invoice-pdf-downloads.md), [10](10-invoice-pdf-storage-metadata.md), [11](11-invoice-pdf-reuse-invalidation.md), [12](12-invoice-pdf-cleanup.md) | +411 / −0 | Record customer PDF contract, templates/runtime, persistent revisions, cleanup, production verification, and deployment follow-ups. |
| M | [docs/docs.go](../../docs/docs.go) | +701 / −7 | Regenerate Go-embedded Swagger for receipt notes, invoice APIs, PDF downloads, detach, assets, and discovery IDs. |
| M | [docs/swagger.json](../../docs/swagger.json) | +701 / −7 | Regenerate the JSON Swagger artifact for the same final API surface. |
| M | [docs/swagger.yaml](../../docs/swagger.yaml) | +470 / −8 | Regenerate the YAML Swagger artifact for the same final API surface. |

## Consolidated commit notes

The 11 notes below replace the 15 overlapping receipt/invoice notes from the reviewed tip. Note 02 is rewritten in place; the 14 other old note files are removed after their relevant content is incorporated. The planning overview is renamed from 15 to 13 to follow the commit notes. No duplicate archive is added; Git retains the old versions. Note 01 and unrelated unnumbered change notes predate the merge baseline and remain unchanged.

Each note identifies its commit, changes, final behavior, deployment effects, and validation evidence. Original implementation results are labeled historical; the final section of each note records checks on the regrouped branch.

| Commit | Subject | Markdown note included with that commit |
|---|---|---|
| 1 | `Add notes to deposit receipts` | [02-deposit-receipt-notes.md](02-deposit-receipt-notes.md) |
| 2 | `Add transaction invoice models and repositories` | [03-transaction-invoice-models-repositories.md](03-transaction-invoice-models-repositories.md) |
| 3 | `Implement transaction invoice calculations and lifecycle rules` | [04-transaction-invoice-calculations-lifecycle.md](04-transaction-invoice-calculations-lifecycle.md) |
| 4 | `Expose admin invoice management and audited detach` | [05-admin-invoice-management-detach.md](05-admin-invoice-management-detach.md) |
| 5 | `Add unit pricing and quantities to proforma previews` | [06-proforma-unit-pricing-quantity.md](06-proforma-unit-pricing-quantity.md) |
| 6 | `Configure invoice PDF development and production environments` | [07-invoice-pdf-environments.md](07-invoice-pdf-environments.md) |
| 7 | `Add Persian invoice templates and Chromium rendering` | [08-persian-invoice-pdf-renderer.md](08-persian-invoice-pdf-renderer.md) |
| 8 | `Expose customer invoice PDF downloads` | [09-customer-invoice-pdf-downloads.md](09-customer-invoice-pdf-downloads.md) |
| 9 | `Add private PDF storage and revision metadata` | [10-invoice-pdf-storage-metadata.md](10-invoice-pdf-storage-metadata.md) |
| 10 | `Reuse and invalidate saved invoice PDF revisions` | [11-invoice-pdf-reuse-invalidation.md](11-invoice-pdf-reuse-invalidation.md) |
| 11 | `Clean up obsolete invoice PDF files` | [12-invoice-pdf-cleanup.md](12-invoice-pdf-cleanup.md) |

## Feature commit sequence

The five feature groups are split into a few commits with focused review subjects: data structures and persistence, business behavior, API integration, and deployment configuration. The review branch contains **11 commits**. Receipt notes and proforma improvements are small enough to remain one commit each.

Each commit includes the tests relevant to its own changes and an update to a related numbered Markdown note. API commits include the corresponding generated Swagger changes. Environment files form a dedicated setup commit, as requested. Shared files can appear in several commits, with only the changes needed for that subject introduced each time.

### Feature 1 Receipt notes

| Order | Commit subject | Included changes |
|---|---|---|
| 1 | `Add notes to deposit receipts` | Migration 0177 up/down and manifest entries; receipt model and payment DTO fields; submit/list mapping and validation; handler/flow tests; receipt-note Swagger changes; [note 02](02-deposit-receipt-notes.md). |

### Feature 2 Admin transaction invoice management

| Order | Commit subject | Included changes |
|---|---|---|
| 2 | `Add transaction invoice models and repositories` | Invoice/header/item models; request/response DTOs and optional-field support; invoice repository contract/implementation; transaction lock helpers; migrations 0178–0180 up/down and manifests, including the detach audit enum; structural and optional-field tests; schema documentation and [note 03](03-transaction-invoice-models-repositories.md). |
| 3 | `Implement transaction invoice calculations and lifecycle rules` | Creation defaults, Jalali utilities, final total/discount/tax/payable calculations, mapping and update semantics, CRUD business flow, transaction locking, external/structured exclusivity, existing issuance-request conflict checks, constructor dependencies, and focused lifecycle/calculation tests; [note 04](04-transaction-invoice-calculations-lifecycle.md). |
| 4 | `Expose admin invoice management and audited detach` | Admin CRUD handlers/routes/permissions and runtime wiring; admin list invoice-ID projection; uploaded-invoice detach flow/handler; audit action/model/helper error handling; handler, authorization, router and PostgreSQL integration assertions available at this point; generated API docs; [note 05](05-admin-invoice-management-detach.md). |

The structure commit adds the new invoice types and data-access code within the existing package layout. It does not introduce an unrelated repository-wide reorganization. It includes the final DTO/schema shape, so the logic commit can implement the final calculation rules directly. Audit enum migration 0179 is prepared with the schema; detach behavior arrives in commit 4.

### Feature 3 Proforma preview improvements

| Order | Commit subject | Included changes |
|---|---|---|
| 5 | `Add unit pricing and quantities to proforma previews` | Shared receipt/amount preview construction, language normalization, localized service units and Persian description, unit price, decimal-string quantity, relevant verification, and [note 06](06-proforma-unit-pricing-quantity.md). |

### Feature 4 Customer invoice PDF downloads

| Order | Commit subject | Included changes |
|---|---|---|
| 6 | `Configure invoice PDF development and production environments` | All environment/deployment changes: `config/development.env.example`, the PDF storage setting in `config/production.go`, `docker-compose.beta.yml`, `docker/Dockerfile.production`, and `docs/DEVELOPMENT.md`; Chromium installation/executable, container HOME, private storage path/directory, and mock reviewer example; [note 07](07-invoice-pdf-environments.md). |
| 7 | `Add Persian invoice templates and Chromium rendering` | Embedded font/logo/stamp, Persian HTML/CSS, printable data projection, escaped HTML and number formatting, Chromium service, chromedp dependencies/checksums, renderer tests, current sandbox setting and its TODO, and [note 08](08-persian-invoice-pdf-renderer.md). The renderer is available but not yet started by the API. |
| 8 | `Expose customer invoice PDF downloads` | Authorized customer snapshots and shared read locks; customer history invoice IDs; PDF handler/route and dependencies; no-store headers, CORS filename exposure, private admin asset endpoint; renderer startup/shutdown wiring; handler/router/ownership/history tests and generated API docs; [note 09](09-customer-invoice-pdf-downloads.md). |

Commit 6 prepares both development and production before startup begins to require Chromium in commit 8. The storage root setting can be introduced before consumers use it. Commit 7 keeps the browser/template implementation readable independently of HTTP integration. At commit 8, successful downloads render on demand; the customer endpoint first appears with its final PDF success contract, without an intermediate JSON version.

### Feature 5 Saved PDF revisions and cleanup

| Order | Commit subject | Included changes |
|---|---|---|
| 9 | `Add private PDF storage and revision metadata` | Migration 0181 up/down and manifest entries; PDF metadata model/repository; printable revision digest; storage-root validation, atomic publication, checksum checks and persistent filesystem locks; focused metadata/store/lock/digest tests; [note 10](10-invoice-pdf-storage-metadata.md). |
| 10 | `Reuse and invalidate saved invoice PDF revisions` | Ready-file reuse, bounded misses, authorized revision rechecks, staging/promotion and changed-revision retry; retirement on admin edit/deletion; PDF runtime owner and main/handler wiring to the persistence flow; publication/invalidation tests and [note 11](11-invoice-pdf-reuse-invalidation.md). |
| 11 | `Clean up obsolete invoice PDF files` | Cleanup flow, stale staging and retired revision removal, retry/recheck tests, startup/minute scheduler, shutdown cancellation and main wiring, remaining PostgreSQL lifecycle checks, and [note 12](12-invoice-pdf-cleanup.md). |

The file store and its locks stay together in commit 9 because the current store constructor initializes the lock set. Cleanup follows publication in commit 11, keeping normal request behavior and background removal separate. Commit 10 switches startup from the standalone renderer to the store/renderer runtime owner, using the configuration prepared in commit 6.

### Handling shared files and tests

The most shared files are `app/dto/payment_dto.go`, both payment handlers, `business_flow/payment_flow.go`, `business_flow/payment_admin_flow.go`, `repository/transaction_repository.go`, `repository/interfaces.go`, `app/router/routes.go`, `main.go`, the migration manifests, and generated Swagger outputs. Divide their changes by feature rather than assigning each whole file to one commit. Regenerate Swagger for the API actually available in each commit.

Some current tests also span several features. For example, `transaction_invoice_exclusivity_integration_test.go` includes customer ownership/history assertions, and `transaction_invoice_swagger_test.go` checks both admin invoice schemas and customer PDF responses. Introduce the relevant assertions with their feature; do not add tests that require a later commit. Add the PDF retirement calls and template digest dependency in `transaction_invoice_flow.go` with commit 10, after their repository implementation exists.

Each commit includes its matching note, numbered 02–12 after the pre-existing payment-limit note 01, together with relevant tests and API documentation. The review branch now implements the 11 boundaries above; this overview indexes the sequence and preserves the original file inventory.

### Migration and deployment order

Preserve the existing migration filenames and SQL. The production initializer uses a last-applied filename tracker, so introducing an earlier migration after deploying a commit with a later one can skip the earlier migration. Commit 1 introduces 0177; commit 2 introduces 0178–0180 together in order; commit 9 introduces 0181. Keeping the schema migrations together also avoids separate commits with schema shapes already superseded by the final calculation design.

The 0179 down migration intentionally leaves its enum value in place; rolling back 0181 removes metadata but leaves PDF files on disk. Beginning with commit 8, API startup requires working Chromium. Commit 10 additionally requires writable private PDF storage. The current `--no-sandbox` setting and the separate frontend/deployment coordination recorded in note 07 belong with the PDF download feature's deployment documentation.

### Constructed review branch

`review/dev-feature-commits` starts at `b19986cb`, the reviewed local `dev` tip, and contains the 11 commits above. The original `dev` and `arshiaDev` references are preserved. Preparation used a temporary worktree so the original working copy and consolidated notes remained available until the sequence was complete. This branch is for review; it has not been merged into `dev` or pushed.

Each step passed its build and relevant checks. Foundations were introduced before callers; API routes and their constructor/runtime wiring were activated together. The proforma helper layout stays within the proforma commit, avoiding unrelated movement in the customer PDF commit. Schema files retain their original contents and numbers, and API artifacts accompany the available endpoints.

The complete production/configuration/schema/assets/generated API tree matches the original `arshiaDev` tip byte for byte. The only non-note difference is a nine-line correction to `business_flow/transaction_invoice_flow_test.go` in commit 10: its repository-backed fixture now applies the actual PDF metadata migration into a connection-local temporary table before exercising admin updates/deletion. A full isolated database run exposed the missing fixture; no production behavior was changed.

To inspect the sequence, run:

```sh
git log --reverse --oneline dev..review/dev-feature-commits
git diff --stat dev..review/dev-feature-commits
git show review/dev-feature-commits~10
```

## Review validation

The review used Git ancestry, commit history, final name/status/line diffs, the existing local Graphify graph for navigation, and direct inspection of the relevant source, migrations, tests, and notes. The inventory was checked programmatically to include every one of the 104 final changed paths exactly once and to match the 73 added / 31 modified count.

Fresh checks on the regrouped branch passed:

- Build and focused checks for each commit's subject.
- Independent builds of all 11 committed revisions in a separate disposable worktree; that worktree was removed after verification.
- Isolated PostgreSQL 18 lifecycle/exclusivity, customer snapshot/history/locking, PDF metadata migration up/down/uniqueness, invalidation, and cleanup checks.
- Host real Chromium rendering and a newly compiled renderer test in the existing production Chromium image with network disabled, a read-only root, no-new-privileges, writable temporary mounts, and no added capability. Persian embedded resources and valid PDF output were verified; pdftotext was unavailable.
- Pinned swag v1.16.6 generation; the final three API artifacts match the original branch.
- The maintained `make ci-test-unit` race suite, final `go build ./...`, and the complete focused invoice/receipt/payment/schema/template checks.
- Documentation numbering, one note per commit, original 104-file inventory, local links, whitespace, and final production-file equality.
- `make graphify-update` refreshed the code graph, report, and offline HTML viewer after the final working-copy checkout.

Production-image restart latency figures in note 11 are retained historical observations; that full isolated API benchmark was not repeated for this history regrouping. The renderer container reused an existing image rather than rebuilding the production image. No deployment, merge into dev, or push was performed.
