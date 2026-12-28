// This file orchestrates campaign review stages and approval eligibility.
// Campaign finalization and test-send integration live in campaign_flow.go.
package businessflow

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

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
	// campaignReviewRenderedBodyDiagnosticCode marks the preparation error for
	// a destination that contains a recipient-specific value.
	campaignReviewRenderedBodyDiagnosticCode = "RENDERED_BODY_UNAVAILABLE"
	// campaignReviewAccountDiagnosticCode marks a review whose owning account
	// could not be loaded. It is not campaign-derived, so approval preserves it
	// from the frozen snapshot when it rebuilds the campaign facts.
	campaignReviewAccountDiagnosticCode = "ACCOUNT_UNAVAILABLE"
)

// CampaignReviewApprover moves an eligible campaign from waiting-for-approval to
// approved. Automatic approval stays behind this seam so the review pipeline
// itself never changes campaign status, budgets, or wallet rows: the approval
// path remains a deliberate, audited step that verifies the frozen inputs again.
type CampaignReviewApprover interface {
	ApproveReviewedCampaign(ctx context.Context, campaign *models.Campaign, review *models.CampaignReview) error
}

// PreparedCampaignReview evaluates a persisted snapshot after finalization commits.
type PreparedCampaignReview func(context.Context) (*models.CampaignReview, error)

// CampaignReviewFlow runs the staged review of a finalized campaign. It creates
// the campaign's single review row, runs the algorithmic stage, runs the AI
// stage only when the code stage permits it, aggregates the code-owned final
// result, and then applies the shared auto-approval gate. Anything short of an
// approved, complete result ends in manual review; the flow never approves a
// campaign on its own.
type CampaignReviewFlow interface {
	PrepareFinalizedCampaignReview(context.Context, *models.Campaign, uint64) (PreparedCampaignReview, error)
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
	campaignRepo  repository.CampaignRepository
	customerRepo  repository.CustomerRepository
	reviewRepo    repository.CampaignReviewRepository
	algorithmic   services.CampaignRatingEngine
	aiReviewer    services.CampaignReviewAIReviewer
	approver      CampaignReviewApprover
	diagnostics   []config.CampaignReviewDiagnostic
	brandDomains  map[string][]string
	policyVersion string
	priceFacts    func(context.Context, uint) (*float64, *float64)
}

// SetReviewFactSources configures immutable policy identity and access to billed factors.
func (s *CampaignReviewFlowImpl) SetReviewFactSources(policy *config.CampaignReviewPolicy, prices func(context.Context, uint) (*float64, *float64)) {
	if policy != nil {
		s.policyVersion = policy.Version
		s.brandDomains = policy.BrandDomains
	}
	s.priceFacts = prices
}

// SetConfigurationDiagnostics retains sanitized availability information for
// the review orchestration; policy diagnostics are not content violations.
func (s *CampaignReviewFlowImpl) SetConfigurationDiagnostics(diagnostics []config.CampaignReviewDiagnostic) {
	s.diagnostics = append([]config.CampaignReviewDiagnostic(nil), diagnostics...)
}

var _ CampaignReviewFlow = (*CampaignReviewFlowImpl)(nil)

// NewCampaignReviewFlow wires the review pipeline. Missing stage services fall
// back to unconfigured implementations, so a partially configured deployment
// routes campaigns to manual review instead of failing finalization.
func NewCampaignReviewFlow(
	campaignRepo repository.CampaignRepository,
	customerRepo repository.CustomerRepository,
	reviewRepo repository.CampaignReviewRepository,
	algorithmic services.CampaignRatingEngine,
	aiReviewer services.CampaignReviewAIReviewer,
) CampaignReviewFlow {
	if algorithmic == nil {
		algorithmic = services.NewDeterministicCampaignRatingEngine(nil)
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
// from the constructor so tests and incomplete deployments can keep the
// conservative behavior: without an approver an eligible review still ends in
// manual review.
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
	run, err := s.PrepareFinalizedCampaignReview(ctx, campaign, totalCost)
	if errors.Is(err, repository.ErrCampaignReviewAlreadyExists) {
		return s.reviewRepo.ByCampaignID(ctx, campaign.ID)
	}
	if err != nil {
		return nil, err
	}
	return run(ctx)
}

// PrepareFinalizedCampaignReview persists the frozen review in the caller's
// transaction. Only the successful creator receives work to run after commit.
func (s *CampaignReviewFlowImpl) PrepareFinalizedCampaignReview(ctx context.Context, campaign *models.Campaign, totalCost uint64) (PreparedCampaignReview, error) {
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
		if errors.Is(err, repository.ErrCampaignReviewNotPending) {
			return nil, ErrCampaignNotWaitingForApproval
		}
		return nil, err
	}
	return func(runCtx context.Context) (*models.CampaignReview, error) {
		return s.evaluatePreparedReview(runCtx, campaign, review, input)
	}, nil
}

func (s *CampaignReviewFlowImpl) evaluatePreparedReview(ctx context.Context, campaign *models.Campaign, review *models.CampaignReview, input models.CampaignReviewInput) (*models.CampaignReview, error) {
	codeResult, err := s.runAlgorithmicStage(ctx, review, input)
	if err != nil {
		return review, err
	}

	aiRan := false
	var aiResult models.CampaignReviewAIResult
	if campaignReviewAIRequired(input, codeResult) {
		aiResult, err = s.runAIStage(ctx, review, input)
		if err != nil {
			return review, err
		}
		aiRan = true
	}

	approved, err := s.recordFinalResult(ctx, review, input, codeResult, aiResult, aiRan)
	if err != nil {
		return review, err
	}
	if !approved {
		return review, nil
	}
	return review, s.approveIfEligible(ctx, review, campaign, input.TotalCost)
}

// campaignReviewRenderedBodyPartCount counts the exact delivered preview body.
// buildCampaignTestMessageBody already appended the SMS opt-out suffix, so the
// count must not add the suffix a second time. Non-SMS platforms are always one
// part, matching messageParts.
func campaignReviewRenderedBodyPartCount(platform, body string) int {
	if platform != models.CampaignPlatformSMS {
		return 1
	}
	charCount := utf8.RuneCountInString(body)
	if charCount <= 70 {
		return 1
	}
	return (charCount + 65) / 66
}

// CampaignReviewPreviewFlow evaluates the exact body of a campaign test send.
// It is separate from CampaignReviewFlow because a preview has no persisted
// campaign review, no campaign status and no approval consequences.
type CampaignReviewPreviewFlow interface {
	ReviewPreview(
		ctx context.Context,
		campaign *models.Campaign,
		renderedBody string,
		linePriceFactor *float64,
		segmentFactor *float64,
	) (models.CampaignReviewFinalOutcome, error)
}

var _ CampaignReviewPreviewFlow = (*CampaignReviewFlowImpl)(nil)

// ReviewPreview runs the same deterministic and AI stages as a regular review
// against the exact message a test send would deliver. The recipient has
// already been resolved into renderedBody, so the preview rules that need an
// unknown placeholders or campaign-level schedule are reported as not
// applicable by the engine rather than as missing facts. Nothing here writes a
// campaign review, approval progress or notification.
func (s *CampaignReviewFlowImpl) ReviewPreview(
	ctx context.Context,
	campaign *models.Campaign,
	renderedBody string,
	linePriceFactor *float64,
	segmentFactor *float64,
) (models.CampaignReviewFinalOutcome, error) {
	if s == nil || s.customerRepo == nil || s.algorithmic == nil || s.aiReviewer == nil {
		return models.CampaignReviewFinalOutcome{}, ErrCampaignReviewUnavailable
	}
	if campaign == nil || campaign.ID == 0 {
		return models.CampaignReviewFinalOutcome{}, ErrCampaignNotFound
	}
	input, err := s.reviewInput(ctx, campaign, 0)
	if err != nil {
		return models.CampaignReviewFinalOutcome{}, err
	}
	input.ReviewType = "preview"
	body := renderedBody
	input.RenderedBody = &body
	input.PartialRenderedBody = nil
	partCount := campaignReviewRenderedBodyPartCount(campaign.Spec.Platform, body)
	input.PartCount = &partCount
	input.LinePriceFactor = linePriceFactor
	input.SegmentFactor = segmentFactor
	// The delivered preview body is fully rendered for this recipient. Only
	// diagnostics that still apply to a preview (for example an unavailable
	// account) may keep the result incomplete.
	diagnostics := make([]models.CampaignReviewStageError, 0, len(input.PreparationDiagnostics))
	for _, diagnostic := range input.PreparationDiagnostics {
		if diagnostic.Code != campaignReviewRenderedBodyDiagnosticCode {
			diagnostics = append(diagnostics, diagnostic)
		}
	}
	input.PreparationDiagnostics = diagnostics

	codeResult, codeErr := s.algorithmic.Evaluate(ctx, input)
	if codeErr != nil {
		codeResult = campaignReviewAlgorithmicFailure(codeResult, codeErr)
	}
	if codeResult.Classification == "" {
		codeResult.Classification = codeResult.Decision.Classification()
	}

	aiRan := false
	var aiResult models.CampaignReviewAIResult
	if campaignReviewAIRequired(input, codeResult) {
		result, aiErr := s.aiReviewer.Review(ctx, input)
		if aiErr != nil {
			result = campaignReviewAIFailure(result, aiErr)
		}
		if result.Classification == "" {
			result.Classification = result.Decision.Classification()
		}
		aiResult = result
		aiRan = true
	}
	return aggregateCampaignReview(input, codeResult, aiResult, aiRan), nil
}

// recordFinalResult persists the authoritative aggregation. A suspicious or
// incomplete outcome ends in manual review immediately; an approved outcome
// still has to pass the shared, freshly-read approval gate.
func (s *CampaignReviewFlowImpl) recordFinalResult(
	ctx context.Context,
	review *models.CampaignReview,
	input models.CampaignReviewInput,
	codeResult models.CampaignReviewAlgorithmicResult,
	aiResult models.CampaignReviewAIResult,
	aiRan bool,
) (bool, error) {
	outcome := aggregateCampaignReview(input, codeResult, aiResult, aiRan)
	if err := review.RecordFinalResult(outcome, utils.UTCNow()); err != nil {
		return false, err
	}
	if outcome.Result != models.CampaignReviewFinalResultApproved {
		if err := review.RequireManualReview(utils.UTCNow()); err != nil {
			return false, err
		}
	}
	if err := s.reviewRepo.Update(ctx, review); err != nil {
		if errors.Is(err, models.ErrCampaignReviewClosed) {
			// An administrator resolved the campaign while this pipeline was
			// still writing stages. Adopt that terminal row instead of
			// overwriting it with a stale manual-review outcome.
			if loadErr := s.adoptStoredReview(ctx, review); loadErr != nil {
				return false, loadErr
			}
			return false, nil
		}
		return false, err
	}
	return outcome.Result == models.CampaignReviewFinalResultApproved, nil
}

func (s *CampaignReviewFlowImpl) runAlgorithmicStage(
	ctx context.Context,
	review *models.CampaignReview,
	input models.CampaignReviewInput,
) (models.CampaignReviewAlgorithmicResult, error) {
	if err := review.MarkStageRunning(models.CampaignReviewStageAlgorithmic, utils.UTCNow()); err != nil {
		return models.CampaignReviewAlgorithmicResult{}, err
	}
	if err := s.reviewRepo.Update(ctx, review); err != nil {
		return models.CampaignReviewAlgorithmicResult{}, err
	}

	result, err := s.algorithmic.Evaluate(ctx, input)
	if err != nil {
		result = campaignReviewAlgorithmicFailure(result, err)
	}
	if result.Classification == "" {
		result.Classification = result.Decision.Classification()
	}
	if err := review.RecordAlgorithmicResult(result, utils.UTCNow()); err != nil {
		return models.CampaignReviewAlgorithmicResult{}, err
	}
	if err := s.reviewRepo.Update(ctx, review); err != nil {
		return models.CampaignReviewAlgorithmicResult{}, err
	}
	return result, nil
}

func (s *CampaignReviewFlowImpl) runAIStage(
	ctx context.Context,
	review *models.CampaignReview,
	input models.CampaignReviewInput,
) (models.CampaignReviewAIResult, error) {
	if err := review.MarkStageRunning(models.CampaignReviewStageAI, utils.UTCNow()); err != nil {
		return models.CampaignReviewAIResult{}, err
	}
	if err := s.reviewRepo.Update(ctx, review); err != nil {
		return models.CampaignReviewAIResult{}, err
	}

	result, err := s.aiReviewer.Review(ctx, input)
	if err != nil {
		result = campaignReviewAIFailure(result, err)
	}
	if result.Classification == "" {
		result.Classification = result.Decision.Classification()
	}
	if err := review.RecordAIResult(result, utils.UTCNow()); err != nil {
		return models.CampaignReviewAIResult{}, err
	}
	if err := s.reviewRepo.Update(ctx, review); err != nil {
		return models.CampaignReviewAIResult{}, err
	}
	return result, nil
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
		return s.supersedeReview(ctx, review)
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
		// Without an approver an eligible review still waits for an
		// administrator instead of silently approving the campaign.
		return s.requireManualReview(ctx, review)
	}

	now := utils.UTCNow()
	claimed, err := s.reviewRepo.ClaimApproval(ctx, review.CampaignID, now)
	if err != nil {
		return err
	}
	if !claimed {
		stored, loadErr := s.reviewRepo.ByCampaignID(ctx, review.CampaignID)
		if loadErr != nil {
			return loadErr
		}
		if stored != nil {
			*review = *stored
			if stored.ApprovalProgress != nil && *stored.ApprovalProgress == models.CampaignReviewApprovalInProgress {
				return ErrCampaignReviewApprovalInProgress
			}
			return nil
		}
		return s.requireManualReview(ctx, review)
	}
	if err := review.MarkApprovalInProgress(now); err != nil {
		return err
	}
	if err := s.approver.ApproveReviewedCampaign(ctx, current, review); err != nil {
		if _, failErr := s.reviewRepo.FailApproval(ctx, review.CampaignID, utils.UTCNow()); failErr != nil {
			return errors.Join(err, failErr)
		}
		// Reload the authoritative row in both cases: a competing
		// administrator leaves a terminal review, while a successful failure
		// transition may differ from any in-memory mutation made by the
		// approver before its transaction rolled back.
		stored, loadErr := s.reviewRepo.ByCampaignID(ctx, review.CampaignID)
		if loadErr != nil {
			return errors.Join(err, loadErr)
		}
		if stored != nil {
			*review = *stored
		}
		return err
	}
	if review.Progress.Terminal() {
		// The production approver persists the terminal review inside its
		// campaign transaction, so a second write is unnecessary.
		return nil
	}
	if err := review.MarkApproved(utils.UTCNow()); err != nil {
		return err
	}
	if err := s.reviewRepo.Update(ctx, review); err != nil {
		if errors.Is(err, models.ErrCampaignReviewClosed) {
			return s.adoptStoredReview(ctx, review)
		}
		return err
	}
	return nil
}

func (s *CampaignReviewFlowImpl) requireManualReview(ctx context.Context, review *models.CampaignReview) error {
	if err := review.RequireManualReview(utils.UTCNow()); err != nil {
		return err
	}
	if err := s.reviewRepo.Update(ctx, review); err != nil {
		if errors.Is(err, models.ErrCampaignReviewClosed) {
			return s.adoptStoredReview(ctx, review)
		}
		return err
	}
	return nil
}

// adoptStoredReview replaces the in-memory review with the authoritative row
// after a guarded update lost to an administrator's terminal decision. The
// pipeline then reports that decision instead of resurrecting its stale state.
func (s *CampaignReviewFlowImpl) adoptStoredReview(ctx context.Context, review *models.CampaignReview) error {
	stored, err := s.reviewRepo.ByCampaignID(ctx, review.CampaignID)
	if err != nil {
		return err
	}
	if stored != nil {
		*review = *stored
	}
	return nil
}

// supersedeReview closes a review whose campaign was resolved outside the
// automatic path while the stages were running. It never upgrades or rewrites
// an administrator's outcome into a manual-review request.
func (s *CampaignReviewFlowImpl) supersedeReview(ctx context.Context, review *models.CampaignReview) error {
	if err := review.MarkSuperseded(utils.UTCNow()); err != nil {
		if errors.Is(err, models.ErrCampaignReviewClosed) {
			return nil
		}
		return err
	}
	if err := s.reviewRepo.Update(ctx, review); err != nil {
		if errors.Is(err, models.ErrCampaignReviewClosed) {
			return s.adoptStoredReview(ctx, review)
		}
		return err
	}
	return nil
}

// campaignReviewCampaignFacts rebuilds the campaign-derived portion of a review
// input with the same preparation logic used when the review starts. Approval
// calls it while holding the campaign row lock, so the resulting hash describes
// the facts the reviewer would see now rather than a subset of mutable columns.
func campaignReviewCampaignFacts(campaign *models.Campaign) models.CampaignReviewInput {
	var input models.CampaignReviewInput
	if campaign == nil {
		return input
	}
	body, parts := prepareCampaignReviewMessage(campaign.Spec.Platform, campaign.Spec.Content, campaign.Spec.AdLink, campaign.Spec.ShortLinkDomain)
	var shortenerHost *string
	if campaign.Spec.ShortLinkDomain != nil {
		raw := strings.TrimSpace(*campaign.Spec.ShortLinkDomain)
		if !strings.Contains(raw, "://") {
			raw = "https://" + raw
		}
		if parsed, err := url.Parse(raw); err == nil && parsed.Hostname() != "" {
			host := strings.ToLower(parsed.Hostname())
			shortenerHost = &host
		}
	}
	var renderedBody, partialRenderedBody *string
	var partCount *int
	if campaign.Spec.Content != nil {
		partCount = &parts
		variableDirectLink := campaign.Spec.AdLink != nil && strings.Contains(*campaign.Spec.AdLink, "{uid}") && strings.Contains(*campaign.Spec.Content, "{YOUR_LINK}") && (campaign.Spec.ShortLinkDomain == nil || strings.TrimSpace(*campaign.Spec.ShortLinkDomain) == "")
		if variableDirectLink {
			replacement := strings.ReplaceAll(*campaign.Spec.AdLink, "{uid}", models.CampaignReviewUnknownText)
			partial := buildCampaignTestMessageBody(campaign.Spec.Platform, campaign.Spec.Content, &replacement)
			partialRenderedBody = &partial
			input.PreparationDiagnostics = append(input.PreparationDiagnostics, models.CampaignReviewStageError{Code: campaignReviewRenderedBodyDiagnosticCode, Message: "The direct destination contains a recipient-specific value"})
		} else {
			renderedBody = &body
		}
	}
	input.ReviewType = "regular"
	input.RenderedBody = renderedBody
	input.PartialRenderedBody = partialRenderedBody
	input.DestinationTemplate = campaign.Spec.AdLink
	input.ShortenerHost = shortenerHost
	input.PartCount = partCount
	input.CampaignID = campaign.ID
	input.CampaignUUID = campaign.UUID.String()
	input.CustomerID = campaign.CustomerID
	input.BundleID = campaign.BundleID
	input.Platform = campaign.Spec.Platform
	input.Phase = campaign.Phase
	input.TargetingMethod = campaign.Spec.EffectiveAudienceTargetingMethod()
	input.Title = campaignReviewText(campaign.Spec.Title)
	input.Content = campaignReviewText(campaign.Spec.Content)
	input.AdLink = campaign.Spec.AdLink
	input.Level1 = campaign.Spec.Level1
	input.Level2s = campaign.Spec.Level2s
	input.Level3s = campaign.Spec.Level3s
	input.Tags = campaign.Spec.Tags
	input.ScheduleAt = campaign.Spec.ScheduleAt
	input.NumAudience = campaign.NumAudience
	input.Budget = campaign.Spec.Budget
	return input
}

// reviewInput freezes the campaign facts a stage may inspect. The account type
// comes from the customer because pricing depends on it, and totalCost is
// supplied by the caller because campaigns persist neither.
func (s *CampaignReviewFlowImpl) reviewInput(
	ctx context.Context,
	campaign *models.Campaign,
	totalCost uint64,
) (models.CampaignReviewInput, error) {
	customer, customerErr := getCustomer(ctx, s.customerRepo, campaign.CustomerID)
	input := campaignReviewCampaignFacts(campaign)
	if customerErr != nil {
		input.PreparationDiagnostics = append(
			[]models.CampaignReviewStageError{{Code: campaignReviewAccountDiagnosticCode, Message: "Owning account could not be loaded"}},
			input.PreparationDiagnostics...,
		)
	}
	var lineFactor, segmentFactor *float64
	if s.priceFacts != nil {
		lineFactor, segmentFactor = s.priceFacts(ctx, campaign.ID)
	}
	accountUUID := ""
	if customer.UUID != uuid.Nil {
		accountUUID = customer.UUID.String()
	}
	if input.DestinationTemplate != nil {
		destination, err := url.Parse(strings.TrimSpace(*input.DestinationTemplate))
		if err == nil && (destination.Scheme == "http" || destination.Scheme == "https") {
			host := strings.TrimSuffix(strings.ToLower(destination.Hostname()), ".")
			for brand, hosts := range s.brandDomains {
				if slices.Contains(hosts, host) {
					input.DestinationPolicyBrands = append(input.DestinationPolicyBrands, brand)
				}
			}
			slices.Sort(input.DestinationPolicyBrands)
		}
	}
	input.PolicyVersion = s.policyVersion
	input.LinePriceFactor = lineFactor
	input.SegmentFactor = segmentFactor
	input.AccountUUID = accountUUID
	input.TotalCost = totalCost
	input.AccountType = customer.AccountType.TypeName
	return input, nil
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

// prepareCampaignReviewMessage uses the same fixed-width short code as billing
// and the same message body builder used by test delivery.
func prepareCampaignReviewMessage(platform string, content, destination, shortDomain *string) (string, int) {
	var replacement *string
	if hasCampaignAdLink(destination) {
		value := *destination
		if shortDomain != nil && strings.TrimSpace(*shortDomain) != "" {
			value = buildCampaignShortLink(*shortDomain, "123456")
		}
		replacement = &value
	}
	body := buildCampaignTestMessageBody(platform, content, replacement)
	parts, _ := (&CampaignFlowImpl{}).messageParts(content, destination, shortDomain, platform)
	return body, int(parts)
}
