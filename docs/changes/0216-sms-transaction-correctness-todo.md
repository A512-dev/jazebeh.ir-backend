# 0216 SMS acknowledgement transaction follow-up

The high-priority TODO records the existing standalone SMS update transaction
issue. The deferred handler checks the transaction-opening error and can
attempt commit after the method returns a separate update error. It also
discards commit errors. The fix is deferred at the user's request.

Before the future fix, verify client-side errors, PostgreSQL statement errors,
rollback of preceding updates, commit errors and caller-owned transactions.
The batching change has its own note and keeps the existing transaction
ownership and completion behavior.
