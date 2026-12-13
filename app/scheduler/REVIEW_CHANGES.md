# Scheduler change review

Reviewed the complete staged scheduler change set across SMS, Bale, Rubika, and Splus, including ordered sends, status checkpoints, immediate outcomes, statistics publication, response matching, and proxy configuration.

Resolved during review:

- Prevented a Bale nil-response panic when classifying delivery-status polling outcomes.
- Preserved valid per-recipient Bale, Rubika, and Splus responses when the broader batch also returns an error.
- Kept missing or transport-failed Bale and Rubika outcomes pending instead of recording them as undelivered, matching SMS and Splus behavior.
- Preserved both provider and persistence errors when status retry-state updates fail.
- Added regressions for admission stopping after persistence errors, non-mutating failed retry updates, empty-cursor publication retries, response matching, proxy-update atomicity, pending outcomes, and final-zero statistics.

The race-enabled scheduler suite passes with the review fixes. Batch admission stops after a processing failure while already admitted provider calls drain in order. Immediate outcome jobs and result rows share the surrounding batch transaction. Empty status cursors remain retryable until statistics publication completes.

Persisted send intent is deliberately never replayed automatically after a crash. An ambiguous provider request or lost response can therefore require operational reconciliation, but stale recovery interrupts rather than risking duplicate recipients. This is a duplicate-prevention boundary, not an exactly-once delivery guarantee.

Live provider APIs and PostgreSQL transaction recovery were not exercised; those paths are covered by unit tests, transactional helper review, and the maintained database-independent suite.
