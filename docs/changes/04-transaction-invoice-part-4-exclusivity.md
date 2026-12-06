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
- Step 3 protects the reverse external-link path; concurrency verification remains outstanding.

## Step 3: External invoice writes

Goal: reject external invoice linking when an active editable invoice exists.

- The admin attachment flow now locks and re-reads the transaction, then checks the invoice repository before writing metadata. Its handler returns HTTP 409 for an active-invoice conflict.
- The transaction invoice repository is initialized alongside the other repositories and injected into the admin payment flow constructor.
- The payment callback propagates an external UUID as part of inserting a new transaction, so there is no pre-existing transaction invoice to conflict with at that point. Deposit-receipt approval's UUID-writing code is currently disabled and remains unchanged.
- Added focused checks for active, missing, and soft-deleted invoices. Database-backed end-to-end and concurrency tests remain outstanding.

## Step 4: Shared transaction lock

Goal: perform competing exclusivity checks and writes under the same database transaction and transaction-row lock.

- Reviewed both existing-transaction paths: invoice creation and admin external linking call `LockTransactionForUpdate`, re-read the transaction, check for conflicts, and write using the transaction context. Repository calls select the transaction from that context.
- Added a test confirming that the row-lock helper refuses to run without a transaction context.
- The PostgreSQL concurrency check is still outstanding: no isolated test database was configured for this step. The unit test does not establish concurrent behavior.

## Step 5: Soft deletion

Goal: allow a replacement invoice or external link after an invoice is soft-deleted.

- Reviewed the soft-delete flow, repository's active-only read, and partial unique index. Deletion takes the same transaction-row lock; active lookups and uniqueness exclude deleted invoices.
- Added a lifecycle test using the repository test double: both choices are blocked before deletion and allowed by the conflict checks after deletion.
- The lifecycle test does not exercise PostgreSQL or perform actual concurrent writes. Database-backed conflict, deletion, and concurrency checks remain outstanding.

## PostgreSQL verification

- Started an isolated local PostgreSQL instance with a temporary data directory and no network listener. The integration test creates its own temporary schema, applies migration 0176, and removes the schema afterward.
- Tested ten concurrent invoice-creation and external-link attempts using the real transaction and invoice repositories and both business flows. Exactly one operation succeeded per attempt; the other returned an exclusivity conflict.
- Verified duplicate invoice rejection, replacement after soft deletion with an increasing invoice number, external linking after deletion, and rejection of a new invoice after external linking.
- Fixed the flow test double to return the generated invoice ID and number to the caller, then passed the PostgreSQL-backed flow test.
- Customer and audit/media dependencies in these tests are test doubles. Deposit-receipt UUID writing remains disabled, so there is no active approval link to exercise.
