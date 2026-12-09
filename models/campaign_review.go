package models

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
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

// CampaignReviewInput is the frozen set of campaign facts a review stage is
// allowed to inspect. Persisting the same value later lets an automatic
// approval verify that the campaign it reviewed is still the campaign it is
// being asked to approve.
type CampaignReviewInput struct {
	CampaignID      uint          `json:"campaign_id"`
	CampaignUUID    string        `json:"campaign_uuid"`
	CustomerID      uint          `json:"customer_id"`
	BundleID        *uint         `json:"bundle_id,omitempty"`
	Platform        string        `json:"platform"`
	Phase           CampaignPhase `json:"phase"`
	TargetingMethod string        `json:"targeting_method"`
	Title           string        `json:"title"`
	Content         string        `json:"content"`
	AdLink          *string       `json:"ad_link,omitempty"`
	Level1          *string       `json:"level1,omitempty"`
	Level2s         []string      `json:"level2s,omitempty"`
	Level3s         []string      `json:"level3s,omitempty"`
	Tags            []string      `json:"tags,omitempty"`
	ScheduleAt      *time.Time    `json:"schedule_at,omitempty"`
	NumAudience     *uint64       `json:"num_audience,omitempty"`
	Budget          *uint64       `json:"budget,omitempty"`
	TotalCost       uint64        `json:"total_cost"`
	AccountType     string        `json:"account_type,omitempty"`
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
	Decision            ReviewDecision                   `json:"decision"`
	Classification      string                           `json:"classification"`
	SuspiciousnessScore *float64                         `json:"suspiciousness_score,omitempty"`
	RuleContributions   []CampaignReviewRuleContribution `json:"rule_contributions,omitempty"`
	Explanation         string                           `json:"explanation,omitempty"`
	PolicyVersion       *string                          `json:"policy_version,omitempty"`
	Error               *CampaignReviewStageError        `json:"error,omitempty"`
}

// CampaignReviewAIResult is the outcome of the AI review stage. Provider
// bookkeeping fields are kept for auditing the decision without retaining the
// raw provider body.
type CampaignReviewAIResult struct {
	Decision            ReviewDecision            `json:"decision"`
	Classification      string                    `json:"classification"`
	SuspiciousnessScore *float64                  `json:"suspiciousness_score,omitempty"`
	Explanation         string                    `json:"explanation,omitempty"`
	PolicyVersion       *string                   `json:"policy_version,omitempty"`
	ModelName           string                    `json:"model_name,omitempty"`
	ProviderResponseID  *string                   `json:"provider_response_id,omitempty"`
	Error               *CampaignReviewStageError `json:"error,omitempty"`
}
