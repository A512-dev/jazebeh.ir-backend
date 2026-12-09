package businessflow

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/app/services"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
	"github.com/amirphl/Yamata-no-Orochi/utils"
	"github.com/google/uuid"
)

func TestCampaignReviewFlowStopsAfterAnAlgorithmicMiss(t *testing.T) {
	campaign := campaignReviewTestCampaign(models.CampaignStatusWaitingForApproval)
	engine := &campaignReviewTestRatingEngine{
		result: models.CampaignReviewAlgorithmicResult{Decision: models.ReviewUnconfigured},
	}
	reviewer := &campaignReviewTestAIReviewer{
		result: models.CampaignReviewAIResult{Decision: models.ReviewPass},
	}
	flow, reviewRepo, _ := newCampaignReviewTestFlow(campaign, engine, reviewer)

	review, err := flow.ReviewFinalizedCampaign(context.Background(), campaign, 1500)
	if err != nil {
		t.Fatalf("ReviewFinalizedCampaign() error = %v", err)
	}
	if reviewRepo.created == nil {
		t.Fatal("the review row was not created")
	}
	if review.Progress != models.CampaignReviewProgressManualReview {
		t.Fatalf("Progress = %q, want %q", review.Progress, models.CampaignReviewProgressManualReview)
	}
	if review.CurrentStage != nil {
		t.Fatalf("CurrentStage = %v, want nil", review.CurrentStage)
	}
	if review.CompletedAt == nil {
		t.Fatal("CompletedAt was not recorded")
	}
	if reviewer.calls != 0 {
		t.Fatalf("AI stage calls = %d, want 0: the AI stage must wait for an explicit algorithmic pass", reviewer.calls)
	}
	if review.AIDecision != nil {
		t.Fatalf("AIDecision = %v, want nil", review.AIDecision)
	}
	if reviewRepo.updates < 2 {
		t.Fatalf("updates = %d, want the stage and the outcome persisted", reviewRepo.updates)
	}
}

func TestCampaignReviewFlowStopsAfterAnAIMiss(t *testing.T) {
	campaign := campaignReviewTestCampaign(models.CampaignStatusWaitingForApproval)
	engine := &campaignReviewTestRatingEngine{result: models.CampaignReviewAlgorithmicResult{Decision: models.ReviewPass}}
	reviewer := &campaignReviewTestAIReviewer{
		result: models.CampaignReviewAIResult{Decision: models.ReviewSuspicious, Explanation: "ad text promises impossible returns"},
	}
	flow, _, _ := newCampaignReviewTestFlow(campaign, engine, reviewer)
	approver := &campaignReviewTestApprover{}
	flow.SetApprover(approver)

	review, err := flow.ReviewFinalizedCampaign(context.Background(), campaign, 1500)
	if err != nil {
		t.Fatalf("ReviewFinalizedCampaign() error = %v", err)
	}
	if reviewer.calls != 1 {
		t.Fatalf("AI stage calls = %d, want 1", reviewer.calls)
	}
	if review.Progress != models.CampaignReviewProgressManualReview {
		t.Fatalf("Progress = %q, want %q", review.Progress, models.CampaignReviewProgressManualReview)
	}
	if review.AIDecision == nil || *review.AIDecision != models.ReviewSuspicious {
		t.Fatalf("AIDecision = %v, want suspicious", review.AIDecision)
	}
	if approver.calls != 0 {
		t.Fatalf("approver calls = %d, want 0", approver.calls)
	}
}

func TestCampaignReviewFlowDoesNotApproveWithoutAnApprover(t *testing.T) {
	campaign := campaignReviewTestCampaign(models.CampaignStatusWaitingForApproval)
	engine := &campaignReviewTestRatingEngine{result: models.CampaignReviewAlgorithmicResult{Decision: models.ReviewPass}}
	reviewer := &campaignReviewTestAIReviewer{result: models.CampaignReviewAIResult{Decision: models.ReviewPass}}
	flow, _, campaignRepo := newCampaignReviewTestFlow(campaign, engine, reviewer)

	review, err := flow.ReviewFinalizedCampaign(context.Background(), campaign, 1500)
	if err != nil {
		t.Fatalf("ReviewFinalizedCampaign() error = %v", err)
	}
	if review.Progress != models.CampaignReviewProgressManualReview {
		t.Fatalf("Progress = %q, want %q", review.Progress, models.CampaignReviewProgressManualReview)
	}
	if campaignRepo.byIDCalls != 1 {
		t.Fatalf("campaign re-reads = %d, want the gate to re-read the campaign", campaignRepo.byIDCalls)
	}
}

func TestCampaignReviewFlowApprovesEligibleCampaign(t *testing.T) {
	campaign := campaignReviewTestCampaign(models.CampaignStatusWaitingForApproval)
	engine := &campaignReviewTestRatingEngine{result: models.CampaignReviewAlgorithmicResult{Decision: models.ReviewPass}}
	reviewer := &campaignReviewTestAIReviewer{result: models.CampaignReviewAIResult{Decision: models.ReviewPass}}
	flow, _, _ := newCampaignReviewTestFlow(campaign, engine, reviewer)
	approver := &campaignReviewTestApprover{}
	flow.SetApprover(approver)

	review, err := flow.ReviewFinalizedCampaign(context.Background(), campaign, 1500)
	if err != nil {
		t.Fatalf("ReviewFinalizedCampaign() error = %v", err)
	}
	if review.Progress != models.CampaignReviewProgressApproved {
		t.Fatalf("Progress = %q, want %q", review.Progress, models.CampaignReviewProgressApproved)
	}
	if approver.calls != 1 {
		t.Fatalf("approver calls = %d, want 1", approver.calls)
	}
	if approver.campaign == nil || approver.campaign.ID != campaign.ID {
		t.Fatalf("approver campaign = %+v, want campaign %d", approver.campaign, campaign.ID)
	}
	if approver.review != review {
		t.Fatal("the approver did not receive the review it is resolving")
	}
	if review.CompletedAt == nil {
		t.Fatal("CompletedAt was not recorded")
	}
}

func TestCampaignReviewFlowFallsBackToManualReviewWhenApprovalFails(t *testing.T) {
	campaign := campaignReviewTestCampaign(models.CampaignStatusWaitingForApproval)
	engine := &campaignReviewTestRatingEngine{result: models.CampaignReviewAlgorithmicResult{Decision: models.ReviewPass}}
	reviewer := &campaignReviewTestAIReviewer{result: models.CampaignReviewAIResult{Decision: models.ReviewPass}}
	flow, reviewRepo, _ := newCampaignReviewTestFlow(campaign, engine, reviewer)
	approvalErr := errors.New("wallet service unavailable")
	flow.SetApprover(&campaignReviewTestApprover{err: approvalErr})

	review, err := flow.ReviewFinalizedCampaign(context.Background(), campaign, 1500)
	if !errors.Is(err, approvalErr) {
		t.Fatalf("ReviewFinalizedCampaign() error = %v, want %v", err, approvalErr)
	}
	if review.Progress != models.CampaignReviewProgressManualReview {
		t.Fatalf("Progress = %q, want %q", review.Progress, models.CampaignReviewProgressManualReview)
	}
	if reviewRepo.lastProgress() != models.CampaignReviewProgressManualReview {
		t.Fatalf("persisted progress = %q, want %q", reviewRepo.lastProgress(), models.CampaignReviewProgressManualReview)
	}
}

func TestCampaignReviewFlowRefusesStaleInputs(t *testing.T) {
	campaign := campaignReviewTestCampaign(models.CampaignStatusWaitingForApproval)
	engine := &campaignReviewTestRatingEngine{result: models.CampaignReviewAlgorithmicResult{Decision: models.ReviewPass}}
	reviewer := &campaignReviewTestAIReviewer{result: models.CampaignReviewAIResult{Decision: models.ReviewPass}}
	flow, _, campaignRepo := newCampaignReviewTestFlow(campaign, engine, reviewer)
	approver := &campaignReviewTestApprover{}
	flow.SetApprover(approver)

	// The campaign is edited while the stages run: the gate must read the
	// current row and refuse to approve the reviewed snapshot.
	edited := campaignReviewTestCampaign(models.CampaignStatusWaitingForApproval)
	edited.Spec.Title = utils.ToPtr("Edited while the review was running")
	campaignRepo.campaign = edited

	review, err := flow.ReviewFinalizedCampaign(context.Background(), campaign, 1500)
	if err != nil {
		t.Fatalf("ReviewFinalizedCampaign() error = %v", err)
	}
	if review.Progress != models.CampaignReviewProgressManualReview {
		t.Fatalf("Progress = %q, want %q", review.Progress, models.CampaignReviewProgressManualReview)
	}
	if approver.calls != 0 {
		t.Fatalf("approver calls = %d, want 0 for stale inputs", approver.calls)
	}
}

func TestCampaignReviewFlowRefusesAChangedCampaignStatus(t *testing.T) {
	campaign := campaignReviewTestCampaign(models.CampaignStatusWaitingForApproval)
	engine := &campaignReviewTestRatingEngine{result: models.CampaignReviewAlgorithmicResult{Decision: models.ReviewPass}}
	reviewer := &campaignReviewTestAIReviewer{result: models.CampaignReviewAIResult{Decision: models.ReviewPass}}
	flow, _, campaignRepo := newCampaignReviewTestFlow(campaign, engine, reviewer)
	approver := &campaignReviewTestApprover{}
	flow.SetApprover(approver)

	campaignRepo.campaign = campaignReviewTestCampaign(models.CampaignStatusApproved)

	review, err := flow.ReviewFinalizedCampaign(context.Background(), campaign, 1500)
	if err != nil {
		t.Fatalf("ReviewFinalizedCampaign() error = %v", err)
	}
	if review.Progress != models.CampaignReviewProgressManualReview {
		t.Fatalf("Progress = %q, want %q", review.Progress, models.CampaignReviewProgressManualReview)
	}
	if approver.calls != 0 {
		t.Fatalf("approver calls = %d, want 0", approver.calls)
	}
}

func TestCampaignReviewFlowRecordsStageFailures(t *testing.T) {
	stageErr := errors.New("stage exploded")

	t.Run("a failing algorithmic stage never approves", func(t *testing.T) {
		campaign := campaignReviewTestCampaign(models.CampaignStatusWaitingForApproval)
		engine := &campaignReviewTestRatingEngine{
			result: models.CampaignReviewAlgorithmicResult{Decision: models.ReviewPass},
			err:    stageErr,
		}
		reviewer := &campaignReviewTestAIReviewer{result: models.CampaignReviewAIResult{Decision: models.ReviewPass}}
		flow, _, _ := newCampaignReviewTestFlow(campaign, engine, reviewer)

		review, err := flow.ReviewFinalizedCampaign(context.Background(), campaign, 1500)
		if err != nil {
			t.Fatalf("ReviewFinalizedCampaign() error = %v", err)
		}
		if review.AlgorithmicDecision == nil || *review.AlgorithmicDecision != models.ReviewUnconfigured {
			t.Fatalf("AlgorithmicDecision = %v, want unconfigured", review.AlgorithmicDecision)
		}
		if review.AlgorithmicErrorCode == nil || *review.AlgorithmicErrorCode != campaignReviewAlgorithmicFailureCode {
			t.Fatalf("AlgorithmicErrorCode = %v, want %q", review.AlgorithmicErrorCode, campaignReviewAlgorithmicFailureCode)
		}
		if reviewer.calls != 0 {
			t.Fatalf("AI stage calls = %d, want 0", reviewer.calls)
		}
		if review.Progress != models.CampaignReviewProgressManualReview {
			t.Fatalf("Progress = %q, want %q", review.Progress, models.CampaignReviewProgressManualReview)
		}
	})

	t.Run("a failing AI stage never approves", func(t *testing.T) {
		campaign := campaignReviewTestCampaign(models.CampaignStatusWaitingForApproval)
		engine := &campaignReviewTestRatingEngine{result: models.CampaignReviewAlgorithmicResult{Decision: models.ReviewPass}}
		reviewer := &campaignReviewTestAIReviewer{
			result: models.CampaignReviewAIResult{Decision: models.ReviewPass},
			err:    stageErr,
		}
		flow, _, _ := newCampaignReviewTestFlow(campaign, engine, reviewer)
		approver := &campaignReviewTestApprover{}
		flow.SetApprover(approver)

		review, err := flow.ReviewFinalizedCampaign(context.Background(), campaign, 1500)
		if err != nil {
			t.Fatalf("ReviewFinalizedCampaign() error = %v", err)
		}
		if review.AIDecision == nil || *review.AIDecision != models.ReviewUnconfigured {
			t.Fatalf("AIDecision = %v, want unconfigured", review.AIDecision)
		}
		if review.AIErrorCode == nil || *review.AIErrorCode != campaignReviewAIFailureCode {
			t.Fatalf("AIErrorCode = %v, want %q", review.AIErrorCode, campaignReviewAIFailureCode)
		}
		if approver.calls != 0 {
			t.Fatalf("approver calls = %d, want 0", approver.calls)
		}
		if review.Progress != models.CampaignReviewProgressManualReview {
			t.Fatalf("Progress = %q, want %q", review.Progress, models.CampaignReviewProgressManualReview)
		}
	})
}

func TestCampaignReviewFlowReusesAnExistingReview(t *testing.T) {
	campaign := campaignReviewTestCampaign(models.CampaignStatusWaitingForApproval)
	engine := &campaignReviewTestRatingEngine{result: models.CampaignReviewAlgorithmicResult{Decision: models.ReviewPass}}
	reviewer := &campaignReviewTestAIReviewer{result: models.CampaignReviewAIResult{Decision: models.ReviewPass}}
	flow, reviewRepo, _ := newCampaignReviewTestFlow(campaign, engine, reviewer)
	existing, err := models.NewCampaignReview(models.CampaignReviewInput{
		CampaignID: campaign.ID,
		Title:      "Already reviewed",
	}, utils.UTCNow())
	if err != nil {
		t.Fatalf("NewCampaignReview() error = %v", err)
	}
	reviewRepo.createErr = repository.ErrCampaignReviewAlreadyExists
	reviewRepo.stored = existing

	review, err := flow.ReviewFinalizedCampaign(context.Background(), campaign, 1500)
	if err != nil {
		t.Fatalf("ReviewFinalizedCampaign() error = %v", err)
	}
	if review != existing {
		t.Fatalf("ReviewFinalizedCampaign() review = %+v, want the existing row", review)
	}
	if engine.calls != 0 || reviewer.calls != 0 {
		t.Fatalf("stage calls = %d/%d, want 0/0 for an existing review", engine.calls, reviewer.calls)
	}
	if reviewRepo.updates != 0 {
		t.Fatalf("updates = %d, want 0 for an existing review", reviewRepo.updates)
	}
}

func TestCampaignReviewFlowRejectsUnreviewableCampaigns(t *testing.T) {
	waiting := campaignReviewTestCampaign(models.CampaignStatusWaitingForApproval)
	engine := &campaignReviewTestRatingEngine{result: models.CampaignReviewAlgorithmicResult{Decision: models.ReviewPass}}
	reviewer := &campaignReviewTestAIReviewer{result: models.CampaignReviewAIResult{Decision: models.ReviewPass}}

	t.Run("missing campaign", func(t *testing.T) {
		flow, reviewRepo, _ := newCampaignReviewTestFlow(waiting, engine, reviewer)
		if _, err := flow.ReviewFinalizedCampaign(context.Background(), nil, 1500); !errors.Is(err, ErrCampaignNotFound) {
			t.Fatalf("error = %v, want ErrCampaignNotFound", err)
		}
		if reviewRepo.created != nil {
			t.Fatal("an unreviewable campaign must not create a review row")
		}
	})

	t.Run("campaign that is not waiting for approval", func(t *testing.T) {
		flow, reviewRepo, _ := newCampaignReviewTestFlow(waiting, engine, reviewer)
		approved := campaignReviewTestCampaign(models.CampaignStatusApproved)
		if _, err := flow.ReviewFinalizedCampaign(context.Background(), approved, 1500); !errors.Is(err, ErrCampaignNotWaitingForApproval) {
			t.Fatalf("error = %v, want ErrCampaignNotWaitingForApproval", err)
		}
		if reviewRepo.created != nil {
			t.Fatal("a campaign that is not waiting for approval must not create a review row")
		}
	})

	t.Run("missing customer", func(t *testing.T) {
		flow, reviewRepo, _ := newCampaignReviewTestFlow(waiting, engine, reviewer)
		flow.customerRepo = &campaignReviewTestCustomerRepository{}
		if _, err := flow.ReviewFinalizedCampaign(context.Background(), waiting, 1500); !errors.Is(err, ErrCustomerNotFound) {
			t.Fatalf("error = %v, want ErrCustomerNotFound", err)
		}
		if reviewRepo.created != nil {
			t.Fatal("a campaign without a customer must not create a review row")
		}
	})

	t.Run("unwired flow", func(t *testing.T) {
		flow := NewCampaignReviewFlow(nil, nil, nil, nil, nil).(*CampaignReviewFlowImpl)
		if _, err := flow.ReviewFinalizedCampaign(context.Background(), waiting, 1500); !errors.Is(err, ErrCampaignReviewUnavailable) {
			t.Fatalf("error = %v, want ErrCampaignReviewUnavailable", err)
		}
	})
}

func TestCampaignReviewFlowFreezesTheReviewedInput(t *testing.T) {
	campaign := campaignReviewTestCampaign(models.CampaignStatusWaitingForApproval)
	campaign.BundleID = utils.ToPtr(uint(31))
	campaign.NumAudience = utils.ToPtr(uint64(1200))
	campaign.Spec.ScheduleAt = utils.ToPtr(time.Date(2026, 7, 8, 9, 10, 11, 0, time.UTC))
	campaign.Spec.AudienceTargetingMethod = utils.ToPtr(models.CampaignAudienceTargetingExcel)
	campaign.Spec.Tags = []string{"tag-a", "tag-b"}
	engine := &campaignReviewTestRatingEngine{result: models.CampaignReviewAlgorithmicResult{Decision: models.ReviewUnconfigured}}
	reviewer := &campaignReviewTestAIReviewer{result: models.CampaignReviewAIResult{Decision: models.ReviewPass}}
	flow, reviewRepo, _ := newCampaignReviewTestFlow(campaign, engine, reviewer)

	if _, err := flow.ReviewFinalizedCampaign(context.Background(), campaign, 4321); err != nil {
		t.Fatalf("ReviewFinalizedCampaign() error = %v", err)
	}
	if reviewRepo.created == nil {
		t.Fatal("the review row was not created")
	}

	var snapshot models.CampaignReviewInput
	if err := json.Unmarshal(reviewRepo.created.InputSnapshot, &snapshot); err != nil {
		t.Fatalf("InputSnapshot is not valid JSON: %v", err)
	}
	if snapshot.CampaignID != campaign.ID || snapshot.CampaignUUID != campaign.UUID.String() {
		t.Fatalf("snapshot identity = %d/%q, want %d/%q",
			snapshot.CampaignID, snapshot.CampaignUUID, campaign.ID, campaign.UUID.String())
	}
	if snapshot.CustomerID != campaign.CustomerID || snapshot.BundleID == nil || *snapshot.BundleID != *campaign.BundleID {
		t.Fatalf("snapshot customer/bundle = %d/%v, want %d/%v",
			snapshot.CustomerID, snapshot.BundleID, campaign.CustomerID, campaign.BundleID)
	}
	if snapshot.Title != *campaign.Spec.Title || snapshot.Content != *campaign.Spec.Content {
		t.Fatalf("snapshot title/content = %q/%q, want %q/%q",
			snapshot.Title, snapshot.Content, *campaign.Spec.Title, *campaign.Spec.Content)
	}
	if snapshot.Platform != campaign.Spec.Platform || snapshot.Phase != campaign.Phase {
		t.Fatalf("snapshot platform/phase = %q/%q, want %q/%q",
			snapshot.Platform, snapshot.Phase, campaign.Spec.Platform, campaign.Phase)
	}
	if snapshot.TargetingMethod != models.CampaignAudienceTargetingExcel {
		t.Fatalf("snapshot targeting method = %q, want %q", snapshot.TargetingMethod, models.CampaignAudienceTargetingExcel)
	}
	if snapshot.TotalCost != 4321 {
		t.Fatalf("snapshot total cost = %d, want 4321", snapshot.TotalCost)
	}
	if snapshot.AccountType != models.AccountTypeIndividual {
		t.Fatalf("snapshot account type = %q, want %q", snapshot.AccountType, models.AccountTypeIndividual)
	}
	if snapshot.NumAudience == nil || *snapshot.NumAudience != *campaign.NumAudience {
		t.Fatalf("snapshot num audience = %v, want %v", snapshot.NumAudience, campaign.NumAudience)
	}
	if snapshot.ScheduleAt == nil || !snapshot.ScheduleAt.Equal(*campaign.Spec.ScheduleAt) {
		t.Fatalf("snapshot schedule = %v, want %v", snapshot.ScheduleAt, campaign.Spec.ScheduleAt)
	}
	if len(snapshot.Tags) != len(campaign.Spec.Tags) {
		t.Fatalf("snapshot tags = %v, want %v", snapshot.Tags, campaign.Spec.Tags)
	}

	wantHash, err := snapshot.Hash()
	if err != nil {
		t.Fatalf("snapshot Hash() error = %v", err)
	}
	if reviewRepo.created.InputHash != wantHash {
		t.Fatalf("InputHash = %q, want the hash of the frozen snapshot %q", reviewRepo.created.InputHash, wantHash)
	}
}

func newCampaignReviewTestFlow(
	campaign *models.Campaign,
	engine services.CampaignRatingEngine,
	reviewer services.CampaignReviewAIReviewer,
) (*CampaignReviewFlowImpl, *campaignReviewTestReviewRepository, *campaignReviewTestCampaignRepository) {
	campaignRepo := &campaignReviewTestCampaignRepository{campaign: campaign}
	reviewRepo := &campaignReviewTestReviewRepository{}
	customer := campaignReviewTestCustomer()
	flow := NewCampaignReviewFlow(
		campaignRepo,
		&campaignReviewTestCustomerRepository{customer: &customer},
		reviewRepo,
		engine,
		reviewer,
	).(*CampaignReviewFlowImpl)
	return flow, reviewRepo, campaignRepo
}

func campaignReviewTestCampaign(status models.CampaignStatus) *models.Campaign {
	title := "Sample campaign"
	content := "Sample campaign content"
	adLink := "https://example.com/campaign"
	budget := uint64(500000)
	return &models.Campaign{
		ID:         41,
		UUID:       uuid.MustParse("1f0f5e1c-0000-0000-0000-000000000041"),
		CustomerID: 9,
		Status:     status,
		Phase:      models.CampaignPhaseTest,
		Spec: models.CampaignSpec{
			Title:    &title,
			Content:  &content,
			AdLink:   &adLink,
			Budget:   &budget,
			Platform: models.CampaignPlatformSMS,
		},
	}
}

func campaignReviewTestCustomer() models.Customer {
	return models.Customer{
		ID:          9,
		IsActive:    utils.ToPtr(true),
		AccountType: models.AccountType{TypeName: models.AccountTypeIndividual},
	}
}

type campaignReviewTestCampaignRepository struct {
	repository.CampaignRepository
	campaign  *models.Campaign
	err       error
	byIDCalls int
}

func (r *campaignReviewTestCampaignRepository) ByID(context.Context, uint) (*models.Campaign, error) {
	r.byIDCalls++
	return r.campaign, r.err
}

type campaignReviewTestCustomerRepository struct {
	repository.CustomerRepository
	customer *models.Customer
	err      error
}

func (r *campaignReviewTestCustomerRepository) ByID(context.Context, uint) (*models.Customer, error) {
	return r.customer, r.err
}

type campaignReviewTestReviewRepository struct {
	repository.CampaignReviewRepository
	created   *models.CampaignReview
	updates   int
	progress  []models.CampaignReviewProgress
	createErr error
	stored    *models.CampaignReview
}

func (r *campaignReviewTestReviewRepository) Create(_ context.Context, review *models.CampaignReview) error {
	if r.createErr != nil {
		return r.createErr
	}
	snapshot := *review
	r.created = &snapshot
	return nil
}

func (r *campaignReviewTestReviewRepository) Update(_ context.Context, review *models.CampaignReview) error {
	r.updates++
	r.progress = append(r.progress, review.Progress)
	return nil
}

func (r *campaignReviewTestReviewRepository) ByCampaignID(context.Context, uint) (*models.CampaignReview, error) {
	return r.stored, nil
}

// lastProgress reports the progress written by the most recent Update.
func (r *campaignReviewTestReviewRepository) lastProgress() models.CampaignReviewProgress {
	if len(r.progress) == 0 {
		return ""
	}
	return r.progress[len(r.progress)-1]
}

type campaignReviewTestRatingEngine struct {
	result models.CampaignReviewAlgorithmicResult
	err    error
	calls  int
}

func (e *campaignReviewTestRatingEngine) Evaluate(
	context.Context,
	models.CampaignReviewInput,
) (models.CampaignReviewAlgorithmicResult, error) {
	e.calls++
	return e.result, e.err
}

type campaignReviewTestAIReviewer struct {
	result models.CampaignReviewAIResult
	err    error
	calls  int
}

func (r *campaignReviewTestAIReviewer) Review(
	context.Context,
	models.CampaignReviewInput,
) (models.CampaignReviewAIResult, error) {
	r.calls++
	return r.result, r.err
}

type campaignReviewTestApprover struct {
	campaign *models.Campaign
	review   *models.CampaignReview
	err      error
	calls    int
}

func (a *campaignReviewTestApprover) ApproveReviewedCampaign(
	_ context.Context,
	campaign *models.Campaign,
	review *models.CampaignReview,
) error {
	a.calls++
	a.campaign = campaign
	a.review = review
	return a.err
}
