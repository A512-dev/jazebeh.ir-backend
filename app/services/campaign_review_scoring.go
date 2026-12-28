package services

import (
	"strings"

	"github.com/amirphl/Yamata-no-Orochi/models"
)

// Criterion sources and statuses are shared by the deterministic engine, the
// AI findings scorer and the review aggregation.
const (
	CampaignReviewCriterionSourceCode = "code"
	CampaignReviewCriterionSourceAI   = "ai"

	CampaignReviewCriterionStatusMatched       = "matched"
	CampaignReviewCriterionStatusClear         = "clear"
	CampaignReviewCriterionStatusNotApplicable = "not_applicable"
	CampaignReviewCriterionStatusUnavailable   = "unavailable"
	CampaignReviewCriterionStatusNotEvaluated  = "not_evaluated"
)

type campaignReviewAICriterionDefinition struct {
	code        string
	source      string
	description string
}

var campaignReviewAICriterionDefinitions = []campaignReviewAICriterionDefinition{
	{code: "A01", source: CampaignReviewCriterionSourceAI, description: "Message references a real person"},
	{code: "A02", source: CampaignReviewCriterionSourceAI, description: "Message contains a political reference"},
	{code: "A03", source: CampaignReviewCriterionSourceAI, description: "Message contains profanity, vulgarity or sexual content"},
	{code: "S03", source: CampaignReviewCriterionSourceCode, description: "No brand is mentioned"},
	{code: "S04", source: CampaignReviewCriterionSourceCode, description: "Destination does not relate to a mentioned brand"},
}

// CampaignReviewAICriteria returns the AI-dependent criteria in a fixed order
// with a non-scoring status. It is used when AI was skipped or unavailable so
// the audit still records every expected outcome.
func CampaignReviewAICriteria(status string) []models.CampaignReviewCriterion {
	criteria := make([]models.CampaignReviewCriterion, 0, len(campaignReviewAICriterionDefinitions))
	for _, definition := range campaignReviewAICriterionDefinitions {
		criteria = append(criteria, models.CampaignReviewCriterion{
			Code:        definition.code,
			Source:      definition.source,
			Status:      status,
			Description: definition.description,
		})
	}
	return criteria
}

// CampaignReviewFindingsScore is the code-owned score derived from validated
// AI findings. The model never supplies points: A01-A03 are immediate matches
// worth no points, while S03/S04 are assigned here.
type CampaignReviewFindingsScore struct {
	Criteria  []models.CampaignReviewCriterion
	Points    int
	Immediate bool
	Complete  bool
}

// ScoreCampaignReviewFindings assigns S03/S04 and records every A01-A03
// detection. A relationship to at least one mentioned brand avoids S04; an
// unknown or empty relationship counts as a mismatch.
func ScoreCampaignReviewFindings(
	input models.CampaignReviewInput,
	findings *models.CampaignReviewAIFindings,
) CampaignReviewFindingsScore {
	score := CampaignReviewFindingsScore{Complete: findings != nil}
	if findings == nil {
		score.Criteria = CampaignReviewAICriteria(CampaignReviewCriterionStatusUnavailable)
		return score
	}

	detections := make(map[string]models.CampaignReviewAIDetection, len(findings.Detections))
	for _, detection := range findings.Detections {
		detections[detection.Code] = detection
	}
	for _, code := range []string{"A01", "A02", "A03"} {
		description := campaignReviewAICriterionDescription(code)
		detection, ok := detections[code]
		if !ok {
			score.Complete = false
			score.Criteria = append(score.Criteria, models.CampaignReviewCriterion{
				Code:        code,
				Source:      CampaignReviewCriterionSourceAI,
				Status:      CampaignReviewCriterionStatusUnavailable,
				Description: description,
			})
			continue
		}
		criterion := models.CampaignReviewCriterion{
			Code:        code,
			Source:      CampaignReviewCriterionSourceAI,
			Status:      CampaignReviewCriterionStatusClear,
			Description: description,
		}
		if detection.Matched {
			criterion.Status = CampaignReviewCriterionStatusMatched
			criterion.Evidence = detection.Evidence
			score.Immediate = true
		}
		score.Criteria = append(score.Criteria, criterion)
	}

	mentioned := findings.Brands.Mentioned
	s03 := models.CampaignReviewCriterion{
		Code:        "S03",
		Source:      CampaignReviewCriterionSourceCode,
		Status:      CampaignReviewCriterionStatusClear,
		Description: campaignReviewAICriterionDescription("S03"),
		Evidence:    strings.Join(mentioned, ", "),
	}
	if len(mentioned) == 0 {
		s03.Status = CampaignReviewCriterionStatusMatched
		s03.Points = 1
		score.Points += s03.Points
	}
	score.Criteria = append(score.Criteria, s03)

	var verified []string
	for _, brand := range findings.Brands.DestinationBrands {
		if reviewContains(input.DestinationPolicyBrands, strings.TrimSpace(brand)) && reviewContains(mentioned, brand) {
			verified = append(verified, brand)
		}
	}
	s04 := models.CampaignReviewCriterion{
		Code:        "S04",
		Source:      CampaignReviewCriterionSourceCode,
		Status:      CampaignReviewCriterionStatusClear,
		Description: campaignReviewAICriterionDescription("S04"),
		Evidence:    strings.Join(verified, ", "),
	}
	hasDestination := input.DestinationTemplate != nil && strings.TrimSpace(*input.DestinationTemplate) != ""
	switch {
	case !hasDestination:
		s04.Status = CampaignReviewCriterionStatusNotApplicable
		s04.Evidence = ""
	case len(verified) > 0:
		// At least one mentioned brand is verified for the destination.
	case findings.Brands.RelationshipUnknown:
		s04.Status = CampaignReviewCriterionStatusMatched
		s04.Points = 2
		s04.Evidence = "brand-domain relationship unknown"
		score.Points += s04.Points
	default:
		s04.Status = CampaignReviewCriterionStatusMatched
		s04.Points = 2
		if len(mentioned) == 0 {
			s04.Evidence = "no brand was mentioned"
		}
		score.Points += s04.Points
	}
	score.Criteria = append(score.Criteria, s04)
	return score
}

func campaignReviewAICriterionDescription(code string) string {
	for _, definition := range campaignReviewAICriterionDefinitions {
		if definition.code == code {
			return definition.description
		}
	}
	return ""
}
