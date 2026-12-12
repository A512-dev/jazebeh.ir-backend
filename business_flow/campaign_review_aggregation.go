package businessflow

import (
	"fmt"
	"strings"

	"github.com/amirphl/Yamata-no-Orochi/app/services"
	"github.com/amirphl/Yamata-no-Orochi/models"
)

// campaignReviewAIRequired reports whether the code stage cleared the campaign
// far enough to need semantic review. An immediate code match or a code score
// of at least three always blocks AI, even if a stage result claims a pass.
func campaignReviewAIRequired(input models.CampaignReviewInput, code models.CampaignReviewAlgorithmicResult) bool {
	if len(input.PreparationDiagnostics) > 0 || !code.DeterministicComplete || code.Decision != models.ReviewPass || code.Points >= 3 {
		return false
	}
	for _, criterion := range code.Criteria {
		if criterion.Code != "" && strings.HasPrefix(criterion.Code, "R") &&
			criterion.Status == services.CampaignReviewCriterionStatusMatched {
			return false
		}
	}
	return true
}

// aggregateCampaignReview turns the code and AI stages into the authoritative
// result. It preserves code findings when AI fails, assigns S03/S04 from
// validated AI findings, and never invents points for a technical failure.
func aggregateCampaignReview(
	input models.CampaignReviewInput,
	code models.CampaignReviewAlgorithmicResult,
	ai models.CampaignReviewAIResult,
	aiRan bool,
) models.CampaignReviewFinalOutcome {
	criteria := append([]models.CampaignReviewCriterion(nil), code.Criteria...)
	totalPoints := code.Points
	var technical []string

	if totalPoints < 0 {
		totalPoints = 0
		technical = append(technical, "algorithmic score was invalid")
	}
	if code.Error != nil {
		technical = append(technical, campaignReviewStageFailure("algorithmic", code.Error))
	}
	if !code.Decision.Valid() || code.Decision == models.ReviewUnconfigured {
		technical = append(technical, "algorithmic review was not configured")
	}
	if !code.DeterministicComplete {
		technical = append(technical, "algorithmic review facts were incomplete")
	}

	var aiScore services.CampaignReviewFindingsScore
	aiTechnical := false
	if aiRan {
		aiTechnical = ai.Error != nil ||
			!ai.Decision.Valid() ||
			ai.Decision == models.ReviewUnconfigured ||
			ai.Findings == nil
		if aiTechnical {
			aiScore = services.ScoreCampaignReviewFindings(input, nil)
		} else {
			aiScore = services.ScoreCampaignReviewFindings(input, ai.Findings)
			if !aiScore.Complete {
				aiTechnical = true
				aiScore = services.ScoreCampaignReviewFindings(input, nil)
			}
		}
		criteria = append(criteria, aiScore.Criteria...)
		totalPoints += aiScore.Points
		if ai.Error != nil {
			technical = append(technical, campaignReviewStageFailure("AI", ai.Error))
		}
		if !ai.Decision.Valid() || ai.Decision == models.ReviewUnconfigured {
			technical = append(technical, "AI review was not configured or unavailable")
		}
		if ai.Findings == nil {
			technical = append(technical, "AI findings were unavailable")
		} else if aiTechnical && ai.Error == nil {
			technical = append(technical, "AI findings were incomplete")
		}
	} else {
		if campaignReviewAIRequired(input, code) {
			technical = append(technical, "AI review did not run")
		}
		criteria = append(criteria, services.CampaignReviewAICriteria(services.CampaignReviewCriterionStatusNotEvaluated)...)
	}
	technical = campaignReviewUniqueReasons(technical)
	technicalComplete := len(technical) == 0

	codeImmediate := campaignReviewImmediateMatch(code.Criteria, "R")
	aiImmediate := aiRan && !aiTechnical && (aiScore.Immediate || ai.Decision == models.ReviewSuspicious)
	suspicious := codeImmediate ||
		code.Decision == models.ReviewSuspicious ||
		code.Points >= 3 ||
		aiImmediate ||
		totalPoints >= 3 ||
		!technicalComplete

	complete := technicalComplete
	if complete && aiRan && ai.Findings == nil {
		complete = false
	}
	if complete && !aiRan && campaignReviewAIRequired(input, code) {
		complete = false
	}

	result := models.CampaignReviewFinalResultApproved
	if suspicious {
		result = models.CampaignReviewFinalResultSuspicious
	}
	if !complete {
		// An incomplete score can never authorize delivery, even when no
		// individual rule matched.
		result = models.CampaignReviewFinalResultSuspicious
	}

	return models.CampaignReviewFinalOutcome{
		Result:      result,
		Explanation: campaignReviewFinalExplanation(result, totalPoints, technical, criteria, ai, aiRan, aiImmediate),
		TotalPoints: totalPoints,
		Complete:    complete,
		Criteria:    criteria,
	}
}

func campaignReviewStageFailure(stage string, stageErr *models.CampaignReviewStageError) string {
	if stageErr == nil {
		return stage + " stage failed"
	}
	message := stage + " stage failed technically"
	if stageErr.Code != "" {
		message += " (" + stageErr.Code + ")"
	}
	if strings.TrimSpace(stageErr.Message) != "" {
		message += ": " + strings.TrimSpace(stageErr.Message)
	}
	return message
}

func campaignReviewImmediateMatch(criteria []models.CampaignReviewCriterion, prefix string) bool {
	for _, criterion := range criteria {
		if strings.HasPrefix(criterion.Code, prefix) &&
			criterion.Status == services.CampaignReviewCriterionStatusMatched {
			return true
		}
	}
	return false
}

func campaignReviewUniqueReasons(reasons []string) []string {
	seen := make(map[string]bool, len(reasons))
	unique := make([]string, 0, len(reasons))
	for _, reason := range reasons {
		reason = strings.TrimSpace(reason)
		if reason == "" || seen[reason] {
			continue
		}
		seen[reason] = true
		unique = append(unique, reason)
	}
	return unique
}

func campaignReviewFinalExplanation(
	result string,
	totalPoints int,
	technical []string,
	criteria []models.CampaignReviewCriterion,
	ai models.CampaignReviewAIResult,
	aiRan bool,
	aiImmediate bool,
) string {
	if result == models.CampaignReviewFinalResultApproved {
		if aiRan && ai.Findings != nil && strings.TrimSpace(ai.Findings.Explanation) != "" {
			return strings.TrimSpace(ai.Findings.Explanation)
		}
		return "No immediate rule matched and the total points are below the suspicious threshold."
	}

	reasons := append([]string(nil), technical...)
	for _, criterion := range criteria {
		if criterion.Status != services.CampaignReviewCriterionStatusMatched {
			continue
		}
		reason := criterion.Code + ": " + criterion.Description
		if criterion.Points > 0 {
			reason += fmt.Sprintf(" (+%d)", criterion.Points)
		}
		reasons = append(reasons, reason)
	}
	if len(reasons) == 0 {
		reasons = append(reasons, "Review total reached the suspicious threshold")
	}
	if totalPoints >= 3 {
		reasons = append(reasons, fmt.Sprintf("total points: %d", totalPoints))
	}
	if aiRan && aiImmediate && ai.Findings != nil && strings.TrimSpace(ai.Findings.Explanation) != "" {
		reasons = append(reasons, strings.TrimSpace(ai.Findings.Explanation))
	}
	return strings.Join(campaignReviewUniqueReasons(reasons), "; ")
}
