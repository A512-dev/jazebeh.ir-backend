# Database investigation bundle-ID parameters

## Change

Updated every query under `database-investigations/` to use the documented
psql variable, `:'bundle_id'::integer`, instead of silently filtering bundle
`347`. The sent-phone root-cause guide now documents the same invocation.

## Impact

Operators can run an investigation for the intended bundle with
`\set bundle_id <id>` without editing the SQL files or accidentally querying
bundle 347.

## Validation

- Reviewed all 18 PostgreSQL investigation queries and their four README files.
- Confirmed no executable bundle filter retains a hard-coded bundle ID.
- Ran `git diff --check` for the investigation and change-note edits.
