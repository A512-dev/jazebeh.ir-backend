# 0217 Batch SMS provider acknowledgements

The SMS scheduler calls UpdateProviderFieldsByTrackingIDs after sending
messages. Previously each item issued a separate UPDATE inside one transaction.

```sql
UPDATE sent_sms SET server_id=$1,error_code=$2,description=$3,updated_at=$4
WHERE tracking_id=$5 AND processed_campaign_id=$6;
```

For distinct tracking IDs, the repository now binds up to 1,000 records in
one JSON input and updates their matching rows with UPDATE FROM.

```sql
UPDATE sent_sms AS s
SET server_id=v."ServerID", error_code=v."ErrorCode",
    description=v."Description", updated_at=$1
FROM jsonb_to_recordset($2::jsonb) AS v(
    "TrackingID" text, "ProcessedCampaignID" bigint,
    "ServerID" text, "ErrorCode" text, "Description" text)
WHERE s.tracking_id=v."TrackingID"
  AND (v."ProcessedCampaignID" IS NULL OR s.processed_campaign_id=v."ProcessedCampaignID");
```

This excerpt omits the optional provider, provider customer ID, status and
parts-delivered assignments. A nil response field clears its column; a nil
optional field preserves its previous value. Zero and empty non-nil values
are still written. A nil campaign ID matches all rows for that tracking ID.
Repeated tracking IDs use the original sequential path so overlapping scopes
and partial updates retain input order. Each batch shares one update timestamp.

A 100,000-recipient campaign with distinct tracking IDs now needs 100 update
statements instead of 100,000. The earlier array prototype measured 5.47 s
versus 1.63 s. The shipped SQL uses JSON records to handle the full field set. A paired
retest of the actual implementation measured 5,431.671 ms for the old loop
and 1,790.787 ms for the shipped batch, a reduction of 67%. The smaller
1,000-row trial measured 61.101 ms versus 22.336 ms. Reproduce with
`go run docs/query-audit/sms.go --production` on a disposable migrated
database using AUDIT_TEST_POSTGRES_DSN.
The PostgreSQL regression checks all 100,000 rows, optional values and scope
isolation, plus repeated tracking IDs. The existing standalone commit-error
issue remains on the high-priority TODO list.

There is no migration or API change. Reverting the commit restores the
per-row update implementation.

## Projected serial workload

At 100,000 distinct recipients per campaign, the measured 3.641-second saving per send gives the following linear estimates. These assume equal per-campaign execution cost and exclude provider/network delivery time.

| Campaigns | Recipients | Before | After | Saved |
|---:|---:|---:|---:|---:|
| 1 | 100,000 | 5.432 s | 1.791 s | 3.641 s |
| 10 | 1,000,000 | 54.317 s | 17.908 s | 36.409 s |
| 100 | 10,000,000 | 543.167 s | 179.079 s | 364.088 s |
| 1,000 | 100,000,000 | 5,431.671 s | 1,790.787 s | 3,640.884 s |
