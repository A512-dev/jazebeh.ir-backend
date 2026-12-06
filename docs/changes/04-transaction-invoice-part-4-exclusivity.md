# 04 — Transaction invoice part 4: exclusivity

## Step 1: Existing, non-deleted transactions

Goal: allow invoice creation for an existing non-deleted transaction, regardless of its type or status.

- Reviewed creation: it resolves the UUID through the transaction repository, locks the transaction row, and reads the transaction again before creating the invoice. There is no type or status filter.
- The repository's normal GORM reads apply the `Transaction.DeletedAt` soft-delete scope. A missing or deleted transaction is not returned by those reads.
- Added a focused test verifying that creation returns `ErrTransactionNotFound` without creating an invoice when the transaction lookup returns no record.
- Database-backed checks of soft-deleted records and type/status combinations remain outstanding; no isolated PostgreSQL database was used in this step.

Steps 2–5 and the concurrency checks remain for later confirmation.
