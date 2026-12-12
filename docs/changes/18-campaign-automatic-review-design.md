# 18. Campaign automatic review — implementation ledger

This note tracks the implementation of the fixed campaign review contract on top
of the skeleton recorded in
[17-campaign-review-scoring-skeleton.md](17-campaign-review-scoring-skeleton.md).
The skeleton (milestones 1–5 there) already ships: typed review decisions and the
frozen `CampaignReviewInput`, one persisted `campaign_reviews` row per campaign,
a configured-but-disabled AI policy, the two-stage orchestrator, and the
post-finalization dispatch goroutine. Everything below extends that base; the
skeleton's public behavior stays intact until a milestone explicitly changes it.

Working branch: `feat/campaign-automatic-review`, created from `arshiaDev`
because `dev` does not contain the skeleton commits (`1abef06b` … `683ab2bb`).
`dev` and `arshiaDev` are untouched.

Every enforcement flag stays disabled while implementation milestones land.

## Milestone 0 — Baseline

Milestone:
Baseline inventory and failure list; no functional changes.

Completed changes:
- Located the existing skeleton and every component the contract touches.
- Ran the focused review tests and recorded the current results.
- Started this numbered change note.

Located components (baseline, before any functional change):

| Area | Location |
|---|---|
| Review value objects, decisions, input hash, lifecycle | `models/campaign_review.go` |
| Persisted review entity and admin summary projection | `models/campaign_review.go` (`CampaignReview`, `CampaignReviewSummary`) |
| Rating interface + unconfigured placeholder | `app/services/campaign_rating_engine.go` |
| AI reviewer interface, policy adapter seam, unconfigured adapter, single-call reviewer | `app/services/campaign_review_openai.go` |
| Configured AI policy (Responses API payload, strict parse) | `app/services/campaign_review_policy.go` |
| Review repository (create/update/by-campaign/summaries) | `repository/campaign_review_repository.go` |
| Review table + constraints + indexes | `migrations/0182_create_campaign_reviews.sql`, `_down.sql` |
| Two-stage orchestrator and approval seam | `business_flow/campaign_review_flow.go` |
| Finalization dispatcher goroutine (2 min bound, error swallowed) | `business_flow/campaign_flow_review.go`, called from `business_flow/campaign_flow.go` `UpdateCampaign` |
| Runtime wiring | `main.go` (`NewCampaignReviewRepository`, `NewCampaignReviewAIReviewerFromConfig`, `NewCampaignReviewFlow`, `SetCampaignReviewFlow`) |
| AI config (disabled by default) | `config/production.go` `CampaignReviewConfig` / `CampaignReviewAIConfig` |
| Env/Compose forwarding | `env.template`, `docker-compose.beta.yml`, `config/*.env.example`, `docs/PRODUCTION_CONFIGURATION.md` |

Rendering, pricing and delivery surfaces the contract must reuse:

| Concern | Baseline location/behavior |
|---|---|
| SMS part count | `CampaignFlowImpl.messageParts` / `countCharacters` in `business_flow/campaign_flow.go`: 70 chars for one part, `(chars+65)/66` after; non-SMS is always 1 part; 6-char opt-out suffix is added to SMS. `{YOUR_LINK}` is replaced by `domain/123456` (or the ad link with `{uid}`→`123456`) for counting. |
| Price/segment/line factors | `computePricePerMessage` (`fetchLineNumberPriceFactor`, `fetchSegmentPriceFactor`) in `business_flow/campaign_flow.go`; `models/segment_price_factor.go`, `models/line_number.go`. |
| Admin approval transaction | `AdminCampaignFlowImpl.ApproveCampaign` (`business_flow/campaign_admin_flow.go`): campaign lock, waiting-for-approval check, future schedule, bundle lock, platform settings, freeze transaction lookup, wallet lock + balance snapshot, fee transaction, status update — all in one transaction. |
| Test-send | `CampaignFlowImpl.SendCampaignTestMessage` (`business_flow/campaign_test_send.go`): 30 s Redis cooldown, fake audience uid, per-recipient short-link allocation, rendered body, best-effort async delivery; mount path `/api/v1/campaigns/:uuid/test-send`. |
| Shortener hosts currently allowed | `allowedShortLinkDomains` in `business_flow`, mirrored by `utils/short_link_traffic.go`. |
| Review exposure today | None: no admin DTO/route, no preview gate, no notification, no automatic approver. |

Checks and results:
- `go build ./...` — pass.
- `go test ./models/ ./app/services/ ./config/ -count=1` — pass.
- `go test ./business_flow/ -run 'TestCampaignReviewFlow|TestDispatchFinalizedCampaignReview' -race -count=1` — pass.
- `go vet ./models/ ./repository/ ./business_flow/ ./app/services/ ./config/` — pass.
- `graphify query "campaign review flow, rating engine, and finalization dispatch"` — confirms the skeleton graph above.
- Repository integration test not run (needs an isolated PostgreSQL DSN).

Remaining problems (baseline gaps this plan must close):
- No deterministic rules: the deployed rating engine is `unconfigured`, so every
  campaign ends in manual review.
- No policy manifest, phrase file, prompt file, or `config/campaign-review/`
  directory; `CAMPAIGN_REVIEW_AI_SYSTEM_PROMPT` is treated as a literal filename,
  not a path-bearing variable.
- Reviews store a suspiciousness score but not structured per-criterion outcomes,
  total points, or score completeness.
- No automatic approver, no preview gate/idempotency, no notification ledger.
- Test-send renders and sends immediately with no review or idempotency.
- No admin review API.
- Interrupted reviews have no resume path (accepted limitation: manual handling).

Next milestone:
Milestone 1 — create the tracked `config/campaign-review/` templates and
development fixtures (manifest, phrase files, prompts, README) without enabling
anything.

## Milestone 1 — Configuration templates and fixtures

Milestone:
Create the tracked `config/campaign-review/` templates and synthetic fixtures.
No loading code and no enforcement.

Completed changes:
- Added `config/campaign-review/README.md` documenting the file roles, profile
  matrix, every manifest field, the phrase-file format, the AI findings
  contract, fixture usage and deployment expectations.
- Added `policy.example.json` with the exact manifest shape from the handoff:
  `version`/`prohibited_phrases.version` = `REPLACE_ME`, `profile: template`,
  empty UUID lists, exact shortener hosts `jo1n.ir`, `joinsahel.ir`, `jzbe.ir`,
  `tracking.placeholder = {uid}` with `path`/`query_value` components,
  `prohibited-phrases.txt` reference, `brand_domains: {}`.
- Added `policy.development.json` (`version: development-fixture-v1`,
  `profile: development`) with four synthetic v4 UUIDs across the two exemption
  lists, the same shortener/tracking settings, and a reference to
  `prohibited-phrases.development.txt`.
- Added synthetic phrase files. `prohibited-phrases.development.txt` yields six
  entries after splitting on newlines/commas and removing one leading `!`
  (including `synthetic-comma-left`, `synthetic-comma-right`,
  `synthetic-leading-bang`); `prohibited-phrases.example.txt` is an explicitly
  synthetic placeholder.
- Added `system-prompt.example.txt` beginning with `TEMPLATE_NOT_CONFIGURED`.
- Added `system-prompt.development.txt` implementing the same response contract:
  contract version, untrusted-input handling, literal A01/A02/A03 behavior,
  brand/domain relationship fields, exact evidence rules and a Persian
  explanation, with no points or final decision.
- Fixed the AI findings contract for later milestones in the README and both
  prompts: `campaign-review-ai-findings-v1` with ordered A01/A02/A03 detections,
  `brands.mentioned`, `brands.destination_brands`,
  `brands.relationship_unknown`, and `explanation`. Code owns validation,
  points (including S03/S04) and the final decision; Milestone 5 will implement
  the parser and add the production prompt (`system-prompt.v1.txt`).
- No real account UUIDs, real prohibited phrases, credentials or provider
  settings are included, and no flag is enabled.

Checks and results:
- `python3` manifest validation (shape, key order, profile enum, UUID v4 format,
  placeholder/components, referenced phrase file, template version markers and
  empty template UUID lists): pass for both manifests.
- Phrase parsing simulation (newline/comma split, trim, one leading `!`
  removed): example → 5 entries, development → 6 entries, no empties or
  duplicates.
- `system-prompt.example.txt` starts with `TEMPLATE_NOT_CONFIGURED`: pass.
- `system-prompt.development.txt` contains the contract version, A01/A02/A03,
  `relationship_unknown`, untrusted-input instructions and the fixture marker:
  pass.
- Every file decodes as UTF-8: pass.
- No Go packages changed, so build/test results are unchanged from Milestone 0.

Remaining problems:
- Nothing loads these files yet; all flags stay false and the template profile
  currently has no runtime rejection.
- The template manifest references `prohibited-phrases.txt`, which intentionally
  does not exist in Git; operators supply it in the private bundle.
- The production-capable prompt is still missing (Milestone 5).
- UUID fixtures must be replaced with isolated development accounts before any
  positive-path exemption test (documented in the README).

Next milestone:
Milestone 2 — parse and validate the manifest and phrase/prompt files, add
`CAMPAIGN_REVIEW_ENABLED`, `CAMPAIGN_REVIEW_TEST_ENABLED`,
`CAMPAIGN_REVIEW_POLICY_FILE` and `CAMPAIGN_REVIEW_TEST_TIMEOUT`, fix
`CAMPAIGN_REVIEW_AI_SYSTEM_PROMPT` path handling, compute the policy hash, and
wire the read-only `/etc/yamata/campaign-review` mount with
`create_host_path: false`, keeping every flag disabled.

