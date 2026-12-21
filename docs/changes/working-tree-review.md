# Working-tree review — 2026-12-07

Reviewed all staged, unstaged, and untracked changes present at the start of the
review, including campaign display query optimization, bundle reporting, click
recipient filtering, migrations, tests, and accompanying notes.

## Findings

1. **P1: Refund pricing now uses only the platform base price.**
   `resolveCampaignCostPerMessageFromMetadata` in
   `business_flow/campaign_flow.go` returns `base_price` instead of delegating to
   `resolveCampaignCostPerMessage`. Reservation metadata stores the base price
   separately from page price, number of pages, line factor, and segment factor.
   For base price 100, page price 200, two SMS pages, line factor 1.5, and segment
   factor 1, the refund reader returns 100 instead of 500 per missing delivery.
   Reconciliation then marks the partial refund complete, preventing automatic
   recovery of the missing credit. Restore the complete frozen-price calculation
   and cover the repository-backed metadata reader, rather than only its helper.

2. **P2: Missing optional display prices now fail campaign reads.**
   `resolvePlatformBasePrice` in `business_flow/campaign_flow.go` previously
   returned a nil display value when no frozen or current base price existed.
   It now returns an error. A draft or legacy campaign without either price can
   therefore fail the entire list page, as well as Get/last-initiated reads that
   share enrichment. Preserve the nullable display fallback; charging paths
   already validate required prices independently.

## Validation

- Uncached `make ci-test-unit` passed with race detection and local socket access.
- Uncached `go test -race ./repository` passed; DSN-dependent tests skip in that run.
- Four targeted integration tests passed with race detection against a newly
  initialized, disposable PostgreSQL cluster under `/tmp`: listing metadata and
  indexes, distinct recipients, buffered/external materialization, and empty
  recipient repair. The cluster was stopped afterward.
- `go build ./...`, `go vet ./business_flow ./repository`, and
  `git diff --check` passed.
- Migration manifests match all 178 up files and 174 down files exactly once.
- Temporary Go overlay tests reproduced both findings. Both checks passed when
  an additional overlay restored only the two previous behaviors. Overlay files
  are under `/tmp`; application source and committed tests were not modified.

Graphify was unavailable. The required `make graphify-setup` attempt failed
because its dependency download could not connect through the sandbox network
proxy. Navigation therefore used direct source and test inspection. This review
note is outside the indexed code corpus and requires no graph refresh.

No application fixes or commits were made during this review.
