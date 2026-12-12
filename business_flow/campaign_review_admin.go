package businessflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
)

func campaignReviewSummaryDTO(
	campaignID uint,
	summaries map[uint]models.CampaignReviewSummary,
	available bool,
) *dto.AdminCampaignReviewSummary {
	summary, ok := summaries[campaignID]
	if !ok {
		if !available {
			return &dto.AdminCampaignReviewSummary{Status: "unavailable"}
		}
		return &dto.AdminCampaignReviewSummary{Status: "missing"}
	}
	progress := summary.Progress.String()
	var approvalProgress *string
	if summary.ApprovalProgress != nil {
		value := summary.ApprovalProgress.String()
		approvalProgress = &value
	}
	return &dto.AdminCampaignReviewSummary{
		Status:           campaignReviewAdminStatus(summary.Progress, summary.FinalResult),
		Progress:         &progress,
		Classification:   summary.Classification(),
		FinalResult:      summary.FinalResult,
		TotalPoints:      summary.TotalPoints,
		ScoreComplete:    summary.ScoreComplete,
		ApprovalProgress: approvalProgress,
		UpdatedAt:        &summary.UpdatedAt,
	}
}

func campaignReviewAdminStatus(progress models.CampaignReviewProgress, finalResult *string) string {
	if progress == models.CampaignReviewProgressProcessing {
		return "processing"
	}
	if finalResult == nil {
		return "legacy"
	}
	switch *finalResult {
	case models.CampaignReviewFinalResultApproved:
		return "approved"
	case models.CampaignReviewFinalResultSuspicious:
		return "suspicious"
	default:
		return "unclassified"
	}
}

// GetCampaignReview returns a safe, read-only view for administrator review
// tools. Raw provider responses and the frozen campaign body are not exposed.
func (s *AdminCampaignFlowImpl) GetCampaignReview(
	ctx context.Context,
	campaignID uint,
) (*dto.AdminCampaignReviewDetail, error) {
	if s == nil || s.campaignRepo == nil {
		return nil, ErrCampaignNotFound
	}
	campaign, err := s.campaignRepo.ByID(ctx, campaignID)
	if err != nil {
		return nil, NewBusinessError("ADMIN_GET_CAMPAIGN_REVIEW_FAILED", "Failed to load campaign", err)
	}
	if campaign == nil {
		return nil, ErrCampaignNotFound
	}
	detail := &dto.AdminCampaignReviewDetail{
		CampaignID:             campaignID,
		Status:                 "missing",
		Criteria:               []dto.AdminCampaignReviewCriterion{},
		PreparationDiagnostics: []dto.AdminCampaignReviewDiagnostic{},
	}
	if s.reviewRepo == nil {
		return nil, ErrCampaignReviewUnavailable
	}
	review, err := s.reviewRepo.ByCampaignID(ctx, campaignID)
	if errors.Is(err, repository.ErrCampaignReviewNotFound) {
		return detail, nil
	}
	if err != nil {
		return nil, NewBusinessError("ADMIN_GET_CAMPAIGN_REVIEW_FAILED", "Failed to load campaign review", err)
	}
	if review == nil {
		return detail, nil
	}

	reviewID := review.ID
	detail.ReviewID = &reviewID
	detail.Status = campaignReviewAdminStatus(review.Progress, review.FinalResult)
	detail.Classification = review.Classification()
	progress := review.Progress.String()
	detail.Progress = &progress
	detail.FinalResult = review.FinalResult
	detail.FinalExplanation = review.FinalExplanation
	detail.TotalPoints = review.TotalPoints
	detail.ScoreComplete = review.ScoreComplete
	detail.InputHash = review.InputHash
	detail.CreatedAt = timePointer(review.CreatedAt)
	detail.UpdatedAt = timePointer(review.UpdatedAt)
	detail.CompletedAt = review.CompletedAt
	if review.CurrentStage != nil {
		stage := review.CurrentStage.String()
		detail.CurrentStage = &stage
	}
	if review.ApprovalProgress != nil {
		approvalProgress := review.ApprovalProgress.String()
		detail.ApprovalProgress = &approvalProgress
	}

	var snapshot models.CampaignReviewInput
	if len(review.InputSnapshot) > 0 {
		if err := json.Unmarshal(review.InputSnapshot, &snapshot); err != nil {
			return nil, fmt.Errorf("decode campaign review snapshot for admin detail: %w", err)
		}
		detail.PolicyVersion = snapshot.PolicyVersion
		for _, diagnostic := range snapshot.PreparationDiagnostics {
			detail.PreparationDiagnostics = append(detail.PreparationDiagnostics, safeCampaignReviewDiagnostic(diagnostic.Code))
		}
	}
	if len(review.Criteria) > 0 {
		var criteria []models.CampaignReviewCriterion
		if err := json.Unmarshal(review.Criteria, &criteria); err != nil {
			return nil, fmt.Errorf("decode campaign review criteria for admin detail: %w", err)
		}
		detail.Criteria = make([]dto.AdminCampaignReviewCriterion, 0, len(criteria))
		for _, criterion := range criteria {
			detail.Criteria = append(detail.Criteria, dto.AdminCampaignReviewCriterion{
				Code: criterion.Code, Source: criterion.Source, Status: criterion.Status,
				Description: criterion.Description, Evidence: criterion.Evidence, Points: criterion.Points,
			})
		}
	}

	detail.Algorithmic = campaignReviewAlgorithmicDetail(review)
	detail.AI = campaignReviewAIDetail(review)
	return detail, nil
}

func campaignReviewAlgorithmicDetail(review *models.CampaignReview) *dto.AdminCampaignReviewStage {
	if review.AlgorithmicDecision == nil && review.AlgorithmicScore == nil && review.AlgorithmicExplanation == nil && review.AlgorithmicErrorCode == nil && review.AlgorithmicEvaluatedAt == nil {
		return nil
	}
	stage := &dto.AdminCampaignReviewStage{
		Score:       review.AlgorithmicScore,
		Explanation: review.AlgorithmicExplanation,
		EvaluatedAt: review.AlgorithmicEvaluatedAt,
	}
	if review.AlgorithmicDecision != nil {
		value := string(*review.AlgorithmicDecision)
		stage.Decision = &value
	}
	if review.AlgorithmicErrorCode != nil {
		stage.Error = &dto.AdminCampaignReviewDiagnostic{
			Code: *review.AlgorithmicErrorCode, Message: safeCampaignReviewDiagnosticMessage(*review.AlgorithmicErrorCode),
		}
	}
	if len(review.AlgorithmicRuleContributions) > 0 {
		var contributions []models.CampaignReviewRuleContribution
		if json.Unmarshal(review.AlgorithmicRuleContributions, &contributions) == nil {
			stage.RuleContributions = make([]dto.AdminCampaignReviewRuleContribution, 0, len(contributions))
			for _, contribution := range contributions {
				decision := string(contribution.Decision)
				stage.RuleContributions = append(stage.RuleContributions, dto.AdminCampaignReviewRuleContribution{
					RuleCode: contribution.RuleCode, RuleVersion: contribution.RuleVersion, Decision: decision,
					ScoreDelta: contribution.ScoreDelta, Explanation: contribution.Explanation,
				})
			}
		}
	}
	return stage
}

func campaignReviewAIDetail(review *models.CampaignReview) *dto.AdminCampaignReviewStage {
	if review.AIDecision == nil && review.AIScore == nil && review.AIExplanation == nil && review.AIErrorCode == nil && review.AIEvaluatedAt == nil && review.AIModelName == nil {
		return nil
	}
	stage := &dto.AdminCampaignReviewStage{
		Score:       review.AIScore,
		Explanation: review.AIExplanation,
		ModelName:   review.AIModelName,
		EvaluatedAt: review.AIEvaluatedAt,
	}
	if review.AIDecision != nil {
		value := string(*review.AIDecision)
		stage.Decision = &value
	}
	if review.AIErrorCode != nil {
		stage.Error = &dto.AdminCampaignReviewDiagnostic{
			Code: *review.AIErrorCode, Message: safeCampaignReviewDiagnosticMessage(*review.AIErrorCode),
		}
	}
	return stage
}

func safeCampaignReviewDiagnostic(code string) dto.AdminCampaignReviewDiagnostic {
	return dto.AdminCampaignReviewDiagnostic{Code: code, Message: safeCampaignReviewDiagnosticMessage(code)}
}

func safeCampaignReviewDiagnosticMessage(code string) string {
	switch code {
	case "AI_DISABLED":
		return "AI review is disabled by configuration."
	case "AI_CONFIGURATION_INVALID", "POLICY_CONFIGURATION_INVALID":
		return "Campaign review configuration is invalid or incomplete."
	case "PROVIDER_ERROR", "AI_ERROR":
		return "The configured AI provider could not complete the review."
	case "ALGORITHMIC_ERROR":
		return "The deterministic review stage could not complete."
	default:
		return "Automated review reported a technical issue."
	}
}

func timePointer(value time.Time) *time.Time { return &value }
