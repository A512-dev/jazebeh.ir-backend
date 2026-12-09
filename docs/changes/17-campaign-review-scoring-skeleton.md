# 17. Campaign review scoring skeleton

Background: finalized campaigns should be screened by an algorithmic rating
stage and, only after an explicit pass, by an AI review stage. Both stages must
pass before the platform can approve a campaign automatically. The deployed
skeleton deliberately ships **unconfigured** placeholders, so every real
campaign still routes to manual admin review while the rules, prompt, and
response contract are decided later.

This note tracks the milestone-by-milestone work. Milestones 1 through 5 are
complete so far. Commit subjects carry the milestone number, and each section
below starts with the short SHA of the commit that shipped it. The Milestone 5
section ships with the commit that updates this note, so it is identified by its
subject instead of its own SHA.

## Milestone 1 — Types and placeholder scoring services (complete)

Commit: `1abef06b` (Milestone 1: Add campaign review scoring skeleton types and
placeholders).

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
  decision, classification, **nullable** suspiciousness score, explanation, and
  (AI only) model name and provider response ID. A nil score stays
  distinguishable from a zero score.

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
  and response parsing from transport (`BuildPayload`, `ParseResponse`).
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
They intentionally carry no `gorm` tags because the value objects are never
persisted directly; the persisted review row (`CampaignReview`, unique per
campaign) is defined separately below and owns the schema tags. Admin-facing
HTTP DTOs arrive in Milestone 7 as `app/dto/campaign_review_dto.go`, mapped from
these models rather than exposing models directly.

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

- Nothing is wired into finalization yet, and admin endpoints do not expose
  review data.
- The plan's design note referenced for Milestone 8 does not exist in the
  repository yet; it will be written alongside the final implementation.

## Milestone 2 — one persisted review per campaign (complete)

Commit: `83118402` (Milestone 2: Persist one campaign review row per campaign).

### Schema (`migrations/0182_create_campaign_reviews.sql`)

- One row per campaign: `uk_campaign_reviews_campaign_id` is the only
  concurrency guard needed, so a repeated finalization attempt cannot start a
  second evaluation. There is no attempt history; the row keeps the latest
  outcome of each stage only.
- CHECK constraints mirror the model exactly: `progress` is limited to
  `processing`/`manual_review`/`approved`/`superseded`, `current_stage` to
  `algorithmic`/`ai`, both stage decisions to `pass`/`suspicious`/
  `unconfigured`, and `input_hash` to 64 characters.
- `input_snapshot` (`jsonb`) plus `input_hash` (`char(64)`) freeze the reviewed
  facts; a later automatic approval must recompute the hash first, which is why
  the snapshot is `NOT NULL` from the first insert.
- Every stage keeps decision, nullable score, explanation, and sanitized error
  code and message, plus evaluated-at. The AI stage additionally keeps the model
  name and provider response ID. No prompt, raw provider body, or request payload
  is stored.
- `idx_campaign_reviews_progress_updated_at` serves admin lists filtered by
  lifecycle state and ordered by recency.
- `0182_create_campaign_reviews_down.sql` drops the table; reviews are derived
  data that a later review run can regenerate. `run_all_up.sql`,
  `run_all_down.sql`, and `migrations/README.md` are updated, and the down
  include is first in the rollback manifest because it depends on `campaigns`.

### Model (`models/campaign_review.go`)

- `CampaignReviewProgress` is a typed string with `Valid`, `Terminal`, `Scan`,
  and `Value`; `Value()` rejects an unknown state before the database CHECK
  fires.
- `CampaignReview` is the GORM entity (`TableName() = "campaign_reviews"`).
- `Classification()` is derived, never stored: `ClassifyCampaignReview`
  returns suspicious if **either** stage is suspicious, not-suspicious only
  when **both** stages explicitly passed, and unclassified otherwise. A missing
  review row is a separate `missing` state owned by callers, so an absent row is
  never reported as unclassified.
- `NewCampaignReview(input, at)` freezes the snapshot and hash, starts as
  `processing`, and sets the current stage to `algorithmic`; callers persist the
  row before evaluating, so a crash leaves a resumable record.
- `RecordAlgorithmicResult`/`RecordAIResult` validate the decision, keep a nil
  score NULL, normalize empty strings to NULL, clear stale errors and rule
  contributions from a previous attempt, and record the evaluated-at timestamp.

### Repository (`repository/campaign_review_repository.go`)

- `Create` maps a unique violation on either PostgreSQL driver (`pgconn` or
  `lib/pq`) to `ErrCampaignReviewAlreadyExists`, so the caller reloads instead
  of re-evaluating.
- `Update` writes every mutable column explicitly (a `map[string]any`), so a
  cleared error becomes NULL instead of being skipped as a Go zero value; it
  never rewrites `input_snapshot`, `input_hash`, or the campaign identity, and
  reports `ErrCampaignReviewNotFound` when no row matched.
- `ByCampaignID` distinguishes a missing row from an unclassified one, and
  `SummariesByCampaignIDs` reads only the columns admin filters and badges need
  and omits unreviewed campaigns from the map entirely.
- No repository method writes campaign status, budget, cost, or financial rows.

### Checks performed

- `go build ./...`
- `go vet ./models/... ./repository/...`
- `gofmt -l models/campaign_review.go models/campaign_review_test.go
  repository/campaign_review_repository.go
  repository/campaign_review_repository_integration_test.go` (clean)
- `go test ./models/ ./repository/`
- Migration up, rollback, and re-apply on the local development database with
  `ON_ERROR_STOP=1`
- `YAMATA_CAMPAIGN_REVIEW_TEST_POSTGRES_DSN=... go test ./repository -run
  CampaignReviewRepositoryIntegration -v` (all six cases pass)

The new tests prove: a duplicate creation conflicts and leaves the original row
and frozen hash untouched; a missing review stays distinct from an unclassified
one in both `ByCampaignID` and the summary map; outcomes round-trip and a
resolved error is cleared to NULL; missing scores round-trip as NULL rather
than zero; the database itself rejects duplicate reviews, unknown progress, a
short hash, and unknown decisions; and review writes never change campaign
status, budget, cost, or `updated_at`.

### Remaining work

- No production code creates or advances a review yet: finalization does not
  call the repository, and admin endpoints do not read it.
- `golangci-lint` is not installed locally, so `make lint` still cannot run.
- The `campaigns` columns referenced by the integration test are a minimal
  stand-in, not the real table shape.

**Next milestone:** Milestone 2 — persist one review per campaign.

## Milestone 3 — configured AI policy over the shared transport (complete)

Commit: `e5dbc363` (Milestone 3: Configure the campaign review AI policy behind a
disabled flag).

### Configuration (`config/production.go`)

- `ProductionConfig.CampaignReview` nests `AI CampaignReviewAIConfig`, so the
  algorithmic rules in a later milestone get a sibling field instead of a second
  top-level block.
- `CampaignReviewAIConfig.Enabled` defaults to `false`. The deployed value stays
  false, so the AI stage is still the unconfigured placeholder and every real
  campaign continues to manual admin review.
- The transport reuses `SmartTagOpenAIConfig` and the existing
  `ExternalFactory.OpenAI` constructor: one Responses API client, one proxy and
  timeout handling, and one mock switch. Only the env names differ
  (`CAMPAIGN_REVIEW_OPENAI_*`).
- `CAMPAIGN_REVIEW_AI_SYSTEM_PROMPT` follows the smart-tag convention: the value
  is a file path read verbatim at startup, and it is only required when the
  stage is enabled outside mock mode.
- `ValidateProductionConfig` rejects an enabled stage without a prompt, model, or
  positive timeout, token limit, and explanation cap. Mock mode also flips
  `CampaignReview.AI.OpenAI.Mock`, matching the smart-tag switch.
- `env.template` and `docker-compose.beta.yml` list every new variable, which the
  existing configuration-completeness tests enforce.

### Policy (`app/services/campaign_review_policy.go`)

- `ConfiguredCampaignReviewPolicy` implements `CampaignReviewPolicyAdapter`.
  `BuildPayload` serializes the frozen `CampaignReviewInput`, appends its hash,
  and sends it with the configured system prompt, `max_output_tokens`, and the
  optional `temperature`/`reasoning.effort` settings. The hash travels with the
  request so the model reasons over the exact facts that will be persisted.
- `ParseResponse` accepts only `pass` and `suspicious`. `unconfigured` and any
  unknown decision are rejected with `ErrCampaignReviewDecisionInvalid`, because
  a model may not declare its own stage unconfigured. A missing score stays nil;
  a score outside `[0,1]`, unreadable text, or a body without assistant text is
  `ErrCampaignReviewResponseInvalid`. Explanations are trimmed and capped by
  characters (`CAMPAIGN_REVIEW_AI_MAX_EXPLANATION_CHARS`, default 1000).
- Response text extraction (`output_text` or `output[].content[].text`) and the
  fenced-code cleanup are local copies: `business_flow` already imports
  `services`, so the shared helper cannot move down without reversing the
  dependency.
- `NewConfiguredCampaignReviewPolicy` fails with
  `ErrCampaignReviewPolicyIncomplete` before any request when the prompt or model
  is missing.
- `NewCampaignReviewAIReviewerFromConfig` is the only entry point a caller needs:
  a disabled stage returns the placeholder reviewer with a nil client (no
  provider call is possible), and an enabled stage builds the policy and the
  shared client, failing at boot if the credential or base configuration is
  unusable.

### Checks performed

- `go build ./...`
- `go vet ./app/services/ ./config/`
- `gofmt -l` on both new Go files (clean)
- `go test ./app/services/ ./config/`
- `go test ./app/services/ -run
  'TestConfiguredCampaignReviewPolicy|TestNewCampaignReviewAIReviewerFromConfig'
  -v`

The new tests prove: the payload carries the model, the system/user messages,
the serialized input with its hash, and the optional sampling settings; the
policy refuses an incomplete configuration; pass, suspicious, nested
`output[]`, and fenced JSON bodies parse into typed decisions with the derived
classification; unknown decisions, a model-declared `unconfigured`, out-of-range
scores, and unreadable bodies are rejected without a decision; the explanation
cap is applied by characters; a disabled stage returns unconfigured with no
provider call; an enabled stage with the mock transport actually calls the
client and records the parse failure as a stage error instead of a decision; and
an enabled stage without a credential fails to wire. The configuration tests
also assert that the development template keeps the stage disabled and switches
its client to mock mode when external services are mocked.

### Remaining work

- `NewCampaignReviewAIReviewerFromConfig` is not called from `main.go` yet: no
  finalization path consumes a reviewer, and an unused wired value would be dead
  code. Wiring arrives with the orchestrator in the next milestone, together
  with `CampaignReviewRepository` registration. (Milestone 4 left the contract
  where it already lived and only added a compile-time assertion that pins the
  implementation to it; the wiring itself is still open — see the remaining work
  under Milestone 4. Milestone 5 closed both items.)
- The mock OpenAI client still simulates bundle tag scoring only, so enabling
  the stage in mock mode records a parse failure rather than a decision. The
  orchestrator milestone will use a reviewer double for tests rather than
  teaching the shared mock a second response shape.
- No prompt file is shipped: enabling the stage requires a deliberate prompt from
  the deployment.
- Campaign reviews track no policy version. The prompts and the response contract
  are configuration, not a stored schema dimension, so both result types and the
  `campaign_reviews` table were trimmed before the feature shipped.

**Next milestone:** Milestone 4 — the review orchestrator, which creates the
review row, runs the stages in order, records results through the repository,
and decides whether the campaign may be approved automatically.

## Milestone 4 — review orchestrator (complete)

Commit: `aab9c1d1` (Milestone 4: Orchestrate campaign reviews behind a guarded
approval gate).

The pipeline that turns a finalized campaign into one persisted review now exists
in `business_flow/campaign_review_flow.go`. It only records what the stages
actually decided: it never approves a campaign on its own.

### Model lifecycle (`models/campaign_review.go`)

- `MarkStageRunning(stage, at)` sets `current_stage` and keeps `progress` at
  `processing`, so a crash mid-pipeline leaves a resumable record instead of a
  decision nobody made.
- `RequireManualReview(at)` and `MarkApproved(at)` are the two ways to close a
  running review. Both clear `current_stage` and stamp `completed_at`.
  `manual_review` stays unresolved on purpose (an administrator still has to
  decide it), so only `approved` and `superseded` reject further transitions
  with `ErrCampaignReviewClosed`.
- `ApprovalEligible(input)` is the shared auto-approval gate: the review must
  still be `processing`, both stages must have explicitly passed, and the input
  hash must match the frozen snapshot. A review that is merely not eligible
  returns `false, nil` (a normal outcome); a closed review or inputs from another
  campaign returns a typed error (`ErrCampaignReviewClosed`,
  `ErrCampaignReviewIdentityMismatch`).

### Orchestrator (`business_flow/campaign_review_flow.go`)

`CampaignReviewFlow.ReviewFinalizedCampaign(ctx, campaign, totalCost)`:

1. Rejects a nil/zero campaign (`ErrCampaignNotFound`), a campaign that is not
   waiting for approval (`ErrCampaignNotWaitingForApproval`), and an unwired flow
   (`ErrCampaignReviewUnavailable`) before touching any row.
2. Freezes `models.CampaignReviewInput` from the campaign plus the customer's
   account type. `totalCost` is supplied by the caller because campaigns persist
   the audience and budget but not the finalized cost.
3. Creates the row through the repository. The unique `campaign_id` is the
   concurrency guard: a duplicate returns the existing row instead of scoring the
   campaign twice.
4. Runs the algorithmic stage. A stage that does not explicitly pass (including
   the shipped unconfigured placeholder) ends the review in `manual_review` and
   the AI stage is never called.
5. Runs the AI stage only after an algorithmic pass, with the same rule.
6. Applies the gate against **freshly read** campaign facts: it reloads the
   campaign, refuses if its status left `waiting-for-approval`, re-freezes the
   input, and lets `ApprovalEligible` compare hashes. An edit made while the
   stages ran therefore lands in manual review instead of an approval.
7. Approves only through the optional `CampaignReviewApprover` seam. Without it
   (the shipped default) an eligible review still ends in `manual_review`; an
   approver error is returned after the row is safely recorded as manual review.

Stage results are normalized before they are recorded: a stage that returns a
result together with an error can never record a pass or an accusation — the
decision becomes `unconfigured`, the score is cleared, and the reason is stored as
`ALGORITHMIC_ERROR` / `AI_ERROR`. Every stage start, stage result, and outcome is
persisted, so `current_stage` identifies where an interrupted run stopped
(resuming one is still open work). `NewCampaignReviewFlow` substitutes the
unconfigured engine/reviewer for a nil dependency, so a partially configured
deployment routes campaigns to manual review instead of failing finalization.

### Registration

- `repository.CampaignReviewRepository` stays with its implementation in
  `repository/campaign_review_repository.go`, next to the
  `ErrCampaignReviewNotFound` / `ErrCampaignReviewAlreadyExists` sentinels; only
  the older shared interfaces remain in `repository/interfaces.go`. No contract
  moved, so the milestone adds no churn to the shared interface file.
- `ErrCampaignReviewUnavailable` was added to `business_flow/errors.go`.

### Checks performed

- `go build ./...`
- `go vet ./business_flow/ ./models/ ./repository/`
- `gofmt -l` on every touched file (clean)
- `go test ./models/ -run 'TestCampaignReview|TestNewCampaignReview|TestReviewDecision'`
- `go test ./business_flow/ -run TestCampaignReviewFlow`
- `make ci-test-unit` (race detection; `app/dto`, `app/middleware`,
  `app/scheduler`, `business_flow`, `business_flow/tests`)
- `go test ./models/ ./repository/ ./app/services/ ./config/`

The new tests prove: a stage miss ends in manual review and the AI stage is not
called; a suspicious AI result never reaches the approver; an eligible review
without an approver stays in manual review; a configured approver approves once
with the review it resolved; an approver failure is returned while the row is
persisted as manual review; an edited campaign and a campaign that left
`waiting-for-approval` both fall back to manual review without calling the
approver; a stage error is recorded as an unconfigured decision with a stage error
code (never a pass, never a suspicion); a duplicate create reuses the existing
row without running the stages; nil campaign, wrong status, missing customer, and
unwired flow are rejected without creating a row; and the frozen snapshot carries
the campaign identity, content, targeting, schedule, audience, cost, and account
type with a hash that matches the stored `input_hash`.

### Remaining work

- ~~Nothing constructs the flow yet.~~ Milestone 5 now builds
  `repository.NewCampaignReviewRepository(db)`, wires
  `services.NewCampaignReviewAIReviewerFromConfig` into
  `NewCampaignReviewFlow`, and hands the flow to the finalization path, which
  also settles the error policy: a review error is logged and never blocks
  finalization.
- The admin approval screen still does not show
  `SummariesByCampaignIDs`; the repository method exists but no caller reads it
  yet.
- An interrupted review is not resumed: a duplicate create returns the existing
  row as-is, whatever progress it recorded. A resume path has to decide whether
  the frozen snapshot still matches before it continues a stage.
- Missing or inactive customers, an unreadable campaign, and repository failures
  are returned to the caller before or after the row exists; the finalization
  hook records them as a log line only.
- Automatic approval needs a real `CampaignReviewApprover` (status transition plus
  wallet/audience bookkeeping) that re-checks the frozen inputs itself.
- The mock OpenAI client still simulates bundle tag scoring only; the reviewer
  double in `business_flow/campaign_review_flow_test.go` stands in for it.
- No prompt file is shipped and reviews still track no policy version.

## Milestone 5 — finalization wiring (complete)

Every finalized campaign is now handed to the review pipeline. The milestone adds
a `CampaignReviewFlow` dependency to `CampaignFlowImpl` and dispatches it once,
right after the finalization transaction commits.

### Wiring (`main.go`)

- `campaignReviewRepo := repository.NewCampaignReviewRepository(db)` joins the
  other repositories.
- `services.NewCampaignReviewAIReviewerFromConfig(cfg.CampaignReview.AI, services.ExternalFactory{Mock: cfg.MockExternal})`
  builds the AI stage. A disabled stage returns the placeholder reviewer with a
  nil client, so the shipped default still makes no provider call and reviews
  nothing. An enabled stage that cannot be wired aborts boot with
  `initialize campaign review AI reviewer: ...` instead of silently reviewing
  nothing.
- `businessflow.NewCampaignReviewFlow(campaignRepo, customerRepo, campaignReviewRepo, nil, reviewer)`
  is handed to `(*CampaignFlowImpl).SetCampaignReviewFlow`. The `nil` algorithmic
  engine is deliberate: no ruleset exists yet, so the constructor substitutes
  `services.NewUnconfiguredCampaignRatingEngine()`. No `CampaignReviewApprover` is
  wired either, so even an eligible review still ends in manual admin review.
- The setter sits beside `SetMockExternalServices` and follows the same rule: it
  must be called before the flow is used.

### Trigger (`business_flow/campaign_flow_review.go`)

- `dispatchFinalizedCampaignReview(campaign, cost.TotalCost)` is called at the end
  of `UpdateCampaign`'s finalize path: after the budget transaction commits, the
  campaign is persisted as `waiting-for-approval`, and the cost log is written.
  `cost.TotalCost` is passed explicitly because campaigns persist the audience and
  budget but not the finalized cost.
- The review runs in a detached goroutine with a 2 minute deadline
  (`campaignReviewFinalizationTimeout`), mirroring the admin-notification
  dispatch. The deadline is deliberately longer than one AI provider call
  (`CAMPAIGN_REVIEW_OPENAI_TIMEOUT`, default 60s) because the AI stage may only
  start after the algorithmic stage passes, yet a stuck provider still cannot keep
  the goroutine alive forever.
- **Error policy: a review failure never fails finalization.** The campaign is
  already persisted with its budget reserved and the customer has been told it is
  waiting for approval, so the hook only logs
  `campaign review failed for campaign <id>: <err>`. The administrator still
  resolves the campaign manually; a campaign whose review failed looks exactly
  like one that was never reviewed, because both have no review row.
- Duplicate dispatch is safe: the unique `campaign_id` makes
  `ReviewFinalizedCampaign` reuse the existing row instead of scoring the campaign
  twice. A successful finalization dispatches exactly once, because the hook sits
  after the single post-commit point of the finalize path.
- With no wired flow (`SetCampaignReviewFlow` never called, as in the existing
  `UpdateCampaign` unit tests) the hook is a no-op, so the previous behaviour is
  preserved for any caller that builds `CampaignFlowImpl` directly.


### Checks performed

- `go build ./...`
- `go vet ./business_flow/`
- `gofmt -l business_flow/ main.go` (clean)
- `go test ./business_flow/ -run 'TestDispatchFinalizedCampaignReview' -race -count=3 -v`
- `make ci-test-unit` (race detection; `app/dto`, `app/middleware`,
  `app/scheduler`, `business_flow`)

The new tests prove: a dispatched review receives the finalized campaign, its
`waiting-for-approval` status, and the exact reserved cost, with a bounded
context that is not the request context; a stage failure is logged and never
propagates to the finalization caller; and a flow without a wired pipeline
(including a nil receiver) dispatches nothing and panics nothing. The finalize
path itself stays covered by the existing `UpdateCampaign` tests, which keep
running with `reviewFlow == nil`.

### Remaining work

- The hook has no retry or backfill. A campaign whose dispatch was lost (process
  exit between the commit and the goroutine) keeps no review row, and a failed
  review is only visible in the logs.
- The admin approval screen still needs `SummariesByCampaignIDs`.
- Automatic approval still needs a real `CampaignReviewApprover`.
- An interrupted review still has no resume path.
- The mock OpenAI client still simulates bundle tag scoring only, and no prompt
  file ships with the repository.

**Next milestone:** Milestone 6 — surface the review summary on the admin approval
screen (`SummariesByCampaignIDs`) so an administrator sees the stage decisions
before deciding the campaign, and add a resume path for an interrupted review.

