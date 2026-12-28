# Campaign review guide

Campaign review checks a finalized campaign before automatic approval and, when enabled, checks a rendered test message before delivery. It combines deterministic rules with validated AI findings. A suspicious or incomplete finalized review requires manual review; an incomplete preview cannot authorize delivery.

## Flow at a glance

1. The flow captures the campaign facts and evaluates deterministic rules.
2. If no immediate rule matched, the score is below three, and required facts are complete, it requests AI findings.
3. Go validates those findings and assigns points; the AI does not assign the score.
4. Aggregation records the criteria, score, completeness, and final result. An immediate match, a score of three or more, or a technical failure produces a suspicious outcome.
5. A passing finalized review is only eligible for automatic approval after the campaign is read again and its review is rechecked in the approval transaction.

A suspicious result is not necessarily a finding of prohibited content: missing facts, provider errors, or invalid configuration can also prevent automatic approval.

## Deterministic review

[`campaign_deterministic_review.go`](../app/services/campaign_deterministic_review.go) checks the campaign and the configured policy without AI. An `R` rule is an immediate flag; an `S` rule contributes points. Three points or more is suspicious.

| Rule | Match | Points |
| --- | --- | ---: |
| R01 | Regular campaign account is outside the general exemption list | Immediate |
| R02 | SMS line factor is 1.5 without an account exemption | Immediate |
| R03 | Schedule is missing or outside 10:00–21:00 Tehran time | Immediate |
| R04 | Audience exceeds 100,000 | Immediate |
| R05 | Rendered message fails the authorized shortener URL rule | Immediate |
| R06 | Destination fails the required tracking-placeholder rule | Immediate |
| R07 | SMS has four or more parts | Immediate |
| R08 | Platform is Bale, Rubika, or SPlus | Immediate |
| R09 | Regular campaign does not use smart targeting | Immediate |
| R10 | Effective billed segment factor exceeds one | Immediate |
| R11 | Rendered message contains a configured prohibited phrase | Immediate |
| S01 | Audience is 30,000–59,999 | 1 |
| S02 | Audience is 60,000–100,000 | 2 |
| S05 | SMS has exactly three parts | 2 |

For example, 45,000 recipients and a three-part SMS produce three points, so the campaign is suspicious before the AI stage. Criteria can also be `clear`, `not_applicable`, or `unavailable`. Missing required facts make the review incomplete. Preview reviews intentionally do not apply some regular-campaign rules, including schedule and audience rules.

## AI findings and scoring

[`campaign_review_policy.go`](../app/services/campaign_review_policy.go) builds the provider request from the configured prompt and rendered message and extracts the response. [`campaign_review_findings.go`](../app/services/campaign_review_findings.go) validates the response as untrusted data: it checks the JSON contract, required detections, evidence against the actual message or destination, brand mentions, and the Persian explanation. Malformed or inconsistent findings are a technical failure, not a clean result.

[`campaign_review_scoring.go`](../app/services/campaign_review_scoring.go) derives these criteria from validated findings:

| Rule | Finding | Effect |
| --- | --- | --- |
| A01 | Reference to a real person | Immediate flag |
| A02 | Political reference | Immediate flag |
| A03 | Profanity, vulgarity, or sexual content | Immediate flag |
| S03 | No brand is mentioned | 1 point |
| S04 | Destination does not relate to a mentioned brand, or the relationship is unknown | 2 points |

S04 is not applicable without a destination. For example, one deterministic point plus an S04 match yields three points and a suspicious result.

[`smart_tag_openai_mock.go`](../app/services/smart_tag_openai_mock.go) returns simulated campaign review findings for local testing: no A01–A03 matches and no mentioned brands. Go still scores those findings, so the mock can produce S03 and possibly S04 points.

## Aggregation and orchestration

[`campaign_review_aggregation.go`](../business_flow/campaign_review_aggregation.go) decides whether AI is needed and combines the results. It retains rule-level outcomes and does not invent penalty points for technical failures; nevertheless, an incomplete result cannot authorize approval.

[`campaign_review_flow.go`](../business_flow/campaign_review_flow.go) creates the review snapshot, runs the stages, records the final result, and coordinates automatic approval. It rereads the campaign and claims approval before invoking the approver. Its `ReviewPreview` method evaluates the actual rendered preview body, including its part count, with preview-specific rules. The finalized-campaign integration calls the review flow from [`campaign_flow.go`](../business_flow/campaign_flow.go).

## Approval and administrator decisions

[`campaign_review_approval.go`](../business_flow/campaign_review_approval.go) connects a passing review to the shared approval transaction in [`campaign_admin_flow.go`](../business_flow/campaign_admin_flow.go). Inside that transaction:

- **Automatic approval:** `resolveReviewForApproval` locks and reloads the review, checks its identity and approval progress, rebuilds campaign-derived facts, compares the stored input hash and cost, and checks eligibility again. This catches changes between review and approval.
- **Manual approval:** `supersedeOpenReview` marks an open review superseded because an administrator resolved the campaign outside the automatic path.
- **Manual rejection:** the same superseding operation closes an open review when the administrator rejects the campaign.

The review transition and campaign update occur in the same transaction. An error prevents that transaction from committing. Approval notifications are handled after successful execution, outside the transaction.

## Test-send preview

[`campaign_test_send_preview.go`](../business_flow/campaign_test_send_preview.go) manages the reviewed test-send attempt: it requires an idempotency key, prepares and reviews the recipient-specific rendered message, records the attempt, and checks that the review is complete and approved before delivery. It also rechecks current inputs before sending. Attempt state and fingerprints support safe handling of repeated requests.

## Policy and diagnostics

[`config/campaign_review.go`](../config/campaign_review.go) loads and validates the versioned policy, including account exemptions, authorized shortener hosts, tracking settings, prohibited phrases, and brand domains. It also enforces environment/profile compatibility; for example, the development fixture policy cannot enable review in production.

[`config/campaign_review_diagnostics.go`](../config/campaign_review_diagnostics.go) reports policy, AI, provider, and timeout configuration problems. These diagnostics matter because incomplete review configuration prevents the automatic path from authorizing approval or reviewed test delivery.

## Finalized campaign: start to finish

1. **Finalize and reserve the budget.** The campaign update flow calculates cost, performs the relevant targeting checks and reservations, changes the campaign to `waiting_for_approval`, and freezes the cost in the customer's wallet in a transaction. If that transaction fails, review is not dispatched.
2. **Persist the review before commit.** When regular review is enabled, the same transaction creates the unique review row and freezes campaign facts, account facts, the policy version, the brands mapped to the destination host, the cost, and the billed factors. A review insert failure rolls back finalization and the reservation together.
3. **Dispatch after commit.** The creator evaluates the frozen input with a two-minute deadline. The algorithmic stage and, if eligible, the AI stage record their progress and results.
4. **Recover interrupted work.** At startup and once a minute the application checks for abandoned reviews. After three minutes without an update, a regular review moves to manual review. Its campaign and wallet stay available for the normal administrator decision.
5. **Record the outcome.** Aggregation persists the criteria, points, explanation and completeness. Suspicious or incomplete results transition to `manual_review`. A complete approved result is a rating outcome and is still subject to the separate approval gate.
6. **Approve only if still eligible.** The flow reloads the campaign, rebuilds fresh input, checks eligibility, and claims the approval. The shared approval transaction then locks the campaign and review, checks the stored review identity and approval claim, rebuilds the campaign-derived facts, compares the snapshot hash and cost, and rechecks eligibility. If successful, the transaction resolves the review and approves the campaign while consuming the reserved budget. If the campaign changed, the approval cannot use the old review.
7. **Notify after approval.** Automatic approval attempts notifications to the customer representative and active administrators after the approval transaction. A ledger claims each campaign/type/recipient before sending; an existing claim suppresses another attempt, including after a failure or uncertain result.

The review's lifecycle is distinct from campaign status: `processing` means review work is underway; `manual_review` means an administrator must handle it; `approved` means the automatic approval completed; and `superseded` means the campaign was resolved outside automatic approval. Separate approval progress can be `in_progress`, `approved`, or `failed`. Manual approval, rejection, customer cancellation and administrator cancellation supersede an open review under the campaign lock and clear any active approval claim. Review creation checks the locked campaign status before inserting.

Administrators can inspect the review via `GET /api/v1/admin/campaigns/{id}/review`; `{id}` is the numeric campaign ID. The endpoint can explicitly report that a review is missing. The persisted review record and its criteria are more useful for diagnosis than interpreting `suspicious` as a single reason.

When finalized review is enabled, the pending-approval alert waits for the review outcome. Administrators receive it if the campaign still awaits a decision. Automatically approved campaigns use the approval notification.

## Reviewed test send: start to finish

The endpoint is `POST /api/v1/campaigns/{uuid}/test-send`. The flow validates the request and customer ownership. New sends also require a sendable campaign, valid platform, and nonempty content. Test sending is permitted for campaigns in `initiated` or `in_progress` state.

The API CORS allowlist accepts the `Idempotency-Key` header for configured browser origins. The bundled public Nginx edge serves same-origin clients and strips upstream CORS headers.

When `CAMPAIGN_REVIEW_TEST_ENABLED` enables the preview gate:

1. Supply an idempotency key of at most 128 characters in the `Idempotency-Key` header or the JSON `idempotency_key` field. If both are provided, they must match. The recipient is normalized and the request is fingerprinted from the campaign inputs and recipient.
2. The system looks up an existing attempt by customer and key. For a new key, it enforces the five-second per-customer cooldown and claims a persisted attempt. Reusing the key with a different campaign, recipient, or input fingerprint produces a conflict.
3. Preparation creates the test link and exact rendered body and captures the applicable pricing factors. The body and factors are persisted so a resumed attempt uses the same prepared facts. The preview review calculates parts from the rendered body, avoiding a second opt-out suffix count.
4. The flow claims the review and runs the same deterministic, AI, and aggregation logic with `review_type = preview`. Regular-only checks R01, R03, R04, R09, S01, and S02 are not applicable. R05 is not applicable when a preview has no link; R06 is not applicable when the preview has no destination. Other applicable checks still run.
5. The attempt stores the result, explanation, points, completeness, criteria, and any technical error. A suspicious, incomplete, invalid, or failed review does not reach the provider.
6. Before delivery, the flow reloads the campaign and compares the fingerprint, permitted status, and applicable pricing factors. Changed inputs invalidate the review. Only then does it claim delivery and send the prepared body.
7. A claimed SMS preview makes at most one provider submission. A matching positive acknowledgement with a provider message ID records `accepted`. An explicit recipient rejection records `failed`. A missing, malformed or uncorrelated acknowledgement, or a lost response, records `uncertain`.
8. A repeated key returns the stored outcome or indicates that work is in progress. An accepted delivery returns a duplicate response, including after finalization. A budget calculated by Smart Targeting Test finalization does not invalidate its receipt. A failed or uncertain provider outcome is not automatically resent for that key. If the provider accepted the message but recording that state failed, the response can include a warning; provider acceptance is not proof of handset delivery.

A failed delivery-claim write returns the stored outcome if another caller advanced it. If delivery is still unclaimed, the request returns a temporary error and a later request can retry with the same key. Recovery fails stale preparation and review work. A stale delivery claim becomes uncertain. A completed approval with delivery still unclaimed remains available for same-key retry.

The preview attempt has separate preparation (`pending`, `completed`, `failed`), review (`pending`, `processing`, `completed`, `failed`), and delivery (`not_started`, `claimed`, `accepted`, `failed`, `uncertain`) states. It is separate from the finalized campaign review and does not change campaign approval status, approval progress, or approval notifications. When the gate is disabled, the existing best-effort test-send path runs with its cooldown instead of this reviewed-attempt state machine.

## Configuration and troubleshooting

See [`config/campaign-review/README.md`](../config/campaign-review/README.md), [`DEVELOPMENT.md`](DEVELOPMENT.md), and [`STAGING.md`](STAGING.md) for environment-specific setup and current defaults. The key settings are `CAMPAIGN_REVIEW_ENABLED`, `CAMPAIGN_REVIEW_TEST_ENABLED`, `CAMPAIGN_REVIEW_POLICY_FILE`, the `CAMPAIGN_REVIEW_AI_*` settings, and the `CAMPAIGN_REVIEW_OPENAI_*` provider settings. The test timeout must exceed the combined AI and SMS timeouts and remain below the server write timeout. An invalid preview timeout produces `PREVIEW_TIMEOUT_INVALID`. It blocks new preview sends while allowing stored outcomes to replay. Finalized campaign reviews continue using their configured AI reviewer.

`CAMPAIGN_REVIEW_ENABLED` controls finalized review and automatic approval. With only `CAMPAIGN_REVIEW_TEST_ENABLED` enabled, test sends use preview review and finalized campaigns wait for manual approval without creating a regular review row.

Useful diagnosis order:

1. Confirm which path ran: finalized campaign review or a separate test-send preview attempt.
2. Inspect the final result **and** completeness, explanation, individual criterion statuses, stage errors, and policy version. `not_evaluated` can mean the AI stage was skipped because an earlier result already blocked it.
3. For unavailable rules, check policy loading, account and rendered-body facts, frozen pricing factors, and startup diagnostics. R06 requires the literal `{uid}` in a destination URL component enabled by the manifest (path or query value); an encoded placeholder or a fragment does not satisfy it.
4. For AI failures, check the configured transport, prompt, model, credentials when using live transport, timeout, and response contract. An invalid response cannot become a pass.
5. For a passing score that was not automatically approved, inspect current campaign status, approval progress, changed input or cost, transaction errors, and whether an administrator resolved it concurrently.
6. For a test send, inspect preparation, review and delivery states and reuse the original key when checking an attempt. Do not assume an uncertain provider outcome is safe to resend.

The underlying audit tables are introduced by migrations [`0184`](../migrations/0184_create_campaign_reviews.sql) and [`0185`](../migrations/0185_extend_campaign_review_audit.sql); the latter includes preview attempts and notification records. The review stages and preview state transitions are exercised in [`campaign_review_flow_test.go`](../business_flow/campaign_review_flow_test.go), [`campaign_review_approval_test.go`](../business_flow/campaign_review_approval_test.go), and [`campaign_test_send_preview_test.go`](../business_flow/campaign_test_send_preview_test.go).
