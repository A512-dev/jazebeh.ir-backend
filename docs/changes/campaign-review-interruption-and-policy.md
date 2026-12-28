# Campaign review recovery and policy checks

Enabled finalization creates the frozen review in the budget reservation transaction. Evaluation starts after commit. A restart or stage timeout leaves a durable row for recovery. A startup and minute-by-minute sweep routes stale regular reviews to manual review and closes any active automatic approval claim. Existing campaigns without a historical review row retain their prior state because their original review setting is unknown.

Stale preview preparations and reviews fail. A stale delivery claim becomes uncertain because the provider may already have accepted the message. Recovery leaves completed approvals with unclaimed delivery available to the original key. A failed claim write permits a single state reload per request. A later request can retry a still-unclaimed delivery.

R06 accepts a literal tracking placeholder only in a component allowed by the manifest. For S04, the review freezes the normalized brands mapped to the exact destination hostname. Clearing S04 requires a mentioned brand with both a reported destination relationship and a matching policy entry. An empty map or an unverified relationship contributes two points when a destination exists.
