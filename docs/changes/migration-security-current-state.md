# Migration and security current-state update

- Replaced the retired manual server-migration procedure with a checklist aligned
  to the canonical backup/restore scripts, four-network production topology,
  isolated campaign scheduler, separate external short-link service, and current
  migration tracking.
- Corrected the production runbook's scheduler invocation and selective table
  inventory, added `payam_sms_send_responses`, and required the production
  wrapper after imports so API-owned workers receive their steady-state
  configuration before validation and cutover.
- Updated schema documentation to head
  `0174_make_bundle_campaign_titles_unique.sql` and removed obsolete
  `golang-migrate`/`schema_migrations` instructions.
- Made the shared migration-manifest loader reject any numbered up file omitted
  from `run_all_up.sql`, while preserving the checked-in order and duplicate
  ordinal support.
- Reworked the security assessment request around the current Go/Rust/Python,
  container, financial, scheduler, external short-link, backup, and supply-chain
  boundaries. Source observations are labeled as review targets, not confirmed
  vulnerabilities.

Validation: Bash syntax and command-help checks, real and failure-path manifest
fixtures, exact 17-table backup/restore/runbook comparison, Markdown link/fence
checks, `git diff --check`, and `make graphify-update`. No live production restore
was run. ShellCheck was unavailable.
