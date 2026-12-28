# Duplicate campaign budget freezes

Campaign updates recheck editability after acquiring the campaign row lock. An overlapping draft save or finalization now fails if another request has already submitted the campaign. Migration 0195 enforces one completed, undeleted campaign budget freeze per campaign. An insert that violates the constraint rolls back its enclosing finalization, including the wallet snapshot.

## Deployment and reconciliation

Check for historical duplicates before migration 0195. The index build blocks writes to the transactions table while it runs, so schedule it accordingly.

```sql
SELECT (metadata->>'campaign_id')::bigint AS campaign_id, array_agg(id ORDER BY id) AS freezes
FROM transactions
WHERE type = 'freeze' AND status = 'completed' AND deleted_at IS NULL
  AND metadata->>'source' = 'campaign_update' AND metadata->>'operation' = 'reserve_budget'
  AND metadata->>'campaign_id' IS NOT NULL
GROUP BY 1 HAVING count(*) > 1;
```

For a waiting campaign with exactly two consecutive, equal freezes funded from free balance, credit, or both, verify both transactions and their snapshots, and review subsequent wallet adjustments for any prior compensation. Run the following command against the intended database with the confirmed identifiers. Use the earlier freeze as the retained one.

```sh
psql -X -v campaign_uuid="$campaign_uuid" -v keep_id="$keep_id" \
  -v reverse_id="$reverse_id" -v reverse_correlation="$reverse_correlation" \
  -f scripts/reconcile-duplicate-campaign-freeze.sql
```

The script locks the campaign and wallet, verifies the pair, appends an unfreeze and a wallet snapshot based on the latest balance, and marks the duplicate reversed in one transaction. The unfreeze restores the exact amounts deducted from free balance and credit by the duplicate transaction. Missing or inconsistent funding data aborts the repair. Repeating the command after success fails its preconditions before changing funds. Other ledger patterns require individual reconciliation.

After repair, verify one completed freeze, one reversed freeze, and one matching completed unfreeze. Apply migration 0195 and retry the normal approval action. Rolling back the index leaves financial history intact.
