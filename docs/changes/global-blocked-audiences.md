# Globally blocked campaign audiences

## Change

Adds the `BlockedAudience` model and `blocked_audiences` table. Each row references one audience profile, and the `audience_id` primary key prevents duplicates while providing the B-tree index used by eligibility anti-joins and cascading profile deletion.

Standard tag-based campaigns, Excel/UID campaigns, and Smart Targeting capacity, execution selection, score-bound, and per-tag selection now exclude blocked profiles in PostgreSQL before applying selection limits. Smart Targeting Test and Execution finalization re-check the denylist before reserving a previously selected profile. These predicates use indexed `NOT EXISTS` lookups and add no bind parameters or application-side blocklist loading.

Migration `0182_create_blocked_audiences.sql` does not modify campaigns, allocations, reservations, or delivery history. Persisted audience IDs remain readable for campaigns that already have allocations. The down migration drops only the denylist table.

## Validation

- `go test -race ./repository` passed.
- `make ci-test-unit` passed.
- `go build ./...` and `go vet ./...` passed.
- `TestBlockedAudienceExclusionIntegration` passed with race detection against local PostgreSQL using an isolated temporary schema. It verified migration up/down, primary-key index creation, Standard/Excel/Smart Targeting exclusions, unchanged persisted-allocation lookups, and Execution reservation rejection of a blocked profile.
- Migration manifest completeness, uniqueness, and `0182` head placement checks passed for all 184 up and 180 down migrations. `git diff --check` passed.
- The integration test is opt-in through `YAMATA_BLOCKED_AUDIENCE_TEST_POSTGRES_DSN`; use only a disposable database or schema.
