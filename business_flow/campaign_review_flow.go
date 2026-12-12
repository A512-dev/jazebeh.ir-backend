package businessflow

import (
	"context"
	"errors"

	"github.com/amirphl/Yamata-no-Orochi/app/services"
	"github.com/amirphl/Yamata-no-Orochi/config"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
	"github.com/amirphl/Yamata-no-Orochi/utils"
)

const (
	// campaignReviewAlgorithmicFailureCode records an algorithmic stage that
	// could not decide. The decision stays unconfigured; the code explains why
	// without accusing the campaign.
	campaignReviewAlgorithmicFailureCode = "ALGORITHMIC_ERROR"
	// campaignReviewAIFailureCode records an AI stage that could not decide.
	campaignReviewAIFailureCode = "AI_ERROR"
)

// CampaignReviewApprover moves an eligible campaign from waiting-for-approval to
// approved. Automatic approval stays behind this seam so the review pipeline
// itself never changes campaign status, budgets, or wallet rows: the approval
// path remains a deliberate, audited step that verifies the frozen inputs again.
type CampaignReviewApprover interface {
	ApproveReviewedCampaign(ctx context.Context, campaign *models.Campaign, review *models.CampaignReview) error
}

// CampaignReviewFlow runs the staged review of a finalized campaign. It creates
// the campaign's single review row, runs the algorithmic stage, runs the AI
// stage only after an explicit algorithmic pass, and then applies the shared
// auto-approval gate. Anything short of that ends in manual review; the flow
// never approves a campaign on its own.
type CampaignReviewFlow interface {
	// ReviewFinalizedCampaign evaluates a campaign that is waiting for
	// approval. totalCost is the frozen budget the finalization reserved,
	// because campaigns persist the audience and budget but not the finalized
	// cost.
	ReviewFinalizedCampaign(
		ctx context.Context,
		campaign *models.Campaign,
		totalCost uint64,
	) (*models.CampaignReview, error)
}

// CampaignReviewFlowImpl implements CampaignReviewFlow.
type CampaignReviewFlowImpl struct {
	campaignRepo repository.CampaignRepository
	customerRepo repository.CustomerRepository
	reviewRepo   repository.CampaignReviewRepository
	algorithmic  services.CampaignRatingEngine
	aiReviewer   services.CampaignReviewAIReviewer
	approver     CampaignReviewApprover
	diagnostics  []config.CampaignReviewDiagnostic
}

// SetConfigurationDiagnostics retains sanitized availability information for
// the review orchestration; policy diagnostics are not content violations.
func (s *CampaignReviewFlowImpl) SetConfigurationDiagnostics(diagnostics []config.CampaignReviewDiagnostic) {
	s.diagnostics = append([]config.CampaignReviewDiagnostic(nil), diagnostics...)
}

var _ CampaignReviewFlow = (*CampaignReviewFlowImpl)(nil)

// NewCampaignReviewFlow wires the review pipeline. Missing stage services fall
// back to the unconfigured placeholders, so a partially configured deployment
// routes campaigns to manual review instead of failing finalization.
func NewCampaignReviewFlow(
	campaignRepo repository.CampaignRepository,
	customerRepo repository.CustomerRepository,
	reviewRepo repository.CampaignReviewRepository,
	algorithmic services.CampaignRatingEngine,
	aiReviewer services.CampaignReviewAIReviewer,
) CampaignReviewFlow {
	if algorithmic == nil {
		algorithmic = services.NewUnconfiguredCampaignRatingEngine()
	}
	if aiReviewer == nil {
		aiReviewer = services.NewCampaignReviewOpenAIReviewer(
			nil,
			services.NewUnconfiguredCampaignReviewPolicyAdapter(),
		)
	}
	return &CampaignReviewFlowImpl{
		campaignRepo: campaignRepo,
		customerRepo: customerRepo,
		reviewRepo:   reviewRepo,
		algorithmic:  algorithmic,
		aiReviewer:   aiReviewer,
	}
}

// SetApprover wires the automatic approval path. It is deliberately separate
// from the constructor: without it an eligible review still ends in manual
// review, which is the shipped default while the stages are placeholders.
func (s *CampaignReviewFlowImpl) SetApprover(approver CampaignReviewApprover) {
	if s != nil {
		s.approver = approver
	}
}

// ReviewFinalizedCampaign runs the pipeline once per campaign. A repeated call
// finds the existing review row instead of starting a second evaluation, so a
// retried finalization never scores the same campaign twice.
func (s *CampaignReviewFlowImpl) ReviewFinalizedCampaign(
	ctx context.Context,
	campaign *models.Campaign,
	totalCost uint64,
) (*models.CampaignReview, error) {
	if s == nil || s.reviewRepo == nil || s.campaignRepo == nil || s.customerRepo == nil {
		return nil, ErrCampaignReviewUnavailable
	}
	if campaign == nil || campaign.ID == 0 {
		return nil, ErrCampaignNotFound
	}
	if campaign.Status != models.CampaignStatusWaitingForApproval {
		return nil, ErrCampaignNotWaitingForApproval
	}

	input, err := s.reviewInput(ctx, campaign, totalCost)
	if err != nil {
		return nil, err
	}
	review, err := models.NewCampaignReview(input, utils.UTCNow())
	if err != nil {
		return nil, err
	}
	if err := s.reviewRepo.Create(ctx, review); err != nil {
		if errors.Is(err, repository.ErrCampaignReviewAlreadyExists) {
			return s.reviewRepo.ByCampaignID(ctx, campaign.ID)
		}
		return nil, err
	}

	passed, err := s.runAlgorithmicStage(ctx, review, input)
	if err != nil {
		return review, err
	}
	if !passed {
		return review, s.requireManualReview(ctx, review)
	}

	passed, err = s.runAIStage(ctx, review, input)
	if err != nil {
		return review, err
	}
	if !passed {
		return review, s.requireManualReview(ctx, review)
	}

	return review, s.approveIfEligible(ctx, review, campaign, totalCost)
}

func (s *CampaignReviewFlowImpl) runAlgorithmicStage(
	ctx context.Context,
	review *models.CampaignReview,
	input models.CampaignReviewInput,
) (bool, error) {
	if err := review.MarkStageRunning(models.CampaignReviewStageAlgorithmic, utils.UTCNow()); err != nil {
		return false, err
	}
	if err := s.reviewRepo.Update(ctx, review); err != nil {
		return false, err
	}

	result, err := s.algorithmic.Evaluate(ctx, input)
	if err != nil {
		result = campaignReviewAlgorithmicFailure(result, err)
	}
	if result.Classification == "" {
		result.Classification = result.Decision.Classification()
	}
	if err := review.RecordAlgorithmicResult(result, utils.UTCNow()); err != nil {
		return false, err
	}
	if err := s.reviewRepo.Update(ctx, review); err != nil {
		return false, err
	}
	return result.Decision.Passed(), nil
}

func (s *CampaignReviewFlowImpl) runAIStage(
	ctx context.Context,
	review *models.CampaignReview,
	input models.CampaignReviewInput,
) (bool, error) {
	if err := review.MarkStageRunning(models.CampaignReviewStageAI, utils.UTCNow()); err != nil {
		return false, err
	}
	if err := s.reviewRepo.Update(ctx, review); err != nil {
		return false, err
	}

	result, err := s.aiReviewer.Review(ctx, input)
	if err != nil {
		result = campaignReviewAIFailure(result, err)
	}
	if result.Classification == "" {
		result.Classification = result.Decision.Classification()
	}
	if err := review.RecordAIResult(result, utils.UTCNow()); err != nil {
		return false, err
	}
	if err := s.reviewRepo.Update(ctx, review); err != nil {
		return false, err
	}
	return result.Decision.Passed(), nil
}

// approveIfEligible runs the shared gate against freshly read campaign facts.
// The stages reviewed a snapshot; approving from that snapshot alone would let
// an edit made while the stages ran be approved unseen.
func (s *CampaignReviewFlowImpl) approveIfEligible(
	ctx context.Context,
	review *models.CampaignReview,
	campaign *models.Campaign,
	totalCost uint64,
) error {
	current, err := s.campaignRepo.ByID(ctx, campaign.ID)
	if err != nil {
		return err
	}
	if current == nil {
		return ErrCampaignNotFound
	}
	if current.Status != models.CampaignStatusWaitingForApproval {
		return s.requireManualReview(ctx, review)
	}
	fresh, err := s.reviewInput(ctx, current, totalCost)
	if err != nil {
		return err
	}
	eligible, err := review.ApprovalEligible(fresh)
	if err != nil {
		return err
	}
	if !eligible {
		return s.requireManualReview(ctx, review)
	}
	if s.approver == nil {
		// The skeleton ships no approval path: an eligible review still waits
		// for an administrator instead of silently approving the campaign.
		return s.requireManualReview(ctx, review)
	}
	if err := s.approver.ApproveReviewedCampaign(ctx, current, review); err != nil {
		if reviewErr := s.requireManualReview(ctx, review); reviewErr != nil {
			return errors.Join(err, reviewErr)
		}
		return err
	}
	if err := review.MarkApproved(utils.UTCNow()); err != nil {
		return err
	}
	return s.reviewRepo.Update(ctx, review)
}

func (s *CampaignReviewFlowImpl) requireManualReview(ctx context.Context, review *models.CampaignReview) error {
	if err := review.RequireManualReview(utils.UTCNow()); err != nil {
		return err
	}
	return s.reviewRepo.Update(ctx, review)
}

// reviewInput freezes the campaign facts a stage may inspect. The account type
// comes from the customer because pricing depends on it, and totalCost is
// supplied by the caller because campaigns persist neither.
func (s *CampaignReviewFlowImpl) reviewInput(
	ctx context.Context,
	campaign *models.Campaign,
	totalCost uint64,
) (models.CampaignReviewInput, error) {
	customer, err := getCustomer(ctx, s.customerRepo, campaign.CustomerID)
	if err != nil {
		return models.CampaignReviewInput{}, err
	}
	return models.CampaignReviewInput{
		CampaignID:      campaign.ID,
		CampaignUUID:    campaign.UUID.String(),
		CustomerID:      campaign.CustomerID,
		BundleID:        campaign.BundleID,
		Platform:        campaign.Spec.Platform,
		Phase:           campaign.Phase,
		TargetingMethod: campaign.Spec.EffectiveAudienceTargetingMethod(),
		Title:           campaignReviewText(campaign.Spec.Title),
		Content:         campaignReviewText(campaign.Spec.Content),
		AdLink:          campaign.Spec.AdLink,
		Level1:          campaign.Spec.Level1,
		Level2s:         campaign.Spec.Level2s,
		Level3s:         campaign.Spec.Level3s,
		Tags:            campaign.Spec.Tags,
		ScheduleAt:      campaign.Spec.ScheduleAt,
		NumAudience:     campaign.NumAudience,
		Budget:          campaign.Spec.Budget,
		TotalCost:       totalCost,
		AccountType:     customer.AccountType.TypeName,
	}, nil
}

// campaignReviewAlgorithmicFailure keeps a stage failure from becoming a
// suspicion: a result that arrives together with an error can never report a
// pass, and the reason is stored as a stage error code.
func campaignReviewAlgorithmicFailure(
	result models.CampaignReviewAlgorithmicResult,
	err error,
) models.CampaignReviewAlgorithmicResult {
	result.Decision = models.ReviewUnconfigured
	result.Classification = models.ReviewUnconfigured.Classification()
	result.SuspiciousnessScore = nil
	if result.Error == nil {
		result.Error = &models.CampaignReviewStageError{
			Code:    campaignReviewAlgorithmicFailureCode,
			Message: err.Error(),
		}
	}
	return result
}

// campaignReviewAIFailure mirrors campaignReviewAlgorithmicFailure for the AI
// stage: provider bookkeeping is preserved, but the decision can never be a pass
// or an accusation.
func campaignReviewAIFailure(
	result models.CampaignReviewAIResult,
	err error,
) models.CampaignReviewAIResult {
	result.Decision = models.ReviewUnconfigured
	result.Classification = models.ReviewUnconfigured.Classification()
	result.SuspiciousnessScore = nil
	if result.Error == nil {
		result.Error = &models.CampaignReviewStageError{
			Code:    campaignReviewAIFailureCode,
			Message: err.Error(),
		}
	}
	return result
}

func campaignReviewText(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
