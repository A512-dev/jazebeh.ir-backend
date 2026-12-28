# Preview receipts and administrator notifications

A customer can replay an accepted test-send receipt after finalization using the same campaign, recipient and idempotency key. A Smart Targeting Test budget calculated at finalization is reconciled against the original snapshot. Finalized campaigns cannot claim a new preview or send an unclaimed delivery. Allowed browser origins can use the documented `Idempotency-Key` header.

Finalized review completes before the application decides whether to notify administrators of pending work. A manual handoff or review failure triggers the pending alert if the campaign still awaits approval. Automatic approval uses its existing approval notification.

The deposit receipt validation message now includes the maximum of 8,800,000,000 tomans.
