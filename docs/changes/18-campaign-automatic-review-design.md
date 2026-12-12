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

Every enforcement flag stays disabled while milestones 0–7 land.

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
