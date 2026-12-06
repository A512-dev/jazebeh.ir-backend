# 04 — Transaction invoice part 4: exclusivity

## Step 1: Existing, non-deleted transactions

Goal: allow invoice creation for an existing non-deleted transaction, regardless of its type or status.

- Reviewed creation: it resolves the UUID through the transaction repository, locks the transaction row, and reads the transaction again before creating the invoice. There is no type or status filter.
- The repository's normal GORM reads apply the `Transaction.DeletedAt` soft-delete scope. A missing or deleted transaction is not returned by those reads.
- Added a focused test verifying that creation returns `ErrTransactionNotFound` without creating an invoice when the transaction lookup returns no record.
- Database-backed checks of soft-deleted records and type/status combinations remain outstanding; no isolated PostgreSQL database was used in this step.

## Step 2: Creation conflicts

Goal: reject invoice creation when the transaction already has an active invoice or an external customer invoice UUID.

- Added conflict checks after the transaction row is locked and re-read, before the invoice is created. Active invoice lookup uses the invoice repository; external UUID lookup reads transaction metadata using the existing payment-flow convention.
- Added distinct business errors for active-invoice and external-invoice conflicts. Invalid metadata returns an error rather than bypassing the check.
- Added focused tests for both conflicts, no conflict, a soft-deleted invoice, and invalid metadata.
- The reverse external-link path is not yet protected; step 3 will address existing writers, and concurrency verification remains outstanding.

## Step 3: External invoice writes

Goal: reject external invoice linking when an active editable invoice exists.

- The admin attachment flow now locks and re-reads the transaction, then checks the invoice repository before writing metadata. Its handler returns HTTP 409 for an active-invoice conflict.
- The transaction invoice repository is initialized alongside the other repositories and injected into the admin payment flow constructor.
- The payment callback propagates an external UUID as part of inserting a new transaction, so there is no pre-existing transaction invoice to conflict with at that point. Deposit-receipt approval's UUID-writing code is currently disabled and remains unchanged.
- Added focused checks for active, missing, and soft-deleted invoices. Database-backed end-to-end and concurrency tests remain outstanding.

Steps 4–5 and the concurrency checks remain for later confirmation.
