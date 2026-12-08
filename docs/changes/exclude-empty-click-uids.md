# Exclude empty UIDs from campaign click totals

## Change

Historical backfill and live click materialization now both require a non-NULL,
non-empty short-link UID, matching campaign click exports. Whitespace-only UIDs
retain existing behavior; this change does not trim or normalize identifiers.

Migration `0176_exclude_empty_click_recipients.sql` deletes previously
materialized empty-UID pairs and subtracts one from each affected campaign's
click count, floored at zero. Generated click rates update automatically. The
repair is atomic and idempotent, serializes with click writers using their
existing advisory lock, and preserves raw click history and scheduler state.
It does not scan raw click history to rebuild otherwise valid counts.

Deploy the migration with the new application filters through the normal
pending-migration workflow. There is no down migration because restoring the
incorrect pairs and counts would reintroduce the bug.

## Validation

- `go test -race ./repository` passed (database integration tests skip without a DSN).
- The three targeted click-rate/repair integration tests passed with race
  detection against the disposable PostgreSQL cluster.
- `go vet ./repository`, `git diff --check`, and migration-manifest checks passed.
  All 178 up migrations and 174 down migrations are listed exactly once.

Regression fixtures cover empty and NULL UIDs in backfill and live paths,
repeated materialization, valid recipients, and equality with campaign export
counts. A separate PostgreSQL test checks historical repair, generated rates,
unaffected campaigns, zero-count protection, atomic rollback after an injected
failure, rerun safety, and preservation of raw events and the backfill cursor.

The integration tests require `YAMATA_CLICK_RATE_TEST_POSTGRES_DSN` pointing at
an isolated database. Local validation uses the disposable cluster under `/tmp`.

Graphify refresh remains unavailable because the local CLI could not be installed
through the sandbox's network proxy. No application deployment or commit is part
of this change.
