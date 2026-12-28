package models

import (
	"crypto/sha256"
	"database/sql/driver"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
)

// Review lifecycle errors are typed so a caller can tell an outcome it lost a
// race for (the row already reached a terminal state) apart from a programming
// error and from a stage that simply did not pass.
var (
	// ErrCampaignReviewClosed reports that the review already reached a
	// terminal outcome. A closed review is never rewritten: a new evaluation
	// needs a deliberate decision, not a silent overwrite.
	ErrCampaignReviewClosed = errors.New("campaign review is already closed")
	// ErrCampaignReviewIdentityMismatch reports that the supplied inputs
	// belong to a different campaign than the review row.
	ErrCampaignReviewIdentityMismatch = errors.New("campaign review input belongs to another campaign")
)

// ReviewDecision is the typed outcome of a single campaign review stage. A
// boolean would collapse "the reviewer decided it is fine" and "the reviewer
// could not run" into the same value, so every stage reports exactly one of
// the three states below. Only ReviewPass explicitly allows a campaign to
// continue automatically; unconfigured and suspicious outcomes go to manual
// review.
type ReviewDecision string

const (
	ReviewPass         ReviewDecision = "pass"
	ReviewSuspicious   ReviewDecision = "suspicious"
	ReviewUnconfigured ReviewDecision = "unconfigured"
)

// CampaignReviewStage identifies which review stage produced a result.
type CampaignReviewStage string

const (
	CampaignReviewStageAlgorithmic CampaignReviewStage = "algorithmic"
	CampaignReviewStageAI          CampaignReviewStage = "ai"
)

// Campaign review classifications are the values reported to administrators.
// They deliberately cover the absence of any rules: a campaign is never
// labelled suspicious (or cleared) by a stage that did not run.
const (
	CampaignReviewClassificationSuspicious    = "ratingSystem_suspicious"
	CampaignReviewClassificationNotSuspicious = "ratingSystem_not_suspicious"
	CampaignReviewClassificationUnclassified  = "unclassified"
)

// Campaign review final results are the authoritative outcomes computed by
// code after every applicable rule has been scored. They are deliberately
// separate from delivery-approval progress: a review can be approved while an
// automatic approval is still gated.
const (
	CampaignReviewFinalResultApproved   = "approved"
	CampaignReviewFinalResultSuspicious = "suspicious"
)

// ValidCampaignReviewFinalResult reports whether value is a persisted final
// result accepted by the database constraint.
func ValidCampaignReviewFinalResult(value string) bool {
	return value == CampaignReviewFinalResultApproved || value == CampaignReviewFinalResultSuspicious
}

// String returns the string representation of the decision.
func (d ReviewDecision) String() string {
	return string(d)
}

// Valid reports whether the decision is one of the known review decisions.
func (d ReviewDecision) Valid() bool {
	switch d {
	case ReviewPass, ReviewSuspicious, ReviewUnconfigured:
		return true
	default:
		return false
	}
}

// Passed reports whether the stage explicitly cleared the campaign. An
// unconfigured stage has not passed: both stages must pass before an
// automatic approval.
func (d ReviewDecision) Passed() bool {
	return d == ReviewPass
}

// Classification maps a decision to the externally reported classification.
func (d ReviewDecision) Classification() string {
	switch d {
	case ReviewSuspicious:
		return CampaignReviewClassificationSuspicious
	case ReviewPass:
		return CampaignReviewClassificationNotSuspicious
	default:
		return CampaignReviewClassificationUnclassified
	}
}

// String returns the string representation of the stage.
func (s CampaignReviewStage) String() string {
	return string(s)
}

// Valid reports whether the stage is one of the known review stages.
func (s CampaignReviewStage) Valid() bool {
	switch s {
	case CampaignReviewStageAlgorithmic, CampaignReviewStageAI:
		return true
	default:
		return false
	}
}

// CampaignReviewStageError records why a stage could not produce a decision.
// It is intentionally separate from a suspicious decision: a provider outage,
// a missing policy, or a transport failure must never be persisted or
// presented as an accusation against the campaign.
type CampaignReviewStageError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Error implements the error interface so a stage error can be returned as a
// runtime error without losing its structured code.
func (e *CampaignReviewStageError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// CampaignReviewUnknownText marks a recipient-specific segment in a partially known body.
const CampaignReviewUnknownText = "\ufff0"

// CampaignReviewInput is the frozen set of campaign facts a review stage is
// allowed to inspect. Persisting the same value later lets an automatic
// approval verify that the campaign it reviewed is still the campaign it is
// being asked to approve.
type CampaignReviewInput struct {
	DestinationPolicyBrands []string                   `json:"destination_policy_brands,omitempty"`
	PreparationDiagnostics  []CampaignReviewStageError `json:"preparation_diagnostics,omitempty"`
	ReviewType              string                     `json:"review_type,omitempty"`
	AccountUUID             string                     `json:"account_uuid,omitempty"`
	PartialRenderedBody     *string                    `json:"partial_rendered_body,omitempty"`
	RenderedBody            *string                    `json:"rendered_body,omitempty"`
	DestinationTemplate     *string                    `json:"destination_template,omitempty"`
	ShortenerHost           *string                    `json:"shortener_host,omitempty"`
	LinePriceFactor         *float64                   `json:"line_price_factor,omitempty"`
	SegmentFactor           *float64                   `json:"segment_factor,omitempty"`
	PartCount               *int                       `json:"part_count,omitempty"`
	PolicyVersion           string                     `json:"policy_version,omitempty"`
	CampaignID              uint                       `json:"campaign_id"`
	CampaignUUID            string                     `json:"campaign_uuid"`
	CustomerID              uint                       `json:"customer_id"`
	BundleID                *uint                      `json:"bundle_id,omitempty"`
	Platform                string                     `json:"platform"`
	Phase                   CampaignPhase              `json:"phase"`
	TargetingMethod         string                     `json:"targeting_method"`
	Title                   string                     `json:"title"`
	Content                 string                     `json:"content"`
	AdLink                  *string                    `json:"ad_link,omitempty"`
	Level1                  *string                    `json:"level1,omitempty"`
	Level2s                 []string                   `json:"level2s,omitempty"`
	Level3s                 []string                   `json:"level3s,omitempty"`
	Tags                    []string                   `json:"tags,omitempty"`
	ScheduleAt              *time.Time                 `json:"schedule_at,omitempty"`
	NumAudience             *uint64                    `json:"num_audience,omitempty"`
	Budget                  *uint64                    `json:"budget,omitempty"`
	TotalCost               uint64                     `json:"total_cost"`
	AccountType             string                     `json:"account_type,omitempty"`
}

// CampaignReviewCriterion records one rule outcome without treating missing
// data as a match or assigning points to unavailable criteria.
type CampaignReviewCriterion struct {
	Code        string `json:"code"`
	Source      string `json:"source"`
	Status      string `json:"status"`
	Description string `json:"description"`
	Evidence    string `json:"evidence,omitempty"`
	Points      int    `json:"points"`
}

// CampaignReviewFinalOutcome is the code-owned aggregation of every evaluated
// criterion. The final result is never inferred from one stage alone: S03/S04
// can make a campaign suspicious even when both stage decisions passed.
type CampaignReviewFinalOutcome struct {
	Result      string                    `json:"result"`
	Explanation string                    `json:"explanation,omitempty"`
	TotalPoints int                       `json:"total_points"`
	Complete    bool                      `json:"score_complete"`
	Criteria    []CampaignReviewCriterion `json:"criteria"`
}

// Hash returns a stable SHA-256 fingerprint of the reviewed inputs. Callers
// persist it so a later approval can detect that the campaign changed after
// the review started. Scheduled times are normalized to UTC so the same
// instant hashes identically regardless of the location it was read in.
func (i CampaignReviewInput) Hash() (string, error) {
	normalized := i
	if i.ScheduleAt != nil {
		utc := i.ScheduleAt.UTC()
		normalized.ScheduleAt = &utc
	}
	encoded, err := json.Marshal(normalized)
	if err != nil {
		return "", fmt.Errorf("campaign review input hash: %w", err)
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

// MatchesCampaign reports whether the review snapshot still describes the
// mutable campaign facts. The approval transaction runs this check while it
// holds the campaign row lock, so an edit made between the final eligibility
// check and the approval cannot be approved from stale inputs. Snapshot-only
// facts such as pricing factors are not part of this comparison because they
// cannot change after finalization; callers retain them from the frozen input.
func (i CampaignReviewInput) MatchesCampaign(campaign *Campaign) bool {
	if campaign == nil {
		return false
	}
	if i.CampaignID != campaign.ID ||
		i.CampaignUUID != campaign.UUID.String() ||
		i.CustomerID != campaign.CustomerID ||
		i.Platform != campaign.Spec.Platform ||
		i.Phase != campaign.Phase ||
		i.TargetingMethod != campaign.Spec.EffectiveAudienceTargetingMethod() ||
		i.Title != campaignReviewInputText(campaign.Spec.Title) ||
		i.Content != campaignReviewInputText(campaign.Spec.Content) {
		return false
	}
	if !campaignReviewUintPointerEqual(i.BundleID, campaign.BundleID) ||
		!campaignReviewStringPointerEqual(i.AdLink, campaign.Spec.AdLink) ||
		!campaignReviewStringPointerEqual(i.Level1, campaign.Spec.Level1) ||
		!slices.Equal(i.Level2s, campaign.Spec.Level2s) ||
		!slices.Equal(i.Level3s, campaign.Spec.Level3s) ||
		!slices.Equal(i.Tags, campaign.Spec.Tags) ||
		!campaignReviewUint64PointerEqual(i.NumAudience, campaign.NumAudience) ||
		!campaignReviewUint64PointerEqual(i.Budget, campaign.Spec.Budget) {
		return false
	}
	switch {
	case i.ScheduleAt == nil && campaign.Spec.ScheduleAt == nil:
		return true
	case i.ScheduleAt == nil || campaign.Spec.ScheduleAt == nil:
		return false
	default:
		return i.ScheduleAt.Equal(*campaign.Spec.ScheduleAt)
	}
}

func campaignReviewInputText(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func campaignReviewStringPointerEqual(left, right *string) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

func campaignReviewUintPointerEqual(left, right *uint) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

func campaignReviewUint64PointerEqual(left, right *uint64) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

// CampaignReviewRuleContribution explains how a single rule affected the
// algorithmic decision. RuleVersion stays optional until real rules exist.
type CampaignReviewRuleContribution struct {
	RuleCode    string         `json:"rule_code"`
	RuleVersion *string        `json:"rule_version,omitempty"`
	Decision    ReviewDecision `json:"decision"`
	ScoreDelta  *float64       `json:"score_delta,omitempty"`
	Explanation string         `json:"explanation,omitempty"`
}

// CampaignReviewAlgorithmicResult is the outcome of the rule-based scoring
// stage. SuspiciousnessScore is nil whenever the rules did not compute one, so
// a missing score is never mistaken for a low score.
type CampaignReviewAlgorithmicResult struct {
	Criteria              []CampaignReviewCriterion        `json:"criteria,omitempty"`
	Points                int                              `json:"points"`
	DeterministicComplete bool                             `json:"deterministic_complete"`
	AIEligible            bool                             `json:"ai_eligible"`
	Diagnostics           []CampaignReviewStageError       `json:"diagnostics,omitempty"`
	Decision              ReviewDecision                   `json:"decision"`
	Classification        string                           `json:"classification"`
	SuspiciousnessScore   *float64                         `json:"suspiciousness_score,omitempty"`
	RuleContributions     []CampaignReviewRuleContribution `json:"rule_contributions,omitempty"`
	Explanation           string                           `json:"explanation,omitempty"`
	Error                 *CampaignReviewStageError        `json:"error,omitempty"`
}

// CampaignReviewAIFindings contains validated model observations, not scores.
type CampaignReviewAIFindings struct {
	ContractVersion string                      `json:"contract_version"`
	Detections      []CampaignReviewAIDetection `json:"detections"`
	Brands          CampaignReviewAIBrands      `json:"brands"`
	Explanation     string                      `json:"explanation"`
}
type CampaignReviewAIDetection struct {
	Code     string `json:"code"`
	Matched  bool   `json:"matched"`
	Evidence string `json:"evidence"`
}
type CampaignReviewAIBrands struct {
	Mentioned           []string `json:"mentioned"`
	DestinationBrands   []string `json:"destination_brands"`
	RelationshipUnknown bool     `json:"relationship_unknown"`
}

// CampaignReviewAIResult is the outcome of the AI review stage. Provider
// bookkeeping fields are kept for auditing the decision without retaining the
// raw provider body.
type CampaignReviewAIResult struct {
	Findings            *CampaignReviewAIFindings `json:"findings,omitempty"`
	Decision            ReviewDecision            `json:"decision"`
	Classification      string                    `json:"classification"`
	SuspiciousnessScore *float64                  `json:"suspiciousness_score,omitempty"`
	Explanation         string                    `json:"explanation,omitempty"`
	ModelName           string                    `json:"model_name,omitempty"`
	ProviderResponseID  *string                   `json:"provider_response_id,omitempty"`
	Error               *CampaignReviewStageError `json:"error,omitempty"`
}

// CampaignReviewApprovalProgress is the durable state of the separate
// automatic-approval step. It is intentionally independent of Progress: a
// review can be approved while the campaign approval transaction is still
// running, and a failed approval must hand the campaign back to an
// administrator without rewriting the review result.
type CampaignReviewApprovalProgress string

const (
	CampaignReviewApprovalInProgress CampaignReviewApprovalProgress = "in_progress"
	CampaignReviewApprovalApproved   CampaignReviewApprovalProgress = "approved"
	CampaignReviewApprovalFailed     CampaignReviewApprovalProgress = "failed"
)

// String returns the string representation of the approval progress.
func (p CampaignReviewApprovalProgress) String() string {
	return string(p)
}

// Valid reports whether the value is a persisted approval state.
func (p CampaignReviewApprovalProgress) Valid() bool {
	switch p {
	case CampaignReviewApprovalInProgress, CampaignReviewApprovalApproved, CampaignReviewApprovalFailed:
		return true
	default:
		return false
	}
}

// Scan implements sql.Scanner so persisted approval states load into the typed
// value.
func (p *CampaignReviewApprovalProgress) Scan(value any) error {
	if value == nil {
		*p = ""
		return nil
	}
	switch v := value.(type) {
	case string:
		*p = CampaignReviewApprovalProgress(v)
	case []byte:
		*p = CampaignReviewApprovalProgress(string(v))
	default:
		return fmt.Errorf("cannot scan %T into CampaignReviewApprovalProgress", value)
	}
	return nil
}

// Value implements driver.Valuer so an unknown state is rejected before it can
// reach the database.
func (p CampaignReviewApprovalProgress) Value() (driver.Value, error) {
	if !p.Valid() {
		return nil, fmt.Errorf("invalid CampaignReviewApprovalProgress: %s", p)
	}
	return string(p), nil
}

// CampaignReviewProgress is the lifecycle of the single persisted review row.
// An evaluation starts as processing; a stage that does not explicitly pass
// moves the row to manual_review; both stages passing leads to approved. A
// campaign resolved by an administrator outside the automatic path marks its
// unfinished review superseded instead of overwriting the outcome.
type CampaignReviewProgress string

const (
	CampaignReviewProgressProcessing   CampaignReviewProgress = "processing"
	CampaignReviewProgressManualReview CampaignReviewProgress = "manual_review"
	CampaignReviewProgressApproved     CampaignReviewProgress = "approved"
	CampaignReviewProgressSuperseded   CampaignReviewProgress = "superseded"
)

// String returns the string representation of the review progress.
func (p CampaignReviewProgress) String() string {
	return string(p)
}

// Valid reports whether the progress is one of the persisted states.
func (p CampaignReviewProgress) Valid() bool {
	switch p {
	case CampaignReviewProgressProcessing, CampaignReviewProgressManualReview,
		CampaignReviewProgressApproved, CampaignReviewProgressSuperseded:
		return true
	default:
		return false
	}
}

// Terminal reports whether the review can no longer advance automatically.
// Both resolved outcomes are final for this review row; a new evaluation
// requires a deliberate new decision by an administrator, not a silent
// overwrite of the recorded outcome.
func (p CampaignReviewProgress) Terminal() bool {
	return p == CampaignReviewProgressApproved || p == CampaignReviewProgressSuperseded
}

// Scan implements sql.Scanner so persisted states load into the typed value.
func (p *CampaignReviewProgress) Scan(value any) error {
	if value == nil {
		*p = ""
		return nil
	}
	switch v := value.(type) {
	case string:
		*p = CampaignReviewProgress(v)
	case []byte:
		*p = CampaignReviewProgress(string(v))
	default:
		return fmt.Errorf("cannot scan %T into CampaignReviewProgress", value)
	}
	return nil
}

// Value implements driver.Valuer so an unknown state is rejected before the
// database CHECK constraint has to reject it.
func (p CampaignReviewProgress) Value() (driver.Value, error) {
	if !p.Valid() {
		return nil, fmt.Errorf("invalid CampaignReviewProgress: %s", p)
	}
	return string(p), nil
}

// CampaignReview is the single review row for a campaign. The unique
// campaign_id is the concurrency guard: a repeated finalization finds the
// existing row instead of starting a second evaluation. The row stores only the
// latest outcome of each stage, not an attempt history, and never stores the
// raw provider response body.
type CampaignReview struct {
	ID         uint64                 `gorm:"column:id;primaryKey;autoIncrement"                       json:"id"`
	CampaignID uint                   `gorm:"column:campaign_id;not null;uniqueIndex:uk_campaign_reviews_campaign_id" json:"campaign_id"`
	Progress   CampaignReviewProgress `gorm:"column:progress;type:varchar(32);not null;default:processing;index:idx_campaign_reviews_progress_updated_at,priority:1" json:"progress"`
	// CurrentStage is set while a stage is running and cleared when the review
	// reaches a durable outcome.
	CurrentStage *CampaignReviewStage `gorm:"column:current_stage;type:varchar(32)" json:"current_stage,omitempty"`
	// InputSnapshot freezes the reviewed campaign facts. InputHash is the
	// SHA-256 of that snapshot and is checked again before any automatic
	// approval, so a campaign edited after the review started is never
	// approved from stale inputs.
	InputSnapshot    json.RawMessage                 `gorm:"column:input_snapshot;type:jsonb;not null;default:'{}'" json:"input_snapshot"`
	InputHash        string                          `gorm:"column:input_hash;type:char(64);not null"                     json:"input_hash"`
	FinalResult      *string                         `gorm:"column:final_result;type:varchar(32)" json:"final_result,omitempty"`
	FinalExplanation *string                         `gorm:"column:final_explanation;type:text" json:"final_explanation,omitempty"`
	TotalPoints      *int                            `gorm:"column:total_points" json:"total_points,omitempty"`
	ScoreComplete    *bool                           `gorm:"column:score_complete" json:"score_complete,omitempty"`
	Criteria         json.RawMessage                 `gorm:"column:criteria;type:jsonb" json:"criteria,omitempty"`
	ApprovalProgress *CampaignReviewApprovalProgress `gorm:"column:approval_progress;type:varchar(32)" json:"approval_progress,omitempty"`

	AlgorithmicDecision          *ReviewDecision `gorm:"column:algorithmic_decision;type:varchar(32)"    json:"algorithmic_decision,omitempty"`
	AlgorithmicScore             *float64        `gorm:"column:algorithmic_score;type:double precision"   json:"algorithmic_score,omitempty"`
	AlgorithmicExplanation       *string         `gorm:"column:algorithmic_explanation;type:text"        json:"algorithmic_explanation,omitempty"`
	AlgorithmicErrorCode         *string         `gorm:"column:algorithmic_error_code;type:text"         json:"algorithmic_error_code,omitempty"`
	AlgorithmicErrorMessage      *string         `gorm:"column:algorithmic_error_message;type:text"      json:"algorithmic_error_message,omitempty"`
	AlgorithmicRuleContributions json.RawMessage `gorm:"column:algorithmic_rule_contributions;type:jsonb" json:"algorithmic_rule_contributions,omitempty"`
	AlgorithmicEvaluatedAt       *time.Time      `gorm:"column:algorithmic_evaluated_at"                  json:"algorithmic_evaluated_at,omitempty"`

	AIDecision         *ReviewDecision `gorm:"column:ai_decision;type:varchar(32)"      json:"ai_decision,omitempty"`
	AIScore            *float64        `gorm:"column:ai_score;type:double precision"     json:"ai_score,omitempty"`
	AIExplanation      *string         `gorm:"column:ai_explanation;type:text"           json:"ai_explanation,omitempty"`
	AIErrorCode        *string         `gorm:"column:ai_error_code;type:text"            json:"ai_error_code,omitempty"`
	AIErrorMessage     *string         `gorm:"column:ai_error_message;type:text"         json:"ai_error_message,omitempty"`
	AIModelName        *string         `gorm:"column:ai_model_name;type:text"            json:"ai_model_name,omitempty"`
	AIProviderResponse *string         `gorm:"column:ai_provider_response_id;type:text"  json:"ai_provider_response_id,omitempty"`
	AIEvaluatedAt      *time.Time      `gorm:"column:ai_evaluated_at"                    json:"ai_evaluated_at,omitempty"`

	CompletedAt *time.Time `gorm:"column:completed_at" json:"completed_at,omitempty"`
	CreatedAt   time.Time  `gorm:"column:created_at;not null;default:CURRENT_TIMESTAMP" json:"created_at"`
	UpdatedAt   time.Time  `gorm:"column:updated_at;not null;default:CURRENT_TIMESTAMP;index:idx_campaign_reviews_progress_updated_at,priority:2" json:"updated_at"`
}

// TableName returns the table name for the model.
func (CampaignReview) TableName() string {
	return "campaign_reviews"
}

// Classification derives the externally reported classification from the
// authoritative final result, falling back to the stage decisions for legacy
// rows written before final-result aggregation existed.
func (r CampaignReview) Classification() string {
	return ClassifyCampaignReviewFinalResult(r.FinalResult, r.AlgorithmicDecision, r.AIDecision)
}

// CampaignReviewSummary is the projection used when a page of campaigns is
// listed. It exposes only the columns admin filters and badges need, so a list
// request never loads explanations, snapshots, or rule details.
type CampaignReviewSummary struct {
	CampaignID          uint                            `gorm:"column:campaign_id"          json:"campaign_id"`
	Progress            CampaignReviewProgress          `gorm:"column:progress"             json:"progress"`
	ApprovalProgress    *CampaignReviewApprovalProgress `gorm:"column:approval_progress" json:"approval_progress,omitempty"`
	FinalResult         *string                         `gorm:"column:final_result"         json:"final_result,omitempty"`
	TotalPoints         *int                            `gorm:"column:total_points"          json:"total_points,omitempty"`
	ScoreComplete       *bool                           `gorm:"column:score_complete"        json:"score_complete,omitempty"`
	AlgorithmicDecision *ReviewDecision                 `gorm:"column:algorithmic_decision" json:"algorithmic_decision,omitempty"`
	AIDecision          *ReviewDecision                 `gorm:"column:ai_decision"          json:"ai_decision,omitempty"`
	UpdatedAt           time.Time                       `gorm:"column:updated_at"           json:"updated_at"`
}

// Classification derives the reported classification for the summary.
func (s CampaignReviewSummary) Classification() string {
	return ClassifyCampaignReviewFinalResult(s.FinalResult, s.AlgorithmicDecision, s.AIDecision)
}

// ClassifyCampaignReviewFinalResult prefers the authoritative final result and
// falls back to the stage decisions for legacy rows. A malformed non-null final
// result stays unclassified instead of silently falling back to a stage that
// may no longer be authoritative.
func ClassifyCampaignReviewFinalResult(finalResult *string, algorithmic, ai *ReviewDecision) string {
	if finalResult != nil {
		switch *finalResult {
		case CampaignReviewFinalResultApproved:
			return CampaignReviewClassificationNotSuspicious
		case CampaignReviewFinalResultSuspicious:
			return CampaignReviewClassificationSuspicious
		default:
			return CampaignReviewClassificationUnclassified
		}
	}
	return ClassifyCampaignReview(algorithmic, ai)
}

// ClassifyCampaignReview combines the decisions of both stages. A suspicious
// decision always wins; "not suspicious" requires both stages to explicitly
// pass; any missing or unconfigured stage stays unclassified. The absence of a
// review row is a separate state ("missing") owned by callers, never reported
// here as unclassified.
func ClassifyCampaignReview(algorithmic, ai *ReviewDecision) string {
	if (algorithmic != nil && *algorithmic == ReviewSuspicious) ||
		(ai != nil && *ai == ReviewSuspicious) {
		return CampaignReviewClassificationSuspicious
	}
	if algorithmic != nil && algorithmic.Passed() && ai != nil && ai.Passed() {
		return CampaignReviewClassificationNotSuspicious
	}
	return CampaignReviewClassificationUnclassified
}

// NewCampaignReview freezes the reviewed input into a new review row. Callers
// persist the row before running any stage, so a crash leaves a resumable
// record instead of losing which inputs were reviewed.
func NewCampaignReview(input CampaignReviewInput, at time.Time) (*CampaignReview, error) {
	hash, err := input.Hash()
	if err != nil {
		return nil, err
	}
	snapshot, err := json.Marshal(input)
	if err != nil {
		return nil, fmt.Errorf("campaign review input snapshot: %w", err)
	}
	stage := CampaignReviewStageAlgorithmic
	createdAt := at.UTC()
	return &CampaignReview{
		CampaignID:    input.CampaignID,
		Progress:      CampaignReviewProgressProcessing,
		CurrentStage:  &stage,
		InputSnapshot: snapshot,
		InputHash:     hash,
		CreatedAt:     createdAt,
		UpdatedAt:     createdAt,
	}, nil
}

// RecordAlgorithmicResult copies the rule-based stage outcome into the row.
// Errors are stored separately from the decision, and a nil score stays NULL so
// "no score computed" cannot be read as a low suspicion score.
func (r *CampaignReview) RecordAlgorithmicResult(result CampaignReviewAlgorithmicResult, at time.Time) error {
	if !result.Decision.Valid() {
		return fmt.Errorf("invalid campaign review algorithmic decision %q", result.Decision)
	}
	decision := result.Decision
	r.AlgorithmicDecision = &decision
	r.AlgorithmicScore = cloneFloat64(result.SuspiciousnessScore)
	r.AlgorithmicExplanation = nilIfEmpty(result.Explanation)
	r.AlgorithmicErrorCode = nil
	r.AlgorithmicErrorMessage = nil
	if result.Error != nil {
		r.AlgorithmicErrorCode = nilIfEmpty(result.Error.Code)
		r.AlgorithmicErrorMessage = nilIfEmpty(result.Error.Message)
	}
	r.AlgorithmicRuleContributions = nil
	if len(result.RuleContributions) > 0 {
		encoded, err := json.Marshal(result.RuleContributions)
		if err != nil {
			return fmt.Errorf("campaign review rule contributions: %w", err)
		}
		r.AlgorithmicRuleContributions = encoded
	}
	evaluatedAt := at.UTC()
	r.AlgorithmicEvaluatedAt = &evaluatedAt
	return nil
}

// RecordAIResult copies the AI stage outcome into the row. Provider bookkeeping
// is limited to the model name and response identifier.
func (r *CampaignReview) RecordAIResult(result CampaignReviewAIResult, at time.Time) error {
	if !result.Decision.Valid() {
		return fmt.Errorf("invalid campaign review AI decision %q", result.Decision)
	}
	decision := result.Decision
	r.AIDecision = &decision
	r.AIScore = cloneFloat64(result.SuspiciousnessScore)
	r.AIExplanation = nilIfEmpty(result.Explanation)
	r.AIModelName = nilIfEmpty(result.ModelName)
	r.AIProviderResponse = cloneString(result.ProviderResponseID)
	r.AIErrorCode = nil
	r.AIErrorMessage = nil
	if result.Error != nil {
		r.AIErrorCode = nilIfEmpty(result.Error.Code)
		r.AIErrorMessage = nilIfEmpty(result.Error.Message)
	}
	evaluatedAt := at.UTC()
	r.AIEvaluatedAt = &evaluatedAt
	return nil
}

// RecordFinalResult copies the authoritative aggregation into the row. The
// final result, points, completeness and criteria are written together so an
// administrator never sees a decision without the evidence that produced it.
func (r *CampaignReview) RecordFinalResult(outcome CampaignReviewFinalOutcome, at time.Time) error {
	if r == nil {
		return errors.New("campaign review is nil")
	}
	if !ValidCampaignReviewFinalResult(outcome.Result) {
		return fmt.Errorf("invalid campaign review final result %q", outcome.Result)
	}
	if outcome.TotalPoints < 0 {
		return fmt.Errorf("campaign review total points cannot be negative: %d", outcome.TotalPoints)
	}
	result := outcome.Result
	complete := outcome.Complete
	totalPoints := outcome.TotalPoints
	r.FinalResult = &result
	r.FinalExplanation = nilIfEmpty(outcome.Explanation)
	r.TotalPoints = &totalPoints
	r.ScoreComplete = &complete
	r.Criteria = nil
	if len(outcome.Criteria) > 0 {
		encoded, err := json.Marshal(outcome.Criteria)
		if err != nil {
			return fmt.Errorf("campaign review criteria: %w", err)
		}
		r.Criteria = encoded
	}
	// Aggregation happens after every stage finished, so no stage is running.
	r.CurrentStage = nil
	r.UpdatedAt = at.UTC()
	return nil
}

// MarkStageRunning records which stage is executing. The row keeps the
// processing progress until a stage fails or both stages pass, so a crash in the
// middle of the pipeline leaves a resumable record instead of a decision nobody
// made.
func (r *CampaignReview) MarkStageRunning(stage CampaignReviewStage, at time.Time) error {
	if r == nil {
		return errors.New("campaign review is nil")
	}
	if !stage.Valid() {
		return fmt.Errorf("invalid campaign review stage %q", stage)
	}
	if r.Progress.Terminal() {
		return fmt.Errorf("%w: progress %s", ErrCampaignReviewClosed, r.Progress)
	}
	running := stage
	r.CurrentStage = &running
	r.Progress = CampaignReviewProgressProcessing
	r.UpdatedAt = at.UTC()
	return nil
}

// RequireManualReview ends the pipeline without approving the campaign. Every
// stage that does not explicitly pass lands here, so an unconfigured, failing,
// or suspicious stage can never be read as an approval.
func (r *CampaignReview) RequireManualReview(at time.Time) error {
	return r.complete(CampaignReviewProgressManualReview, at)
}

// MarkApprovalInProgress records the durable claim that owns the single
// automatic-approval attempt. The repository claims this state atomically; this
// method only mirrors the claim in memory so a later failure can be recorded
// without losing which attempt owned the approval.
func (r *CampaignReview) MarkApprovalInProgress(at time.Time) error {
	if r == nil {
		return errors.New("campaign review is nil")
	}
	if r.Progress.Terminal() {
		return fmt.Errorf("%w: progress %s", ErrCampaignReviewClosed, r.Progress)
	}
	if r.Progress != CampaignReviewProgressProcessing {
		return fmt.Errorf("campaign review approval requires a processing review, got %s", r.Progress)
	}
	if r.ApprovalProgress != nil && *r.ApprovalProgress != CampaignReviewApprovalInProgress {
		return fmt.Errorf("campaign review approval already recorded as %s", *r.ApprovalProgress)
	}
	progress := CampaignReviewApprovalInProgress
	r.ApprovalProgress = &progress
	r.UpdatedAt = at.UTC()
	return nil
}

// MarkApprovalFailed records that the guarded approval path failed and returns
// the review to manual review. The review result stays intact: an approval
// failure is not a new review outcome.
func (r *CampaignReview) MarkApprovalFailed(at time.Time) error {
	if r == nil {
		return errors.New("campaign review is nil")
	}
	if r.Progress.Terminal() {
		return fmt.Errorf("%w: progress %s", ErrCampaignReviewClosed, r.Progress)
	}
	progress := CampaignReviewApprovalFailed
	r.ApprovalProgress = &progress
	return r.complete(CampaignReviewProgressManualReview, at)
}

// MarkApproved records an automatic approval. Callers must first run the shared
// gate (ApprovalEligible) against freshly read inputs; the row itself only
// records the outcome and never decides eligibility.
func (r *CampaignReview) MarkApproved(at time.Time) error {
	if err := r.complete(CampaignReviewProgressApproved, at); err != nil {
		return err
	}
	progress := CampaignReviewApprovalApproved
	r.ApprovalProgress = &progress
	return nil
}

// MarkSuperseded records that an administrator resolved the campaign outside
// the automatic path while this review was still open. An already approved
// review is never overwritten.
func (r *CampaignReview) MarkSuperseded(at time.Time) error {
	if r == nil {
		return errors.New("campaign review is nil")
	}
	if r.Progress == CampaignReviewProgressSuperseded {
		return nil
	}
	if err := r.complete(CampaignReviewProgressSuperseded, at); err != nil {
		return err
	}
	if r.ApprovalProgress != nil && *r.ApprovalProgress == CampaignReviewApprovalInProgress {
		r.ApprovalProgress = nil
	}
	return nil
}

func (r *CampaignReview) complete(progress CampaignReviewProgress, at time.Time) error {
	if r == nil {
		return errors.New("campaign review is nil")
	}
	if !progress.Valid() {
		return fmt.Errorf("invalid campaign review progress %q", progress)
	}
	if r.Progress.Terminal() {
		return fmt.Errorf("%w: progress %s", ErrCampaignReviewClosed, r.Progress)
	}
	r.Progress = progress
	r.CurrentStage = nil
	completedAt := at.UTC()
	r.CompletedAt = &completedAt
	r.UpdatedAt = completedAt
	return nil
}

// ApprovalEligible is the shared auto-approval gate. It reports whether the
// recorded outcome permits an automatic approval for the supplied inputs: the
// review must still be running, the authoritative final result must be approved
// with a complete score, both stages must have explicitly passed, and the input
// hash must match the frozen snapshot, so a campaign edited while the stages
// were running is never approved from stale facts. A review that is simply not
// eligible is a normal outcome and reports no error; only a closed row or
// inputs from another campaign report one.
func (r CampaignReview) ApprovalEligible(input CampaignReviewInput) (bool, error) {
	if r.Progress.Terminal() {
		return false, fmt.Errorf("%w: progress %s", ErrCampaignReviewClosed, r.Progress)
	}
	if r.Progress != CampaignReviewProgressProcessing {
		// A review already handed to an administrator stays with them: the
		// pipeline never upgrades manual review into an automatic approval.
		return false, nil
	}
	if input.CampaignID != r.CampaignID {
		return false, fmt.Errorf(
			"%w: review %d, input %d",
			ErrCampaignReviewIdentityMismatch,
			r.CampaignID,
			input.CampaignID,
		)
	}
	if r.FinalResult == nil || *r.FinalResult != CampaignReviewFinalResultApproved {
		return false, nil
	}
	if r.ScoreComplete == nil || !*r.ScoreComplete {
		return false, nil
	}
	if r.AlgorithmicDecision == nil || !r.AlgorithmicDecision.Passed() {
		return false, nil
	}
	if r.AIDecision == nil || !r.AIDecision.Passed() {
		return false, nil
	}
	hash, err := input.Hash()
	if err != nil {
		return false, err
	}
	if hash != r.InputHash {
		return false, nil
	}
	return true, nil
}

func nilIfEmpty(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func cloneString(value *string) *string {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func cloneFloat64(value *float64) *float64 {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

type CampaignReviewPreviewPreparationState string

const (
	CampaignReviewPreviewPreparationPending   CampaignReviewPreviewPreparationState = "pending"
	CampaignReviewPreviewPreparationCompleted CampaignReviewPreviewPreparationState = "completed"
	CampaignReviewPreviewPreparationFailed    CampaignReviewPreviewPreparationState = "failed"
)

type CampaignReviewPreviewReviewState string

const (
	CampaignReviewPreviewReviewPending    CampaignReviewPreviewReviewState = "pending"
	CampaignReviewPreviewReviewProcessing CampaignReviewPreviewReviewState = "processing"
	CampaignReviewPreviewReviewCompleted  CampaignReviewPreviewReviewState = "completed"
	CampaignReviewPreviewReviewFailed     CampaignReviewPreviewReviewState = "failed"
)

type CampaignReviewPreviewDeliveryState string

const (
	CampaignReviewPreviewDeliveryNotStarted CampaignReviewPreviewDeliveryState = "not_started"
	CampaignReviewPreviewDeliveryClaimed    CampaignReviewPreviewDeliveryState = "claimed"
	CampaignReviewPreviewDeliveryAccepted   CampaignReviewPreviewDeliveryState = "accepted"
	CampaignReviewPreviewDeliveryFailed     CampaignReviewPreviewDeliveryState = "failed"
	CampaignReviewPreviewDeliveryUncertain  CampaignReviewPreviewDeliveryState = "uncertain"
)

type CampaignReviewNotificationDeliveryState string

const (
	CampaignReviewNotificationPending   CampaignReviewNotificationDeliveryState = "pending"
	CampaignReviewNotificationAttempted CampaignReviewNotificationDeliveryState = "attempted"
	CampaignReviewNotificationAccepted  CampaignReviewNotificationDeliveryState = "accepted"
	CampaignReviewNotificationFailed    CampaignReviewNotificationDeliveryState = "failed"
	CampaignReviewNotificationUncertain CampaignReviewNotificationDeliveryState = "uncertain"
)

// CampaignReviewPreviewAttempt is an independent single-number preview review.
// A claimed send with an unknown outcome must not be automatically repeated.
type CampaignReviewPreviewAttempt struct {
	ID                 uint64                                `gorm:"primaryKey;autoIncrement"`
	CampaignID         uint                                  `gorm:"not null;index"`
	CustomerID         uint                                  `gorm:"not null;uniqueIndex:uk_campaign_review_preview_attempt_key"`
	IdempotencyKey     string                                `gorm:"not null;uniqueIndex:uk_campaign_review_preview_attempt_key"`
	InputFingerprint   string                                `gorm:"type:char(64);not null"`
	Recipient          string                                `gorm:"not null"` // normalized recipient used in the fingerprint
	InputSnapshot      json.RawMessage                       `gorm:"type:jsonb"`
	Preparation        json.RawMessage                       `gorm:"type:jsonb"`
	PreparationState   CampaignReviewPreviewPreparationState `gorm:"not null;default:pending"`
	ReviewState        CampaignReviewPreviewReviewState      `gorm:"not null;default:pending"`
	FinalResult        *string                               `gorm:"column:final_result"`
	FinalExplanation   *string                               `gorm:"column:final_explanation"`
	TotalPoints        *int                                  `gorm:"column:total_points"`
	ScoreComplete      *bool                                 `gorm:"column:score_complete"`
	Criteria           json.RawMessage                       `gorm:"type:jsonb"`
	TechnicalErrorCode *string                               `gorm:"column:technical_error_code"`
	DeliveryState      CampaignReviewPreviewDeliveryState    `gorm:"not null;default:not_started"`
	CreatedAt          time.Time                             `gorm:"not null;default:CURRENT_TIMESTAMP"`
	UpdatedAt          time.Time                             `gorm:"not null;default:CURRENT_TIMESTAMP"`
}

func (CampaignReviewPreviewAttempt) TableName() string { return "campaign_review_preview_attempts" }

// CampaignReviewNotification records a single recipient's notification claim.
type CampaignReviewNotification struct {
	ID               uint64                                  `gorm:"primaryKey;autoIncrement"`
	CampaignID       uint                                    `gorm:"not null;uniqueIndex:uk_campaign_review_notification"`
	NotificationType string                                  `gorm:"not null;uniqueIndex:uk_campaign_review_notification"`
	Recipient        string                                  `gorm:"not null;uniqueIndex:uk_campaign_review_notification"` // normalized phone number or Bale channel identity
	DeliveryState    CampaignReviewNotificationDeliveryState `gorm:"not null;default:pending"`
	ErrorCode        *string                                 `gorm:"column:error_code"`
	AttemptedAt      *time.Time                              `gorm:"column:attempted_at"`
	CreatedAt        time.Time                               `gorm:"not null;default:CURRENT_TIMESTAMP"`
	UpdatedAt        time.Time                               `gorm:"not null;default:CURRENT_TIMESTAMP"`
}

func (CampaignReviewNotification) TableName() string { return "campaign_review_notifications" }
