# Unique campaign titles per Bundle

- Added `migrations/0174_make_bundle_campaign_titles_unique.sql`, which renames
  duplicate `spec.title` values inside one Bundle by appending a per-Bundle
  sequence suffix (`Title (1)`, `Title (2)`, ...) and then creates the partial
  unique index `uk_campaigns_bundle_title` on `(bundle_id, (spec->>'title'))`.
- Campaigns without a Bundle and campaigns with a blank title are excluded from
  both the rename and the index, so unrelated campaign names stay untouched.
- The suffix search reuses the first unused sequence per Bundle, including names
  assigned earlier in the same run, and truncates the original title so the
  final value stays within the 255-character API limit.
- Registered the migration in `migrations/run_all_up.sql` and documented the
  data transformation, the missing down migration, and the application-side
  obligation in `migrations/README.md`.
- Added `migrations/bundle_campaign_titles_integration_test.go`, which applies
  the real migration file to a temporary `campaigns` table and asserts both the
  de-duplicated titles and the rejection of a later duplicate insert.

The migration is data-transforming and irreversible: original titles are not
retained, so the `campaigns` table must be backed up and application writers
stopped before it is applied.

Validation: `go test ./migrations/...` passes; the integration test skips unless
`YAMATA_MIGRATION_TEST_POSTGRES_DSN` is set.
