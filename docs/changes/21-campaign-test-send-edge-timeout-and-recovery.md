# 21. Campaign test-send preview edge timeout and recovery

## Summary

Close the two Milestone 8 operational gaps: the route-specific proxy budget for
the reviewed `/test-send` endpoint and a safe operator path for preview
attempts left `claimed`, `uncertain` or stalled before provider contact.

## Edge timeout

- Added a route-specific `location ~
  ^/api/v1/campaigns/[^/]+/test-send$` block to both
  `docker/nginx/sites-available/yamata-beta.conf` and
  `docker/nginx/sites-available/staging.conf.template`.
- The route uses a 300-second connect/send/read budget with the existing API
  rate limit, and is ordered before the shorter general campaign route.
- `CAMPAIGN_REVIEW_TEST_TIMEOUT` must stay below this budget and below the
  server write timeout; operators raising it must raise the Nginx route too.
- Extended `scripts/test_staging_edge_config.py` to assert the directive on both
  templates and verify the specific route is evaluated before the general
  `campaigns/[^/]+$` route.

## Recovery runbook

- Added `docs/CAMPAIGN_TEST_PREVIEW_RUNBOOK.md`.
- It documents the authoritative preview-attempt row, read-only diagnosis by
  attempt or customer/key, and a 15-minute stale threshold.
- It maps every stored preparation/review/delivery state to a safe action.
- Claimed deliveries can be resolved to `accepted`, `failed` or `uncertain` only
  after provider evidence, using a guarded SQL transaction.
- Stalled pre-provider attempts can be abandoned by marking the pending stages
  failed. `delivery_state` is never reset to `not_started`, because that could
  send a second message.
- A retry after recovery must return the terminal stored outcome; a new send
  requires a new idempotency key after the customer-wide cooldown.

## Documentation updates

- Linked the runbook from the documentation index, production deployment guide,
  production configuration guide and campaign-review bundle README.
- Updated the Milestone 8 ledger and the Milestone 8 change notes to record the
  timeout, runbook, validation and remaining manual-only recovery limitation.
- Corrected the configuration guides to say review and preview are implemented
  but remain disabled pending deployment verification.

## Validation

- `python3 -m unittest scripts/test_staging_edge_config.py -v`: pass (5 tests).
- `git diff --check`: pass.
- `gofmt` and Go tests are unchanged because this batch does not modify Go code.
- `nginx -t` could not run in this environment because neither `nginx` nor
  `openresty` is installed; the repository's edge-config test verifies the
  directive and ordering instead.
- The runbook SQL was reviewed against migration
  `0183_extend_campaign_review_audit.sql` and the model state constraints. It
  was not executed against production data.

## Remaining limitations

- Recovery is manual and ticket-driven; no audited admin recovery API exists.
- There is still no automatic lease recovery for a process crash after a claim.
- A terminal attempt always requires a new idempotency key; the existing row is
  retained for audit.
