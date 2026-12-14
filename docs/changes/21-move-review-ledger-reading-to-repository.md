# Move campaign review ledger reads into the repository

Moved selection and decoding of billed price factors from the campaign business flow into the transaction repository. Review approval and reconciliation now request their row lock through `CampaignReviewRepository`, keeping the SQL out of the business flow. Added an `AGENTS.md` layer-boundary rule requiring persistence access and persistence-specific decoding to stay in `repository/`.
