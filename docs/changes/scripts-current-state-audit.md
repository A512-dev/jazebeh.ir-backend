# Scripts current-state audit

The production scheduler deployment and topology check now explicitly enforce
ownership of Smart Targeting execution-calculation jobs: the API must own them,
and the isolated campaign scheduler must not. The restore/repair helper
documentation now matches its `0152` migration endpoint.

Audience-report exports are now also explicitly disabled in the isolated
campaign worker and checked as API-owned, matching their persistent export
volume. Development and staging templates explicitly enable the API-owned
report, action-file, and refund schedulers. Production templates and Compose
now use the 96-hour refund eligibility delay required to outlast the latest
non-Candoo status poll.

Validation: Bash syntax checks across `scripts/`, Python compilation, focused
script tests, and `go test ./config`.
