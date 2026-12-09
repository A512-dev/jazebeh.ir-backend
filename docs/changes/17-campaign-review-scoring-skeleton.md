# 17. Campaign review scoring skeleton

Background: finalized campaigns should be screened by an algorithmic rating
stage and, only after an explicit pass, by an AI review stage. Both stages must
pass before the platform can approve a campaign automatically. The deployed
skeleton deliberately ships **unconfigured** placeholders, so every real
campaign still routes to manual admin review while the rules, prompt, and
response contract are decided later.

This note tracks the milestone-by-milestone work. Only Milestone 1 is complete
so far.

## Milestone 1 — Types and placeholder scoring services (complete)

### Types (`models/campaign_review.go`)

- `ReviewDecision` is a typed string (`pass`, `suspicious`, `unconfigured`)
  with `Valid`, `Passed`, `String`, and `Classification` helpers. A boolean would
  conflate "reviewed and cleared" with "could not review"; `Passed()` is true
  only for `ReviewPass`, so an unconfigured stage can never trigger automatic
  approval.
- `CampaignReviewStage` (`algorithmic`, `ai`) identifies the producing stage.
- Classification values are pinned as an external contract:
  `ratingSystem_suspicious`, `ratingSystem_not_suspicious`, and
  `unclassified` (reported when a stage did not decide).
- `CampaignReviewStageError{Code, Message}` records runtime reasons separately
  from a suspicious decision, so a provider outage or missing policy is never
  persisted as an accusation.
- `CampaignReviewInput` is the frozen set of campaign facts a stage may inspect
  (campaign/customer identity, bundle, platform, phase, targeting method, copy,
  link, segments, tags, schedule, audience, budget, cost, account type).
  `Hash()` produces a stable SHA-256 fingerprint with scheduled times
  normalized to UTC, so a later approval can verify the reviewed inputs still
  match.
- `CampaignReviewRuleContribution` carries a rule code, optional rule version,
  decision, nullable score delta, and explanation.
- `CampaignReviewAlgorithmicResult` and `CampaignReviewAIResult` carry a typed
  decision, classification, **nullable** suspiciousness score, explanation,
  optional policy version, and (AI only) model name and provider response ID.
  A nil score stays distinguishable from a zero score.

### Algorithmic placeholder (`app/services/campaign_rating_engine.go`)

- `CampaignRatingEngine` is the narrow one-method interface
  (`Evaluate(ctx, input) (result, error)`).
- `UnconfiguredCampaignRatingEngine` performs no I/O, returns
  `unconfigured` with the unclassified classification, a human-readable
  explanation, no score, no rule contributions, and no stage error. Rules and
  additive scoring will replace it later.

### AI placeholder (`app/services/campaign_review_openai.go`)

- `CampaignReviewAIReviewer` is the narrow one-method interface
  (`Review(ctx, input) (result, error)`).
- `CampaignReviewPolicyAdapter` isolates prompt building, payload construction,
  and response parsing from transport (`PolicyVersion`, `BuildPayload`,
  `ParseResponse`).
- `UnconfiguredCampaignReviewPolicyAdapter` refuses to build a payload and
  returns `ErrCampaignReviewPolicyUnconfigured`, so **no provider call can
  happen** while the prompt and response contract are undecided.
- `CampaignReviewOpenAIReviewer` accepts the existing `SmartTagOpenAIClient`
  and performs at most one `CallResponsesAPI` per review. It reports
  unconfigured outcomes for a missing policy/client without panicking, records
  build/transport/parse/invalid-decision failures as structured stage errors
  with a nil score, and owns no retry policy.
- No database access, notification, or approval logic lives in these services.

### Why these types live in `models` without GORM tags

The repository splits responsibilities as follows:

- `app/dto/` holds HTTP boundary structs (request/response bodies). It never
  imports `models`; the dependency direction is `business_flow`/`services` →
  `dto`.
- `models/` holds GORM entities and domain value objects. GORM entities carry
  `gorm:"..."` tags plus `TableName()`; value objects and query filters carry
  JSON tags only (for example `AgencyDiscount` next to `AgencyDiscountFilter`).
- The application never calls `AutoMigrate`; `migrations/*.sql` is the only
  schema source.

The Milestone 1 types are domain value objects, not HTTP DTOs: services consume
them, the review input and both stage results will be persisted as `jsonb`
columns, and `CampaignReviewInput.Hash()` JSON-encodes the snapshot. Putting
them in `app/dto` would make `models`/`repository` depend on the HTTP layer.
They intentionally carry no `gorm` tags because the persisted review row
(`CampaignReview`, unique per campaign, progress states
`processing`/`manual_review`/`approved`/`superseded`) is Milestone 2 and has no
migration yet; without `AutoMigrate`, tags added now would describe a table that
does not exist. Admin-facing HTTP DTOs arrive in Milestone 7 as
`app/dto/campaign_review_dto.go`, mapped from these models rather than exposing
models directly.

### Checks performed

- `go build ./...`
- `go vet ./models/... ./app/services/...`
- `gofmt -l` on all six new files (clean)
- `go test ./models/ -run 'TestReview|TestCampaignReview' -v`
- `go test ./app/services/ -run 'TestUnconfiguredCampaign|TestCampaignRatingEngine|TestCampaignReviewOpenAI' -v`

All pass. The tests prove the two placeholders return unconfigured without a
score, the AI placeholder makes no provider call (a recording transport
double asserts zero calls), payload forwarding and response parsing work
against a fake policy and fake transport, transport/parse/build failures are
reported as errors, and stub implementations can independently return pass,
suspicious, or error.

### Remaining work

- No review is persisted yet, nothing is wired into finalization, and admin
  endpoints do not expose review data.
- The plan's design note referenced for Milestone 8 does not exist in the
  repository yet; it will be written alongside the final implementation.

**Next milestone:** Milestone 2 — one persisted review per campaign (migration,
repository, progress states `processing`/`manual_review`/`approved`/
`superseded`).
