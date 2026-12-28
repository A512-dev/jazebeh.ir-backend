# Campaign review resolution and preview configuration

Invalid preview timeouts now produce `PREVIEW_TIMEOUT_INVALID`. A new preview or a previously approved preview awaiting submission returns unavailable. A retry of a completed attempt can still retrieve its stored outcome. Regular AI review continues with its configured transport.

Customer and administrator cancellations close open reviews inside the campaign transaction. Manual resolution clears an active automatic approval claim and preserves completed approval history. Creating a review locks the campaign and checks its persisted status, including when a caller supplies a stale campaign snapshot.

Apply migration `0194_reconcile_resolved_campaign_reviews.sql` with this release. It closes historical open reviews for resolved campaigns, clears obsolete approval claims, and enforces the superseded-state constraint. Rolling it back removes the constraint and retains the data corrections.
