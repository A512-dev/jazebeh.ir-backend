# Campaign approval debits and review settings

Customer and administrator cancellations and undelivered-message refund reconciliation look up completed approval fees from either manual or automatic review. Both sources are searched together so duplicate debits still trigger the existing safeguards. This applies to existing ledger rows without a migration. Previously failed cancellations can be retried. Refunds already flagged for manual review retain that status.

Finalized review and automatic approval require CAMPAIGN_REVIEW_ENABLED. CAMPAIGN_REVIEW_TEST_ENABLED independently controls preview review. With regular review disabled, newly finalized campaigns wait for manual approval. Existing campaign and review records retain their state.

Explicit mock AI transport selects the campaign review mock client even when other providers use live transport. The mock requires no provider credential.
