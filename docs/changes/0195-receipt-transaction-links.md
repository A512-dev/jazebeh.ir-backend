# 0195 Receipt transaction links

Customer and admin transaction lists now always return `receipt_method`, `note`, and `receipt_uuid`. The flag identifies the depositor's manual receipt credit, even when the note is empty. The original note is preserved, and absent notes return an empty string. The receipt UUID is null if there is no unique active receipt link.

Customer and admin deposit receipt lists now return `transaction_uuid`, `transaction_invoice_id`, and `customer_invoice_uuid`. Pending, rejected, and unresolved receipts have null links. An approved receipt can have a transaction UUID before an invoice is assigned.

Use the existing transaction invoice endpoints with the returned transaction UUID (customer PDF, admin JSON), or existing media download endpoints with the uploaded invoice UUID. Existing authorization and invoice exclusivity continue to apply. The existing deposit method classification is preserved.

The repositories resolve each page in a single additional query using the existing payment request metadata and transaction correlation ID, validating customer and wallet ownership. Receipt and invoice file contents are excluded from the link query. Migration 0192 adds a partial index for reverse receipt lookups. Apply it outside a transaction before rollout for efficient queries. Rollback drops only the index. No financial records are backfilled.

## Verification

The application builds, the focused receipt/transaction flow, DTO, and router tests pass, and the isolated PostgreSQL test passes. The reverse lookup used the new index with 20,001 synthetic unrelated receipt payments. PostgreSQL reported 0.066 ms execution with the index versus 6.567 ms without it for one receipt, excluding HTTP and full-list processing. Production latency has not been measured.

The broader invoice-handler suite has an existing failure for an invoice number of zero (HTTP 200 instead of 400). The same failure was reproduced on the original commit.
