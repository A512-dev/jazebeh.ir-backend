# 18. Campaign automatic review — implementation ledger

Follow-up: removed the policy/prompt hash at the user’s request and separated
scheduler review settings from the API; review is not a scheduler task. The
production scheduler script filters the review environment as a single group.

Production documentation follow-up: added host bundle creation, editing,
container paths, release updates, and rollback instructions to the deployment
guide. Review is enabled by default in development and staging with mock AI;
production defaults remain disabled pending deployment verification.

This note tracks the implementation of the fixed campaign review contract on top
of the skeleton recorded in
[17-campaign-review-scoring-skeleton.md](17-campaign-review-scoring-skeleton.md).
The skeleton (milestones 1–5 there) already ships: typed review decisions and the
frozen `CampaignReviewInput`, one persisted `campaign_reviews` row per campaign,
a configured AI policy, the two-stage orchestrator, and the
post-finalization dispatch goroutine. Everything below extends that base; the
skeleton's public behavior stays intact until a milestone explicitly changes it.

Working branch: `feat/campaign-automatic-review`, created from `arshiaDev`
because `dev` does not contain the skeleton commits (`1abef06b` … `683ab2bb`).
`dev` and `arshiaDev` are untouched.

Environment defaults: development and staging enable regular review, preview
review, and AI with mock transport. Explicit false values opt out. Production
keeps all review gates disabled by default until deployment verification passes.

## Milestone index

| Milestone | Status | Record |
|---|---|---|
| 0 — Baseline | complete | this section |
| 1 — Configuration templates and fixtures | complete, `7c0b5d2a` | this section |
| 2 — Configuration loading and deployment wiring | complete, `dff7ee8c` | this section |
| 3 — Audit models and storage | complete, `4bf4750d` | this section |
| 4 — Deterministic review | complete, `dedb4438` | this section |
| 5 — Structured AI findings and usable prompt | complete, `5d2c7849` | this section |
| 6 — Complete regular review orchestration | complete, `70a92d5c` | this section |
| 7 — Guarded automatic approval | complete, `04b5d955` | this section |
| 8 — Single-number preview idempotency gate | complete, `f4aa34aa`, `c5fa1e0e`, `0c8d30fe` | this section and [19](19-campaign-test-send-preview-gate.md) |
| 9 — Admin review APIs and summary diagnostics | planned | section below |
| 10 — Production deployment verification | planned | section below |

The earlier skeleton milestones 1–5 remain recorded in
[17-campaign-review-scoring-skeleton.md](17-campaign-review-scoring-skeleton.md).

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
| Review table + constraints + indexes | `migrations/0184_create_campaign_reviews.sql`, `_down.sql` |
| Two-stage orchestrator and approval seam | `business_flow/campaign_review_flow.go` |
| Finalization dispatcher goroutine (2 min bound, error swallowed) | `business_flow/campaign_flow_review.go`, called from `business_flow/campaign_flow.go` `UpdateCampaign` |
| Runtime wiring | `main.go` (`NewCampaignReviewRepository`, `NewCampaignReviewAIReviewerFromConfig`, `NewCampaignReviewFlow`, `SetCampaignReviewFlow`) |
| AI config (environment-specific defaults) | `config/production.go` `CampaignReviewConfig` / `CampaignReviewAIConfig` |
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
`CAMPAIGN_REVIEW_AI_SYSTEM_PROMPT` path handling, and
wire the read-only `/etc/yamata/campaign-review` mount so the application can
start with a missing host bundle, keeping every flag disabled.


## Milestone 2 — configuration loading and deployment wiring

Completed changes:
- Added strict policy and phrase-file parsing, profile/environment validation,
  prompt path loading, and sanitized diagnostics. Stable diagnostic codes
  include `POLICY_CONFIGURATION_INVALID`, `AI_DISABLED`, and
  `AI_CONFIGURATION_INVALID`; they are passed to the review flow without
  becoming content violations or penalty points.
- AI reviewer setup failures use an unavailable reviewer that makes no provider
  calls. Missing/corrupt policies and prompts, invalid profiles and UUIDs,
  placeholder prompts, disabled AI, missing model/credentials, and invalid
  timeout values are covered.
- Wired the two enforcement gates, policy path and preview timeout. Production
  and staging gates stay disabled. The API loads the policy only when an
  enforcement gate is enabled; the campaign scheduler does not receive review
  settings or mount the private bundle.
- Compose mounts private files read-only, excludes private bundle names from
  Git and the image, and can create a missing host bundle directory so the app
  can start. An empty bundle reports diagnostics when review is attempted.
- No policy/prompt digest was restored. The existing campaign input hash is
  retained for later approval checks.

Proxy behavior at Milestone 2: `/test-send` had no route-specific Nginx
timeout, so it fell through to the generic `/api/` route. A Milestone 8
follow-up temporarily added a 300-second route-specific `/test-send` location
to the beta and staging templates. Change 22 removed that override; the
endpoint now uses the generic `/api/` proxy defaults.

Checks and results:
- `gofmt` on changed Go files: pass.
- `GOCACHE=/tmp/campaign-review-go-cache go test ./config/... ./app/services/... ./business_flow/... -count=1`: pass.
- `GOCACHE=/tmp/campaign-review-go-cache go build ./...`: pass.
- `GOCACHE=/tmp/campaign-review-go-cache go vet ./config/... ./app/handlers/...`: pass.
- `bash -n scripts/deploy-campaign-scheduler-beta.sh`, `git diff --check`,
  and PyYAML parsing of both Compose files: pass.
- Added checks that the bundle bind mount creates a missing host directory,
  stays read-only, and the proxy files add no `/test-send` timeout exception.
  Missing files yield sanitized configuration diagnostics, and valid
  development fixtures load under mocked external services.
- `make graphify-update`: pass.
- Full `docker compose config` and container startup could not run: the Docker
  Snap launcher refuses to start because the host's `snapd.apparmor` service is
  unavailable. YAML parsing and focused static checks passed; this leaves the
  real Compose startup behavior unverified in this environment.

Remaining problems: Final suspicious review results, preserving deterministic
findings, preview blocking, notification deduplication and admin diagnostics
require milestones 3–10. Diagnostics are carried into the existing skeleton but
are not yet translated into authoritative final results. The current proxy
timeout interaction is documented and route configuration is checked; the
end-to-end timeout behavior remains to be exercised during preview integration.
Development and staging must not enable the gates before these enforcement
paths work.

Next milestone: Resume milestone 3 audit model and storage review after this
commit, preserving the existing unfinished changes for reassessment.

## Milestone 3 — audit models and storage

Completed changes:
- Extended the frozen review input with review type, account UUID, rendered
  message, destination template and shortener host, pricing factors, part count,
  and policy version. The input hash includes these facts.
- Added criterion outcomes with code, source, status, description, evidence and
  integer points. Added nullable authoritative final result, explanation, total
  points and completeness fields separately from approval progress.
- Kept the original stage probability scores untouched and retained the unique
  one-row-per-campaign constraint.
- Added independent preview attempt storage and repositories for idempotency
  claims, frozen request facts, preparation state, review state and delivery
  state. Fingerprints and recipients are immutable after the claim.
- Added the notification ledger and a unique key across campaign, notification
  type and normalized recipient.
- Added migration 0183, its rollback, ordered manifest entries and migration
  documentation. The down migration removes only the added fields and ledger
  tables, preserving existing review rows and legacy scores.

Checks and results:
- `GOCACHE=/tmp/campaign-review-go-cache go test ./models ./repository -count=1`: pass.
- Isolated PostgreSQL integration test for campaign reviews: pass, including
  0183 up/down/re-up, legacy score reads, null versus zero, frozen facts,
  criterion round trips, duplicate regular rows, preview idempotency claims,
  independent preview state, and notification recipient deduplication.
- `GOCACHE=/tmp/campaign-review-go-cache go vet ./models ./repository`,
  `go build ./...`, and `git diff --check`: pass.
- Migration manifests verified: 183 ordered up entries, 180 down entries, and
  0183 up after 0182 / 0183 down before 0182.

Remaining problems: No recovery worker or preview/notification delivery
behavior is added here; orchestration and enforcement belong to later
milestones.

Next milestone: Milestone 4 — deterministic review rules.

## Milestone 4 — deterministic review

Milestone: 4, completed and committed as `dedb4438`.

Completed changes:
- Added a side-effect-free deterministic rating engine with a separate function
  for each of R01–R11 and S01/S02/S05. It returns structured statuses, integer points,
  deterministic-stage completeness, AI eligibility and technical diagnostics,
  preserving the legacy score fields.
- Added explicit preview exceptions and retained regular rules for campaigns
  whose phase is test. Known matches and points survive unavailable facts or
  configuration; policy version mismatches cannot produce a stage pass.
- Prepared regular review snapshots with owning-account UUID, rendered message,
  destination, shortener hostname, billed factors from the finalization
  reservation, SMS part count and policy version. Rendering and part counts use
  the existing delivery and billing helpers and fixed-width short codes.
- Record sanitized preparation diagnostics and continue independent checks
  when the account or recipient-specific direct-link text is unavailable.
  Partially known text preserves definite phrase and URL findings without
  treating an unknown recipient value as a clear result.
- Added focused tests for recipient, Tehran schedule, SMS part and factor
  boundaries; host lookalikes, repeated and embedded links; literal tracking
  placeholders; phrase normalization and boundaries; missing policy components;
  preview exceptions; and fact preparation.

Checks and results:
- `GOCACHE=/tmp/campaign-review-go-cache go test -race ./app/services ./models ./business_flow -count=1`: pass.
- `GOCACHE=/tmp/campaign-review-go-cache make ci-test-unit`: pass with local
  socket access; the initial sandboxed run could not start an httptest listener.
- `GOCACHE=/tmp/campaign-review-go-cache go build ./...`: pass. Go printed a
  non-fatal warning that the module stat cache is read-only.
- `GOCACHE=/tmp/campaign-review-go-cache go vet ./app/services ./models ./business_flow`,
  `git diff --check`, and `make graphify-update`: pass.
- Focused independent review found no remaining concrete milestone 4 blockers
  after its reported issues were addressed with regression tests.

Remaining problems:
- The deployed flow still uses the placeholder engine. Structured AI findings,
  regular orchestration, guarded approval, preview enforcement and notification
  delivery remain for milestones 5–9. No review gate or automatic approval is
  enabled by this milestone.
- A direct destination with recipient-specific text is recorded as incomplete;
  known portions can still yield definite findings, and manual handling is
  required when the unknown part matters.

Next milestone: Milestone 5 — structured AI findings and usable prompt.

## Milestone 5 — structured AI findings and usable prompt

Milestone: 5, completed and committed as `5d2c7849`.

Completed changes:
- Added the versioned findings contract (`campaign-review-ai-findings-v1`) with
  A01–A03 immediate-rule detections, mentioned and destination brands, an
  unknown-relationship flag, and one Persian explanation. The reviewer rejects
  missing, extra, duplicate, reordered or mistyped fields, invalid UTF-8,
  oversized explanations, non-literal evidence, unmatched rules with evidence,
  destination brands that were not mentioned, contradictory all-clear
  explanations, and provider errors or refusals.
- Replaced AI probability-score decisions in the reviewer with the validated
  contract: a matched immediate rule marks the stage suspicious and no match
  marks it passed. The legacy score stays nil, and points plus final approval
  remain outside the AI stage.
- Persisted only the stage decision, explanation, model name, provider response
  identifier and sanitized error code/message. Raw prompts, payloads and
  provider response bodies never reach the review row.
- Made exactly one provider request per AI stage attempt, with no automatic
  retry and no redirect following. Provider failure, unavailable client,
  invalid decision and invalid input produce distinct sanitized error codes and
  zero requests where the stage cannot run.
- Added production and development prompts that share the same contract section
  from `## Untrusted input` onward. The development prompt is explicitly marked
  as a fixture, and the production prompt contains no fixture language.
- The policy rejects legacy decision instructions, embeds the frozen rendered
  message and destination as untrusted data, labels the request purpose in
  metadata, and never asks the model for scores.
- The mock recognizes campaign-review requests by that metadata purpose and
  returns the same contract the live transport is parsed against. Its
  smart-tag responses are unchanged, and the findings response stays
  authoritative even when an untrusted message contains the smart-tag marker.

Checks and results:
- `GOCACHE=/tmp/campaign-review-go-cache go test ./app/services/... ./models/... ./business_flow/... ./config/... -race -count=1`:
  pass.
- `GOCACHE=/tmp/campaign-review-go-cache go vet ./app/services/... ./models/...`:
  pass.
- Focused tests cover all immediate rules, multiple brands, unknown
  destinations, evidence outside the message and destination, malformed and
  incomplete responses, duplicates, provider failures and refusals, missing or
  invalid configuration, embedded instructions, invalid UTF-8 input, redirects,
  the one-request maximum, preserved model/response identifiers, prompt
  alignment, and the unchanged smart-tag mock.
- `GOCACHE=/tmp/campaign-review-go-cache go build ./...`, `gofmt -l` on the
  edited files, and `git diff --check`: pass.

Remaining problems:
- The validated findings are consumed in memory only; criterion persistence and
  point assignment belong to milestone 6. `relationship_unknown` therefore does
  not yet affect scoring.
- The deployed flow still wires the unavailable reviewer by default and has no
  approver, so no review gate or automatic approval is enabled.
- Candidate values are still not normalized before matching, as deferred by the
  design.

## Milestone 6 — complete regular review orchestration

Milestone: 6, completed and committed as `70a92d5c`.

Completed changes:
- Wired the deterministic engine into the deployed review flow. When no usable
  policy exists the engine still reports an unconfigured stage, so the default
  path remains manual review.
- Connected preparation, code checks, conditional AI and aggregation. AI runs
  only after complete preparation, an explicit code pass, fewer than three code
  points and no matched immediate `R` criterion. The flow rechecks those facts
  itself instead of trusting `AIEligible`, so an immediate code match always
  produces zero provider calls.
- Added code-owned findings scoring. A01–A03 remain immediate matches worth no
  points. S03 adds one point when no brand is mentioned. S04 adds two points
  when a destination exists and no mentioned brand is verified for it, including
  an unknown relationship; a verified relationship to at least one mentioned
  brand avoids S04, and a missing destination makes S04 not applicable.
- Added final aggregation: any immediate code or AI match, a code score of at
  least three, a combined score of at least three, or a technical/incomplete
  score produces suspicious; otherwise the final result is approved. The final
  result, explanation, total points, score completeness and every criterion are
  persisted together. Stage evaluation timestamps remain persisted, and policy
  identity remains in the frozen input snapshot.
- An AI failure preserves the code criteria and code points, records the AI
  criteria as unavailable, marks the score incomplete and produces a technical
  suspicious result. No AI content match or point is fabricated. An unavailable
  or incomplete code stage follows the same technical-suspicion rule.
- Skipping AI after code-stage suspicion records A01–A03 and S03/S04 as
  `not_evaluated`, so the audit shows why those rules did not contribute.
- The final result is authoritative for external classification, with legacy
  rows falling back to their stage decisions. The admin summary projection now
  selects `final_result` as well.
- The shared approval gate now requires an approved, complete final result in
  addition to both stage passes and the unchanged input hash. No approver is
  wired, so automatic approval remains gated.
- Duplicate dispatch still reuses the campaign's existing review row without
  running either stage again.

Checks and results:
- `GOCACHE=/tmp/campaign-review-go-cache go test ./app/services/... ./models/... ./business_flow/... ./config/... ./repository/... -race -count=1`:
  pass.
- `GOCACHE=/tmp/campaign-review-go-cache make ci-test-unit`: pass.
- `make graphify-update`: pass; the incremental graph and offline HTML were
  refreshed after the source and change-note edits.
- `GOCACHE=/tmp/campaign-review-go-cache go vet` on the changed packages,
  `go build ./...`, `gofmt -l` on edited Go files and `git diff --check`: pass.
- Focused tests cover code-only blocking, code scores below and at three, zero
  AI calls after immediate code matches, combined totals below and at three,
  immediate AI matches, S03/S04 point assignment and unknown relationships,
  missing destinations, preserved code findings on AI failure, technical
  suspicion without invented points, incomplete code facts, authoritative
  classification, persisted final outcomes and policy identity, and the
  final-result-aware approval gate.
- The repository integration test now checks that the summary projection uses
  the authoritative final result; it was not run here because no isolated
  PostgreSQL DSN is configured.

Remaining problems:
- The automatic approver, preview idempotency gate, notification ledger use,
  admin APIs and deployment documentation belong to milestones 7–10.
- A real isolated PostgreSQL run remains pending for the final-result summary
  projection change.
- Configuration diagnostics are still carried by the flow but are not yet
  surfaced through an admin DTO; that belongs to milestone 10.
- Candidate normalization remains deferred by the design.

Next milestone: Milestone 7 — connect the guarded automatic approval path.

## Milestone 7 — guarded automatic approval

Milestone: 7, completed and committed as `04b5d955`.

Implemented:

- Added a typed `approval_progress` lifecycle (`in_progress`, `approved`,
  `failed`) separate from the review result. The repository claims approval with
  one compare-and-set update on a processing row whose approval field is still
  null, so a retry or competing dispatch cannot consume the reserved budget
  twice.
- Wired the production approver in `main.go`. An eligible review now enters the
  same campaign approval transaction as the administrator path instead of
  stopping at the seam.
- Refactored `AdminCampaignFlowImpl.ApproveCampaign` into a shared approval
  transaction used by both administrator and review-driven approval. The
  schedule, bundle lock, Smart Targeting preview, platform-settings, freeze
  transaction, wallet lock, balance snapshot and fee transaction safeguards are
  applied identically on both paths.
- Added review revalidation inside the locked approval transaction. The review
  row is locked after the campaign row, the stored approval claim must still be
  `in_progress`, the frozen snapshot must still match the locked campaign facts,
  its total cost must equal the freeze transaction amount, and
  `ApprovalEligible` must still report true.
- Approval now decodes the stored snapshot and rebuilds its campaign-derived
  facts from the locked campaign row, retaining only snapshot-owned facts such
  as policy identity, price factors, account identity and total cost. The
  rebuilt input hash must equal the stored hash, so short-link-domain,
  rendered-body or any other mutable campaign edit is detected even when a
  field-by-field comparison would miss it. The account diagnostic is preserved
  and the render diagnostic is rebuilt in the original order.
- Mark a review approved only inside the approval transaction. A failure rolls
  back the campaign, wallet, balance and review changes together. The flow then
  conditionally records `approval_progress=failed` and returns the review to
  `manual_review` without retrying the financial transaction. If an
  administrator resolved the campaign first, the conditional failure update
  affects no rows and the terminal review is preserved.
- Administrator approval and rejection now mark an open review `superseded` in
  the same transaction. A pipeline write that loses to such a terminal decision
  adopts the stored row instead of reverting it, and the repository's guarded
  `Update` refuses to reopen an approved or superseded review. A late stage,
  manual-review or supersede write therefore cannot erase an administrator's
  outcome or a completed automatic approval.
- Added best-effort post-approval customer and administrator SMS notifications.
  Each campaign/type/normalized recipient is claimed in
  `campaign_review_notifications` before the provider call; an existing claim,
  including a failed or uncertain attempt, suppresses the resend. Delivery
  failures are recorded but never turn a committed approval into a failure.
- Added a `campaign_review_auto_approved` audit record for success and failure,
  migration 0184 for the PostgreSQL enum value, its no-op down migration, and
  aggregate-manifest/README entries.
- Updated deployment documentation to describe the guarded automatic approval
  behavior and the notification ledger.

Checks and results:
- `GOCACHE=/tmp/campaign-review-go-cache go test ./models/...
  ./business_flow/... ./app/services/... ./config/... -race -count=1`: pass.
- `GOCACHE=/tmp/campaign-review-go-cache go test ./repository/...
  -run CampaignReviewRepositoryIntegration -race -count=1 -v` against the
  development PostgreSQL server, using its own disposable schemas: all eleven
  subtests pass, including the atomic single-use approval claim, repeated
  failure handling, terminal-review write protection, the authoritative
  final-result summary projection, preview idempotency, and notification
  recipient deduplication.
- Migration `0184` and its no-op down migration were applied and rolled back
  together inside one transaction on the development database; PostgreSQL
  accepted the enum change without leaving the schema modified.
- `GOCACHE=/tmp/campaign-review-go-cache go vet` on the changed packages:
  pass.
- `make build`, `gofmt -l` on the edited Go files, and `git diff --check`: pass.
- Focused tests cover the durable claim, lost-claim reuse, approval failure
  returning to manual review, approval-progress value handling, snapshot
  comparison (including equivalent schedule instants and changed facts),
  rebuilt-hash stability across the stored JSON round trip, short-link-domain
  and rendered-body change detection, account-diagnostic preservation,
  terminal-review adoption after a losing pipeline write, normalized recipient
  deduplication, existing-claim suppression, executor failure without
  notifications, and failed delivery recording.

Remaining problems:
- The notification ledger intentionally provides at-most-once delivery; a
  process crash after claiming but before the provider call leaves no retry.
- The single-use approval claim intentionally has no automatic lease recovery.
  A process crash after the claim commits but before the approval transaction
  leaves the review in `processing` with `approval_progress=in_progress`; the
  campaign remains in `waiting_for_approval`, so an administrator can still
  approve or reject it, but the automatic path will not retry.
- The preview idempotency gate, admin review APIs, summary diagnostics and final
  deployment verification remain for milestones 8–10.

Next milestone: Milestone 8 — add the single-number preview idempotency gate.

## Milestone 8 — single-number preview idempotency gate

Milestone: 8, completed and committed as `f4aa34aa`, `c5fa1e0e` and
`0c8d30fe`. The consolidated implementation and verification record is
[19-campaign-test-send-preview-gate.md](19-campaign-test-send-preview-gate.md).

Completed changes:
- Added a separate preview orchestration path for
  `POST /api/v1/campaigns/:uuid/test-send`, enabled only by
  `CAMPAIGN_REVIEW_TEST_ENABLED`. With the gate disabled the endpoint keeps its
  legacy cooldown and best-effort asynchronous behavior and does not require an
  idempotency key.
- When the gate is enabled, a key in `idempotency_key` in the JSON body or the
  `Idempotency-Key` header is required and bounded to 128
  characters (not bytes). The flow claims one
  `campaign_review_preview_attempts` row per customer and key before any preview
  preparation or provider work. The row freezes the campaign UUID, normalized
  recipient, full campaign specification fingerprint and exact rendered body,
  short-link result and billed factors.
- Added guarded repository transitions for preparation, review and delivery.
  Every transition updates only mutable columns and only from the expected
  state, so concurrent requests cannot overwrite another worker's review or
  delivery outcome. Delivery can only be claimed for a completed, approved
  review with a complete score, and only once.
- Retries read the stored attempt instead of resending. Accepted delivery
  returns the original result as a duplicate; failed, claimed, uncertain,
  blocked, incomplete and processing attempts return stable error codes without
  another provider call. A key reused with a different campaign, recipient or
  campaign specification returns an idempotency conflict.
- Added the exact preview review path. It reuses the deterministic and AI
  stages against the exact delivered body, calculates SMS parts from that body
  without adding the opt-out suffix twice, and never writes a regular campaign
  review, campaign status, approval progress or notification row.
- Provider dispatch in the gated path is synchronous with a detached 60-second
  timeout. A provider error or panic after contact records `uncertain`, not
  `failed`, and is never retried automatically. Persistence failure after a
  provider accepts the message returns success with a warning rather than
  inviting a duplicate send.
- Added `review_id` and `review_result` to successful and failed responses and
  mapped stable preview errors to 400, 409, 422, 502 and 503. Audit writes are
  best-effort and tolerate a nil audit repository.
- Wired the preview repository in `main.go` with the test-review flag and added
  focused tests for fingerprints, preparation round trips, stored outcomes,
  conflicts, blocked and incomplete reviews, preparation failure, review
  failure and invalid result handling, uncertain and claimed deliveries,
  failed delivery replay, provider-failure classification, approved send-once,
  the per-customer cooldown, the disabled-flag legacy path, duplicate
  responses, exact body part counts, and the test double used by the delivery
  tests.
- Split the claimed-attempt state machine from key validation and cooldown
  (`runClaimedCampaignTestPreview`) and extracted provider-failure recording
  (`failCampaignTestPreviewDelivery`) so the transition and classification
  behavior is directly testable without bypassing the public request gate.
- Added a 300-second route-specific `/test-send` proxy budget to the beta and
  staging Nginx templates, ahead of the shorter general campaign route, and
  covered the directive and ordering in the edge-config test.

Checks and results:
- `go build ./...`, `go vet` on the changed packages, and `gofmt` on the edited
  files: pass.
- `go test ./business_flow/... ./models/... ./app/services/...
  ./app/handlers/... ./repository/... -count=1`: pass.
- `make ci-test-unit` (`go test -race` for DTO, middleware, scheduler and
  business-flow packages): pass.
- Focused preview tests
  `go test ./business_flow/ -run 'CampaignTestPreview|PreviewPreparation|ResolveExistingCampaignTestPreview|DeliverCampaignTestPreview|FailCampaignTestPreview|CampaignTestSendCooldown|CampaignTestSendWithoutPreviewFlag|CampaignReviewRenderedBodyPartCount' -count=1`:
  pass, including a `-race` run. The new cases verify that preparation,
  review and invalid-result failures are terminal without a delivery claim,
  that an approved complete review claims and sends exactly once before a
  replay returns the stored duplicate, that a provider error is recorded
  as `failed` before contact or `uncertain` after contact, that the customer
  cooldown rejects a second claim, and that the disabled flag keeps the
  idempotency-free legacy response and audit path.
- Confirmed migration `0185_extend_campaign_review_audit.sql` defines every
  preview transition field, including `score_complete`, `delivery_state`,
  `technical_error_code`, and the unique customer/idempotency-key constraint.
- Regenerated `docs/docs.go`, `docs/swagger.json`, and `docs/swagger.yaml` for
  the conditional `Idempotency-Key` header, the review-aware endpoint
  description, the added response fields, and the 422/502/503 mappings.
- `go test ./repository -run TestCampaignReviewRepositoryIntegration -race
  -count=1` against the development PostgreSQL server passed, including a new
  subtest that races two claims for the same customer/idempotency key, verifies
  one winner and one `ErrCampaignReviewPreviewAttemptExists`, then exercises
  the guarded preparation, review, delivery-claim and delivery-record
  transitions including rejection of a second delivery claim.
- `python3 -m unittest scripts/test_staging_edge_config.py -v`: pass, including
  the new check that both Nginx templates set 300-second send/read timeouts for
  `/test-send` before the general campaign regex.

Remaining problems:
- An uncertain delivery is terminal by design. Recovery is manual and
  ticket-driven: an operator can resolve `claimed`, `failed` or `uncertain` with
  a ticket and provider evidence, but there is no audited admin API and no
  automatic lease recovery for a process crash after a claim.
- A review failure is terminal for that idempotency key, so a transient
  provider outage requires a new key and waits for the existing customer-wide
  cooldown. The cooldown remains global per customer rather than per campaign.
- Recovery remains manual. `delivery_state` is never reset to `not_started`, and
  a stale pre-provider attempt must be abandoned rather than re-driven.
- Admin review APIs and summary diagnostics are implemented. Staging deployment
  verification remains for milestone 10.

Next milestone: Milestone 10 — production deployment verification.

## Milestone 9 — admin review APIs and summary diagnostics

Status: implemented.

- Added `review_summary` to the bounded admin campaign-list projection, with
  explicit missing, processing, legacy, suspicious, approved, unclassified and
  unavailable states.
- Added a read-only `GET /api/v1/admin/campaigns/{id}/review` endpoint under
  the existing admin authentication and `campaign:read` authorization.
- Returned criteria/evidence, stage results, safe technical diagnostics,
  timestamps, policy version, frozen input hash and approval progress without
  exposing frozen campaign text, prompts, credentials, raw provider payloads or
  provider response identifiers.
- Kept approval/rejection on the existing transactional campaign endpoints.
- Regenerated OpenAPI output.
- Added focused flow tests for review states, missing reviews and diagnostic
  sanitization, plus route authorization coverage.

### Frontend integration

- The existing `GET /api/v1/admin/campaigns` response now includes a
  `review_summary` on every item. Use its `status` for a badge: `missing`,
  `processing`, `legacy`, `suspicious`, `approved`, `unclassified`, or
  `unavailable`.
- Fetch `GET /api/v1/admin/campaigns/{id}/review` when an admin opens the review
  panel. A valid campaign with no review returns `200` and `status: "missing"`;
  an unknown campaign returns `404`. The route uses existing admin auth and
  `campaign:read` permission.
- Show criterion evidence and stage explanations from the detail response.
  Diagnostic messages are generic and sanitized; the response omits prompts,
  credentials, raw provider payloads, provider response IDs, and frozen
  campaign text.
- Keep approve/reject buttons on their existing endpoints. No new workflow
  step is needed for routine campaign actions; if review detail returns `503`,
  show an unavailable/retry state.

Next milestone: Milestone 10 — production deployment verification.

## Milestone 10 — environment defaults and deployment verification

Status: implementation in progress; live staging verification is blocked by
the unavailable local Docker runtime and has not been claimed complete.

Implemented in this milestone:
- Development and staging config defaults enable regular review, preview review,
  and AI with mock transport; explicit false values remain opt-outs. Production
  defaults remain disabled.
- Staging Compose exposes those opt-outs and keeps the campaign scheduler review
  gates disabled.
- `CAMPAIGN_REVIEW_AI_TRANSPORT=mock|live` is independent of
  `EXTERNAL_SERVICES_MODE`; staging can select live campaign-review AI while
  other services remain mocked. The configured private key and endpoint are
  passed only to the application, and live transport requires a restricted proxy.
  Unsupported live transport outside production or staging remains mocked and
  records a technical configuration diagnostic.
- Development fixture policy is rejected in production. Missing or invalid
  review configuration continues to produce sanitized technical diagnostics.
- Updated staging, production configuration, fixture-bundle, and milestone
  guidance in their existing documents.

Still required before completion:
- Configure and verify a destination-restricted staging egress proxy; default
  staging network isolation remains unchanged.
- Deploy with Docker on the staging host and exercise approved, suspicious,
  provider-failure, duplicate and uncertain preview through Nginx. Verify
  `/test-send` uses the generic `/api/` proxy defaults, notification
  at-most-once behavior, customer-wide cooldown, and absence of pre-provider
  retries.
- Extend production preflight as needed and record staging deployment and
  rollback evidence.

Exit criteria:
- Staging verification passes, production flags remain disabled until approved,
  and operators can manually diagnose a stuck or uncertain preview attempt.

## Milestone 11 — final acceptance

Frontend compatibility follow-up: test-send accepts `idempotency_key` in the
JSON body as an alternative to the `Idempotency-Key` header. Supplying both
with different values is rejected. Retries must reuse the same key.
For example, send `{"target_phone_number":"09123456789","idempotency_key":"<generated-uuid>"}`.
Use a new UUID for each intentional test and reuse it after a timeout or lost
response. An existing customer-scoped key cannot be reused for changed inputs.

Preview pricing follow-up: when no reservation exists, derive SMS line and
segment factors using the finalization pricing rules, including the 1.0 segment
factor for smart targeting and Excel audiences. Recheck prepared factors before
delivery; unavailable prices leave the review incomplete.

Status: incomplete; local code and isolated database checks passed, but deployed
staging acceptance could not run in this workspace.

Completed checks:
- `GOCACHE=/tmp/jazebeh-m10-go-cache GOPROXY=off go test ./config ./app/services ./business_flow ./repository -count=1` — pass.
- Config tests clear review environment variables and confirm development and
  staging default all three review gates on with mock transport; explicit false
  values remain supported as opt-outs.
- `GOCACHE=/tmp/jazebeh-m10-go-cache GOPROXY=off make ci-test-unit` — pass, including race detection. Local socket access was required for the scheduler `httptest` server.
- `GOCACHE=/tmp/jazebeh-m10-go-cache make build` and `make vet` — pass.
- `python3 scripts/test_staging_edge_config.py` — pass; staging and beta Compose YAML parse successfully.
- `docker compose ... config -q` with `config/staging.env.example` and a temporary
  pgAdmin env-file path — pass; no containers were started.
- Migrations `0182`–`0184` applied on a disposable PostgreSQL 15 container;
  `0184` down (documented no-op), `0183`/`0182` down, then all three reapplied —
  pass. Final review tables and audit enum value were present.
- `go test ./repository -run '^TestCampaignReviewRepositoryIntegration$'` against
  disposable PostgreSQL — pass, including guarded preview transitions and
  stale-input invalidation.
- `make graphify-update` — pass after indexed source changes.

Blocked checks:
- This checkout has no `.env.staging`, provisioned staging secrets/certificates,
  frontend image, or remote deployment workflow. The staging deployment script
  was not run and no live staging containers were changed. The staging hostname
  also did not resolve from this workspace, so its health route was inaccessible.
- The destination-restricted live-AI proxy and deployed Nginx route verification
  remain unconfigured. No staging send or notification was attempted.

Acceptance is not complete. Production review flags remain disabled by default.
Request confirmation for the final milestone commit only after the remaining
deployed staging checks pass and their evidence is recorded here.
