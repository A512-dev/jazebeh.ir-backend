# 0199 Persist receipt transaction links

Receipt approval now saves the receipt ID and receipt payment flag on the depositor's wallet credit transaction inside the existing database transaction. A unique foreign key prevents a receipt from being linked to two credit entries. Receipt review and file updates use the existing transaction context and lock the receipt before changes.

Migration 0193 backfills unambiguous historical links once using the existing payment request provenance and preserves receipt flags even when a receipt is missing or ambiguous. Stop application writers, apply the migration, then restart the updated application. Rollback removes the stored link and flag. The old metadata is preserved.

Both receipt and transaction lists now select the linked IDs in the existing page query through indexed foreign keys. The structured invoice already stores its transaction ID and the uploaded invoice UUID already resides in transaction metadata. Those authoritative values are still used, so invoice creation, detachment, and deletion are immediately reflected without duplicating invoice references or synchronizing copies. The API response shape is unchanged.

The payment request discovery query and additional per-page enrichment query are removed. The TODO retains the broader transaction/invoice coupling review and records the completed persistence step.

## Verification

The build and focused receipt, transaction, invoice DTO and route tests passed. Isolated PostgreSQL tests passed for migration/backfill, new stored links, duplicate prevention, historical ambiguity, ownership, invoice deletion and detachment, and existing invoice lifecycle and history pagination. The broader receipt handler suite has a pre-existing default page size assertion that expects 50 while the handler uses 20. That handler was not changed by this work.
