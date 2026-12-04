# Campaign clone title collision retry

- `CloneCampaign` now gives every copied title a random five-character suffix so
  cloning into the same Bundle no longer violates the new
  `uk_campaigns_bundle_title` unique index.
- The save runs inside a savepoint: a duplicate-title violation rolls back just
  that attempt, regenerates the suffix, and retries up to ten times. Any other
  error, or a source campaign without a title, fails immediately.
- `cloneCampaignTitle` trims long titles so the suffixed result stays within the
  255-character limit, and `isCloneTitleConflict` recognizes the constraint
  through both the `pgx` and `lib/pq` error types.
- Documented the behavior in
  `business_flow/CUSTOMER_CAMPAIGN_LIFECYCLE_README.md` and added unit tests for
  the length limit (including multi-byte titles) and for the narrow constraint
  match.

Validation: `go build ./...` and `go test ./business_flow/...` pass. The retry
path itself is only exercised against PostgreSQL, where the unique index exists.
