package businessflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/app/services"
	"github.com/amirphl/Yamata-no-Orochi/config"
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
		result: campaignReviewTestAIPass(),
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
	engine := &campaignReviewTestRatingEngine{result: campaignReviewTestCodePass()}
	reviewer := &campaignReviewTestAIReviewer{
		result: models.CampaignReviewAIResult{
			Findings:       campaignReviewTestFindings("A02", "election"),
			Decision:       models.ReviewSuspicious,
			Classification: models.ReviewSuspicious.Classification(),
			Explanation:    "A02: مورد مشکوک شناسایی شد.",
		},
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
	engine := &campaignReviewTestRatingEngine{result: campaignReviewTestCodePass()}
	reviewer := &campaignReviewTestAIReviewer{result: campaignReviewTestAIPass()}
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
	engine := &campaignReviewTestRatingEngine{result: campaignReviewTestCodePass()}
	reviewer := &campaignReviewTestAIReviewer{result: campaignReviewTestAIPass()}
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
	engine := &campaignReviewTestRatingEngine{result: campaignReviewTestCodePass()}
	reviewer := &campaignReviewTestAIReviewer{result: campaignReviewTestAIPass()}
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
	engine := &campaignReviewTestRatingEngine{result: campaignReviewTestCodePass()}
	reviewer := &campaignReviewTestAIReviewer{result: campaignReviewTestAIPass()}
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
	engine := &campaignReviewTestRatingEngine{result: campaignReviewTestCodePass()}
	reviewer := &campaignReviewTestAIReviewer{result: campaignReviewTestAIPass()}
	flow, _, campaignRepo := newCampaignReviewTestFlow(campaign, engine, reviewer)
	approver := &campaignReviewTestApprover{}
	flow.SetApprover(approver)

	campaignRepo.campaign = campaignReviewTestCampaign(models.CampaignStatusApproved)

	review, err := flow.ReviewFinalizedCampaign(context.Background(), campaign, 1500)
	if err != nil {
		t.Fatalf("ReviewFinalizedCampaign() error = %v", err)
	}
	if review.Progress != models.CampaignReviewProgressSuperseded {
		t.Fatalf("Progress = %q, want %q", review.Progress, models.CampaignReviewProgressSuperseded)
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
			result: campaignReviewTestCodePass(),
			err:    stageErr,
		}
		reviewer := &campaignReviewTestAIReviewer{result: campaignReviewTestAIPass()}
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
		engine := &campaignReviewTestRatingEngine{result: campaignReviewTestCodePass()}
		reviewer := &campaignReviewTestAIReviewer{
			result: campaignReviewTestAIPass(),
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
	engine := &campaignReviewTestRatingEngine{result: campaignReviewTestCodePass()}
	reviewer := &campaignReviewTestAIReviewer{result: campaignReviewTestAIPass()}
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

func TestCampaignReviewFlowPersistsAuthoritativeOutcome(t *testing.T) {
	campaign := campaignReviewTestCampaign(models.CampaignStatusWaitingForApproval)
	engine := &campaignReviewTestRatingEngine{
		result: campaignReviewTestCodePass(campaignReviewTestCriterion("S01", "matched", 1)),
	}
	reviewer := &campaignReviewTestAIReviewer{result: campaignReviewTestAIPass()}
	flow, _, _ := newCampaignReviewTestFlow(campaign, engine, reviewer)
	approver := &campaignReviewTestApprover{}
	flow.SetApprover(approver)

	review, err := flow.ReviewFinalizedCampaign(context.Background(), campaign, 1500)
	if err != nil {
		t.Fatalf("ReviewFinalizedCampaign() error = %v", err)
	}
	if review.FinalResult == nil || *review.FinalResult != models.CampaignReviewFinalResultApproved {
		t.Fatalf("FinalResult = %v, want approved", review.FinalResult)
	}
	if review.TotalPoints == nil || *review.TotalPoints != 1 || review.ScoreComplete == nil || !*review.ScoreComplete {
		t.Fatalf("points/completeness = %v/%v, want 1/true", review.TotalPoints, review.ScoreComplete)
	}
	if review.FinalExplanation == nil || *review.FinalExplanation == "" {
		t.Fatal("FinalExplanation was not persisted")
	}
	if review.Progress != models.CampaignReviewProgressApproved || approver.calls != 1 {
		t.Fatalf("progress/approver = %q/%d, want approved/1", review.Progress, approver.calls)
	}
	if got := review.Classification(); got != models.CampaignReviewClassificationNotSuspicious {
		t.Fatalf("classification = %q, want not suspicious", got)
	}
	var criteria []models.CampaignReviewCriterion
	if err := json.Unmarshal(review.Criteria, &criteria); err != nil {
		t.Fatalf("Criteria is not valid JSON: %v", err)
	}
	assertCampaignReviewCriterion(t, criteria, "S01", "matched", 1)
	assertCampaignReviewCriterion(t, criteria, "A01", "clear", 0)
	assertCampaignReviewCriterion(t, criteria, "S03", "clear", 0)
	assertCampaignReviewCriterion(t, criteria, "S04", "clear", 0)
}

func TestCampaignReviewFlowCombinedPointsBlockApproval(t *testing.T) {
	campaign := campaignReviewTestCampaign(models.CampaignStatusWaitingForApproval)
	engine := &campaignReviewTestRatingEngine{
		result: campaignReviewTestCodePass(campaignReviewTestCriterion("S02", "matched", 2)),
	}
	reviewer := &campaignReviewTestAIReviewer{result: models.CampaignReviewAIResult{
		Findings: campaignReviewTestFindingsForBrands(nil, nil, true, "", ""),
		Decision: models.ReviewPass,
	}}
	flow, _, _ := newCampaignReviewTestFlow(campaign, engine, reviewer)
	approver := &campaignReviewTestApprover{}
	flow.SetApprover(approver)

	review, err := flow.ReviewFinalizedCampaign(context.Background(), campaign, 1500)
	if err != nil {
		t.Fatalf("ReviewFinalizedCampaign() error = %v", err)
	}
	if reviewer.calls != 1 {
		t.Fatalf("AI calls = %d, want 1", reviewer.calls)
	}
	if review.FinalResult == nil || *review.FinalResult != models.CampaignReviewFinalResultSuspicious {
		t.Fatalf("FinalResult = %v, want suspicious", review.FinalResult)
	}
	if review.TotalPoints == nil || *review.TotalPoints != 5 {
		t.Fatalf("TotalPoints = %v, want 5", review.TotalPoints)
	}
	if review.ScoreComplete == nil || !*review.ScoreComplete {
		t.Fatal("ScoreComplete = false, want true")
	}
	if review.Progress != models.CampaignReviewProgressManualReview || approver.calls != 0 {
		t.Fatalf("progress/approver = %q/%d, want manual_review/0", review.Progress, approver.calls)
	}
}

func TestCampaignReviewFlowMakesNoAICallAfterImmediateCodeMatch(t *testing.T) {
	campaign := campaignReviewTestCampaign(models.CampaignStatusWaitingForApproval)
	engine := &campaignReviewTestRatingEngine{
		result: campaignReviewTestCodePass(campaignReviewTestCriterion("R05", "matched", 0)),
	}
	reviewer := &campaignReviewTestAIReviewer{result: campaignReviewTestAIPass()}
	flow, _, _ := newCampaignReviewTestFlow(campaign, engine, reviewer)
	approver := &campaignReviewTestApprover{}
	flow.SetApprover(approver)

	review, err := flow.ReviewFinalizedCampaign(context.Background(), campaign, 1500)
	if err != nil {
		t.Fatalf("ReviewFinalizedCampaign() error = %v", err)
	}
	if reviewer.calls != 0 {
		t.Fatalf("AI calls = %d, want 0 after an immediate code match", reviewer.calls)
	}
	if review.FinalResult == nil || *review.FinalResult != models.CampaignReviewFinalResultSuspicious {
		t.Fatalf("FinalResult = %v, want suspicious", review.FinalResult)
	}
	if review.Progress != models.CampaignReviewProgressManualReview || approver.calls != 0 {
		t.Fatalf("progress/approver = %q/%d, want manual_review/0", review.Progress, approver.calls)
	}
	var criteria []models.CampaignReviewCriterion
	if err := json.Unmarshal(review.Criteria, &criteria); err != nil {
		t.Fatal(err)
	}
	assertCampaignReviewCriterion(t, criteria, "R05", "matched", 0)
	assertCampaignReviewCriterion(t, criteria, "A01", "not_evaluated", 0)
}

func TestCampaignReviewFlowMakesNoAICallAtCodeScoreThree(t *testing.T) {
	campaign := campaignReviewTestCampaign(models.CampaignStatusWaitingForApproval)
	engine := &campaignReviewTestRatingEngine{
		result: campaignReviewTestCodePass(
			campaignReviewTestCriterion("S01", "matched", 1),
			campaignReviewTestCriterion("S02", "matched", 2),
		),
	}
	reviewer := &campaignReviewTestAIReviewer{result: campaignReviewTestAIPass()}
	flow, _, _ := newCampaignReviewTestFlow(campaign, engine, reviewer)

	review, err := flow.ReviewFinalizedCampaign(context.Background(), campaign, 1500)
	if err != nil {
		t.Fatalf("ReviewFinalizedCampaign() error = %v", err)
	}
	if reviewer.calls != 0 {
		t.Fatalf("AI calls = %d, want 0 at a code score of 3", reviewer.calls)
	}
	if review.FinalResult == nil || *review.FinalResult != models.CampaignReviewFinalResultSuspicious {
		t.Fatalf("FinalResult = %v, want suspicious", review.FinalResult)
	}
}

func TestCampaignReviewFlowRecordsAIFailureAsTechnicalSuspicion(t *testing.T) {
	campaign := campaignReviewTestCampaign(models.CampaignStatusWaitingForApproval)
	engine := &campaignReviewTestRatingEngine{
		result: campaignReviewTestCodePass(campaignReviewTestCriterion("S01", "matched", 1)),
	}
	reviewer := &campaignReviewTestAIReviewer{
		result: models.CampaignReviewAIResult{
			Findings: campaignReviewTestFindings("", ""),
			Decision: models.ReviewPass,
		},
		err: errors.New("provider unavailable"),
	}
	flow, _, _ := newCampaignReviewTestFlow(campaign, engine, reviewer)
	approver := &campaignReviewTestApprover{}
	flow.SetApprover(approver)

	review, err := flow.ReviewFinalizedCampaign(context.Background(), campaign, 1500)
	if err != nil {
		t.Fatalf("ReviewFinalizedCampaign() error = %v", err)
	}
	if review.FinalResult == nil || *review.FinalResult != models.CampaignReviewFinalResultSuspicious {
		t.Fatalf("FinalResult = %v, want technical suspicious", review.FinalResult)
	}
	if review.TotalPoints == nil || *review.TotalPoints != 1 {
		t.Fatalf("TotalPoints = %v, want only the code point", review.TotalPoints)
	}
	if review.ScoreComplete == nil || *review.ScoreComplete {
		t.Fatal("ScoreComplete = true, want false for an AI failure")
	}
	if review.AIDecision == nil || *review.AIDecision != models.ReviewUnconfigured {
		t.Fatalf("AIDecision = %v, want unconfigured", review.AIDecision)
	}
	if review.AIErrorCode == nil || *review.AIErrorCode != campaignReviewAIFailureCode {
		t.Fatalf("AIErrorCode = %v, want %q", review.AIErrorCode, campaignReviewAIFailureCode)
	}
	if review.FinalExplanation == nil || !strings.Contains(*review.FinalExplanation, "AI stage failed") {
		t.Fatalf("FinalExplanation = %v, want a technical reason", review.FinalExplanation)
	}
	if review.Progress != models.CampaignReviewProgressManualReview || approver.calls != 0 {
		t.Fatalf("progress/approver = %q/%d, want manual_review/0", review.Progress, approver.calls)
	}
	var criteria []models.CampaignReviewCriterion
	if err := json.Unmarshal(review.Criteria, &criteria); err != nil {
		t.Fatal(err)
	}
	assertCampaignReviewCriterion(t, criteria, "S01", "matched", 1)
	for _, code := range []string{"A01", "A02", "A03", "S03", "S04"} {
		assertCampaignReviewCriterion(t, criteria, code, "unavailable", 0)
	}
}

func TestCampaignReviewFlowRejectsUnreviewableCampaigns(t *testing.T) {
	waiting := campaignReviewTestCampaign(models.CampaignStatusWaitingForApproval)
	engine := &campaignReviewTestRatingEngine{result: campaignReviewTestCodePass()}
	reviewer := &campaignReviewTestAIReviewer{result: campaignReviewTestAIPass()}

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
		localEngine := &campaignReviewTestRatingEngine{result: campaignReviewTestCodePass()}
		localReviewer := &campaignReviewTestAIReviewer{result: campaignReviewTestAIPass()}
		flow, reviewRepo, _ := newCampaignReviewTestFlow(waiting, localEngine, localReviewer)
		flow.customerRepo = &campaignReviewTestCustomerRepository{}
		if _, err := flow.ReviewFinalizedCampaign(context.Background(), waiting, 1500); err != nil {
			t.Fatal(err)
		}
		if reviewRepo.created == nil {
			t.Fatal("independent review facts must be recorded")
		}
		var input models.CampaignReviewInput
		if err := json.Unmarshal(reviewRepo.created.InputSnapshot, &input); err != nil {
			t.Fatal(err)
		}
		if input.AccountUUID != "" || input.RenderedBody == nil || len(input.PreparationDiagnostics) == 0 {
			t.Fatalf("input = %+v", input)
		}
		if localEngine.calls != 1 || localReviewer.calls != 0 {
			t.Fatalf("engine calls=%d AI calls=%d", localEngine.calls, localReviewer.calls)
		}
	})

	t.Run("unwired flow", func(t *testing.T) {
		flow := NewCampaignReviewFlow(nil, nil, nil, nil, nil).(*CampaignReviewFlowImpl)
		if _, err := flow.ReviewFinalizedCampaign(context.Background(), waiting, 1500); !errors.Is(err, ErrCampaignReviewUnavailable) {
			t.Fatalf("error = %v, want ErrCampaignReviewUnavailable", err)
		}
	})
}

func TestCampaignReviewFlowMissingEngineUsesUnconfiguredPolicy(t *testing.T) {
	flow := NewCampaignReviewFlow(nil, nil, nil, nil, nil).(*CampaignReviewFlowImpl)
	result, err := flow.algorithmic.Evaluate(context.Background(), models.CampaignReviewInput{})
	if err != nil {
		t.Fatal(err)
	}
	if result.DeterministicComplete || result.Decision == models.ReviewPass {
		t.Fatalf("missing policy must not pass review: %+v", result)
	}
}

func TestCampaignReviewFlowFreezesTheReviewedInput(t *testing.T) {
	campaign := campaignReviewTestCampaign(models.CampaignStatusWaitingForApproval)
	campaign.BundleID = utils.ToPtr(uint(31))
	campaign.NumAudience = utils.ToPtr(uint64(1200))
	campaign.Spec.ScheduleAt = utils.ToPtr(time.Date(2026, 7, 8, 9, 10, 11, 0, time.UTC))
	campaign.Spec.AudienceTargetingMethod = utils.ToPtr(models.CampaignAudienceTargetingExcel)
	campaign.Spec.Tags = []string{"tag-a", "tag-b"}
	engine := &campaignReviewTestRatingEngine{result: models.CampaignReviewAlgorithmicResult{Decision: models.ReviewUnconfigured}}
	reviewer := &campaignReviewTestAIReviewer{result: campaignReviewTestAIPass()}
	flow, reviewRepo, _ := newCampaignReviewTestFlow(campaign, engine, reviewer)
	flow.SetReviewFactSources(&config.CampaignReviewPolicy{Version: "policy-v1"}, nil)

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
	if snapshot.ReviewType != "regular" || snapshot.AccountUUID != campaignReviewTestCustomer().UUID.String() || snapshot.RenderedBody == nil || snapshot.PartCount == nil || snapshot.DestinationTemplate == nil {
		t.Fatalf("missing prepared review facts: %+v", snapshot)
	}
	if snapshot.PolicyVersion != "policy-v1" {
		t.Fatalf("snapshot policy version = %q, want policy-v1", snapshot.PolicyVersion)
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

func campaignReviewTestCodePass(criteria ...models.CampaignReviewCriterion) models.CampaignReviewAlgorithmicResult {
	result := models.CampaignReviewAlgorithmicResult{
		Decision:              models.ReviewPass,
		Classification:        models.ReviewPass.Classification(),
		DeterministicComplete: true,
		AIEligible:            true,
	}
	for _, criterion := range criteria {
		result.Criteria = append(result.Criteria, criterion)
		if criterion.Status == "matched" {
			result.Points += criterion.Points
		}
	}
	return result
}

func campaignReviewTestFindings(matchedCode, evidence string) *models.CampaignReviewAIFindings {
	return campaignReviewTestFindingsForBrands([]string{"Acme"}, []string{"Acme"}, false, matchedCode, evidence)
}

func campaignReviewTestFindingsForBrands(
	mentioned []string,
	destinationBrands []string,
	relationshipUnknown bool,
	matchedCode string,
	evidence string,
) *models.CampaignReviewAIFindings {
	explanation := "موردی شناسایی نشد."
	detections := make([]models.CampaignReviewAIDetection, 0, 3)
	for _, code := range []string{"A01", "A02", "A03"} {
		detection := models.CampaignReviewAIDetection{Code: code}
		if code == matchedCode {
			detection.Matched = true
			detection.Evidence = evidence
			explanation = code + ": مورد مشکوک شناسایی شد."
		}
		detections = append(detections, detection)
	}
	return &models.CampaignReviewAIFindings{
		ContractVersion: "campaign-review-ai-findings-v1",
		Detections:      detections,
		Brands: models.CampaignReviewAIBrands{
			Mentioned:           mentioned,
			DestinationBrands:   destinationBrands,
			RelationshipUnknown: relationshipUnknown,
		},
		Explanation: explanation,
	}
}

func campaignReviewTestAIPass() models.CampaignReviewAIResult {
	findings := campaignReviewTestFindings("", "")
	return models.CampaignReviewAIResult{
		Findings:       findings,
		Decision:       models.ReviewPass,
		Classification: models.ReviewPass.Classification(),
		Explanation:    findings.Explanation,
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
	flow.brandDomains = map[string][]string{"acme": {"example.com"}}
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
		UUID:        uuid.MustParse("1f0f5e1c-0000-0000-0000-000000000009"),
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
	created          *models.CampaignReview
	updates          int
	progress         []models.CampaignReviewProgress
	approvalProgress []models.CampaignReviewApprovalProgress
	createErr        error
	claimErr         error
	claimResult      *bool
	claimCalls       int
	failErr          error
	failResult       *bool
	failCalls        int
	stored           *models.CampaignReview
	failed           *models.CampaignReview
	guardTerminal    bool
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
	if r.guardTerminal && r.stored != nil && r.stored.Progress.Terminal() && review.Progress != r.stored.Progress {
		return fmt.Errorf(
			"%w: campaign %d is %s",
			models.ErrCampaignReviewClosed,
			review.CampaignID,
			r.stored.Progress,
		)
	}
	r.updates++
	r.progress = append(r.progress, review.Progress)
	if review.ApprovalProgress != nil {
		r.approvalProgress = append(r.approvalProgress, *review.ApprovalProgress)
	}
	return nil
}

func (r *campaignReviewTestReviewRepository) ClaimApproval(_ context.Context, _ uint, _ time.Time) (bool, error) {
	r.claimCalls++
	if r.claimErr != nil {
		return false, r.claimErr
	}
	if r.claimResult != nil {
		return *r.claimResult, nil
	}
	return true, nil
}

func (r *campaignReviewTestReviewRepository) FailApproval(_ context.Context, campaignID uint, at time.Time) (bool, error) {
	r.failCalls++
	if r.failErr != nil {
		return false, r.failErr
	}
	if r.failResult != nil && !*r.failResult {
		return false, nil
	}
	r.progress = append(r.progress, models.CampaignReviewProgressManualReview)
	r.approvalProgress = append(r.approvalProgress, models.CampaignReviewApprovalFailed)
	completedAt := at.UTC()
	approval := models.CampaignReviewApprovalFailed
	r.failed = &models.CampaignReview{
		CampaignID:       campaignID,
		Progress:         models.CampaignReviewProgressManualReview,
		ApprovalProgress: &approval,
		CompletedAt:      &completedAt,
	}
	return true, nil
}

func (r *campaignReviewTestReviewRepository) ByCampaignID(context.Context, uint) (*models.CampaignReview, error) {
	if r.stored != nil {
		return r.stored, nil
	}
	return r.failed, nil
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

func TestPrepareCampaignReviewMessageUsesDeliveryAndBillingRules(t *testing.T) {
	content := strings.Repeat("ا", 55) + "{YOUR_LINK}"
	destination := "https://example.com/customer/{uid}"
	domain := "jzbe.ir"
	body, parts := prepareCampaignReviewMessage(models.CampaignPlatformSMS, &content, &destination, &domain)
	want := strings.Repeat("ا", 55) + "jzbe.ir/123456\nلغو۱۱"
	if body != want {
		t.Fatalf("body = %q, want %q", body, want)
	}
	if parts != 2 {
		t.Fatalf("parts = %d, want 2", parts)
	}
}

func TestCampaignReviewRenderedBodyPartCountUsesExactBody(t *testing.T) {
	cases := []struct {
		name     string
		platform string
		body     string
		want     int
	}{
		{name: "sms single part boundary", platform: models.CampaignPlatformSMS, body: strings.Repeat("a", 70), want: 1},
		{name: "sms first concatenated part", platform: models.CampaignPlatformSMS, body: strings.Repeat("a", 71), want: 2},
		{name: "sms exact two parts", platform: models.CampaignPlatformSMS, body: strings.Repeat("a", 132), want: 2},
		{name: "sms third part", platform: models.CampaignPlatformSMS, body: strings.Repeat("a", 133), want: 3},
		{name: "non sms", platform: models.CampaignPlatformBale, body: strings.Repeat("a", 1000), want: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := campaignReviewRenderedBodyPartCount(tc.platform, tc.body); got != tc.want {
				t.Fatalf("part count = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestReviewInputKeepsAvailablePricingFacts(t *testing.T) {
	campaign := campaignReviewTestCampaign(models.CampaignStatusWaitingForApproval)
	flow, _, _ := newCampaignReviewTestFlow(campaign, nil, nil)
	line, segment := 1.5, 1.0
	flow.SetReviewFactSources(&config.CampaignReviewPolicy{Version: "policy-v1"}, func(context.Context, uint) (*float64, *float64) { return &line, &segment })
	input, err := flow.reviewInput(context.Background(), campaign, 10)
	if err != nil {
		t.Fatal(err)
	}
	if input.PolicyVersion != "policy-v1" || input.LinePriceFactor == nil || *input.LinePriceFactor != 1.5 || input.SegmentFactor == nil || *input.SegmentFactor != 1 {
		t.Fatalf("facts = %+v", input)
	}
}

type reviewPriceTransactionRepo struct {
	repository.TransactionRepository
	line, segment *float64
	err           error
}

func (r reviewPriceTransactionRepo) CampaignBilledPriceFactors(_ context.Context, campaignID uint) (*float64, *float64, error) {
	if campaignID != 41 {
		return nil, nil, errors.New("wrong campaign ID")
	}
	return r.line, r.segment, r.err
}
func TestReviewPriceFactsUseFinalizationMetadata(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		line, segment         *float64
		failure               bool
		wantLine, wantSegment bool
	}{
		{"both", floatPtr(1.5), floatPtr(1), false, true, true},
		{"partial", floatPtr(1.5), nil, false, true, false},
		{"invalid", nil, nil, false, false, false},
		{"malformed", nil, nil, false, false, false},
		{"repository failure", floatPtr(1.5), floatPtr(1), true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := reviewPriceTransactionRepo{line: tc.line, segment: tc.segment}
			if tc.failure {
				repo.err = errors.New("unavailable")
			}
			flow := &CampaignFlowImpl{transactionRepo: repo}
			line, segment := flow.ReviewBilledFactors(context.Background(), 41)
			if (line != nil) != tc.wantLine || (segment != nil) != tc.wantSegment {
				t.Fatalf("line=%v segment=%v", line, segment)
			}
		})
	}
}

func TestReviewInputMarksVariableDirectLinkBodyUnavailable(t *testing.T) {
	campaign := campaignReviewTestCampaign(models.CampaignStatusWaitingForApproval)
	content := "Offer {YOUR_LINK}"
	destination := "https://example.com/customer/{uid}"
	campaign.Spec.Content = &content
	campaign.Spec.AdLink = &destination
	campaign.Spec.ShortLinkDomain = nil
	flow, _, _ := newCampaignReviewTestFlow(campaign, nil, nil)
	input, err := flow.reviewInput(context.Background(), campaign, 10)
	if err != nil {
		t.Fatal(err)
	}
	if input.RenderedBody != nil || input.PartialRenderedBody == nil || !strings.Contains(*input.PartialRenderedBody, models.CampaignReviewUnknownText) || input.PartCount == nil || len(input.PreparationDiagnostics) == 0 {
		t.Fatalf("input = %+v", input)
	}
}

func TestReviewMessageBillingPartBoundaries(t *testing.T) {
	for _, tc := range []struct{ length, parts int }{{64, 1}, {65, 2}, {126, 2}, {127, 3}, {192, 3}, {193, 4}} {
		t.Run(fmt.Sprint(tc.length), func(t *testing.T) {
			content := strings.Repeat("ا", tc.length)
			body, parts := prepareCampaignReviewMessage(models.CampaignPlatformSMS, &content, nil, nil)
			if parts != tc.parts || !strings.HasSuffix(body, "\nلغو۱۱") {
				t.Fatalf("parts=%d body=%q", parts, body)
			}
		})
	}
}

func TestPartialReviewBodyPreservesLiteralUIDInContent(t *testing.T) {
	campaign := campaignReviewTestCampaign(models.CampaignStatusWaitingForApproval)
	content := "literal {uid} {YOUR_LINK}"
	destination := "https://evil.example/customer/{uid}"
	campaign.Spec.Content = &content
	campaign.Spec.AdLink = &destination
	campaign.Spec.ShortLinkDomain = nil
	flow, _, _ := newCampaignReviewTestFlow(campaign, nil, nil)
	input, err := flow.reviewInput(context.Background(), campaign, 10)
	if err != nil {
		t.Fatal(err)
	}
	if input.PartialRenderedBody == nil || *input.PartialRenderedBody != "literal {uid} https://evil.example/customer/"+models.CampaignReviewUnknownText+"\nلغو۱۱" {
		t.Fatalf("partial body = %v", input.PartialRenderedBody)
	}
}

func TestCampaignReviewFlowRecordsApprovalFailure(t *testing.T) {
	campaign := campaignReviewTestCampaign(models.CampaignStatusWaitingForApproval)
	engine := &campaignReviewTestRatingEngine{result: campaignReviewTestCodePass()}
	reviewer := &campaignReviewTestAIReviewer{result: campaignReviewTestAIPass()}
	flow, reviewRepo, _ := newCampaignReviewTestFlow(campaign, engine, reviewer)
	approvalErr := errors.New("approval transaction failed")
	approver := &campaignReviewTestApprover{err: approvalErr}
	flow.SetApprover(approver)

	review, err := flow.ReviewFinalizedCampaign(context.Background(), campaign, 1500)
	if !errors.Is(err, approvalErr) {
		t.Fatalf("ReviewFinalizedCampaign() error = %v, want approval failure", err)
	}
	if approver.calls != 1 || reviewRepo.claimCalls != 1 {
		t.Fatalf("approver calls = %d, approval claims = %d; want 1 each", approver.calls, reviewRepo.claimCalls)
	}
	if review.Progress != models.CampaignReviewProgressManualReview {
		t.Fatalf("Progress = %q, want manual_review", review.Progress)
	}
	if review.ApprovalProgress == nil || *review.ApprovalProgress != models.CampaignReviewApprovalFailed {
		t.Fatalf("ApprovalProgress = %v, want failed", review.ApprovalProgress)
	}
}

func TestCampaignReviewFlowDoesNotRepeatAnExistingApprovalClaim(t *testing.T) {
	campaign := campaignReviewTestCampaign(models.CampaignStatusWaitingForApproval)
	engine := &campaignReviewTestRatingEngine{result: campaignReviewTestCodePass()}
	reviewer := &campaignReviewTestAIReviewer{result: campaignReviewTestAIPass()}
	flow, reviewRepo, _ := newCampaignReviewTestFlow(campaign, engine, reviewer)
	approver := &campaignReviewTestApprover{}
	flow.SetApprover(approver)
	claimFailed := false
	inProgress := models.CampaignReviewApprovalInProgress
	reviewRepo.claimResult = &claimFailed
	reviewRepo.stored = &models.CampaignReview{
		CampaignID:       campaign.ID,
		Progress:         models.CampaignReviewProgressProcessing,
		ApprovalProgress: &inProgress,
	}

	_, err := flow.ReviewFinalizedCampaign(context.Background(), campaign, 1500)
	if !errors.Is(err, ErrCampaignReviewApprovalInProgress) {
		t.Fatalf("ReviewFinalizedCampaign() error = %v, want ErrCampaignReviewApprovalInProgress", err)
	}
	if approver.calls != 0 {
		t.Fatalf("approver calls = %d, want 0 when another claim owns approval", approver.calls)
	}
}

func TestCampaignReviewFlowReusesAnAlreadyApprovedReviewAfterLostClaim(t *testing.T) {
	campaign := campaignReviewTestCampaign(models.CampaignStatusWaitingForApproval)
	engine := &campaignReviewTestRatingEngine{result: campaignReviewTestCodePass()}
	reviewer := &campaignReviewTestAIReviewer{result: campaignReviewTestAIPass()}
	flow, reviewRepo, _ := newCampaignReviewTestFlow(campaign, engine, reviewer)
	approver := &campaignReviewTestApprover{}
	flow.SetApprover(approver)
	claimFailed := false
	approved := models.CampaignReviewApprovalApproved
	reviewRepo.claimResult = &claimFailed
	reviewRepo.stored = &models.CampaignReview{
		CampaignID:       campaign.ID,
		Progress:         models.CampaignReviewProgressApproved,
		ApprovalProgress: &approved,
	}

	review, err := flow.ReviewFinalizedCampaign(context.Background(), campaign, 1500)
	if err != nil {
		t.Fatalf("ReviewFinalizedCampaign() error = %v", err)
	}
	if review.Progress != models.CampaignReviewProgressApproved {
		t.Fatalf("Progress = %q, want approved", review.Progress)
	}
	if approver.calls != 0 {
		t.Fatalf("approver calls = %d, want 0 for an already approved review", approver.calls)
	}
}

func TestCampaignReviewFlowPreservesATerminalReviewAfterApprovalFailure(t *testing.T) {
	campaign := campaignReviewTestCampaign(models.CampaignStatusWaitingForApproval)
	engine := &campaignReviewTestRatingEngine{result: campaignReviewTestCodePass()}
	reviewer := &campaignReviewTestAIReviewer{result: campaignReviewTestAIPass()}
	flow, reviewRepo, _ := newCampaignReviewTestFlow(campaign, engine, reviewer)
	approvalErr := errors.New("campaign was resolved elsewhere")
	approver := &campaignReviewTestApprover{err: approvalErr}
	flow.SetApprover(approver)
	cannotFail := false
	reviewRepo.failResult = &cannotFail
	reviewRepo.stored = &models.CampaignReview{
		CampaignID: campaign.ID,
		Progress:   models.CampaignReviewProgressSuperseded,
	}

	review, err := flow.ReviewFinalizedCampaign(context.Background(), campaign, 1500)
	if !errors.Is(err, approvalErr) {
		t.Fatalf("ReviewFinalizedCampaign() error = %v, want approval failure", err)
	}
	if reviewRepo.failCalls != 1 {
		t.Fatalf("failure attempts = %d, want 1", reviewRepo.failCalls)
	}
	if review.Progress != models.CampaignReviewProgressSuperseded {
		t.Fatalf("Progress = %q, want the terminal superseded state preserved", review.Progress)
	}
}

func TestCampaignReviewFlowAdoptsATerminalReviewInsteadOfRevertingIt(t *testing.T) {
	campaign := campaignReviewTestCampaign(models.CampaignStatusWaitingForApproval)
	flow, reviewRepo, _ := newCampaignReviewTestFlow(campaign, nil, nil)
	input, err := flow.reviewInput(context.Background(), campaign, 1500)
	if err != nil {
		t.Fatalf("reviewInput() error = %v", err)
	}
	review, err := models.NewCampaignReview(input, time.Now().UTC())
	if err != nil {
		t.Fatalf("NewCampaignReview() error = %v", err)
	}
	superseded := models.CampaignReviewProgressSuperseded
	reviewRepo.guardTerminal = true
	reviewRepo.stored = &models.CampaignReview{
		CampaignID: campaign.ID,
		Progress:   superseded,
	}

	if err := flow.requireManualReview(context.Background(), review); err != nil {
		t.Fatalf("requireManualReview() error = %v", err)
	}
	if review.Progress != superseded {
		t.Fatalf("Progress = %q, want the administrator's %s", review.Progress, superseded)
	}
}

func TestCampaignReviewFlowRecordFinalResultAdoptsATerminalReview(t *testing.T) {
	campaign := campaignReviewTestCampaign(models.CampaignStatusWaitingForApproval)
	flow, reviewRepo, _ := newCampaignReviewTestFlow(campaign, nil, nil)
	input, err := flow.reviewInput(context.Background(), campaign, 1500)
	if err != nil {
		t.Fatalf("reviewInput() error = %v", err)
	}
	review, err := models.NewCampaignReview(input, time.Now().UTC())
	if err != nil {
		t.Fatalf("NewCampaignReview() error = %v", err)
	}
	superseded := models.CampaignReviewProgressSuperseded
	reviewRepo.guardTerminal = true
	reviewRepo.stored = &models.CampaignReview{
		CampaignID: campaign.ID,
		Progress:   superseded,
	}

	approved, err := flow.recordFinalResult(
		context.Background(),
		review,
		input,
		campaignReviewTestCodePass(),
		models.CampaignReviewAIResult{},
		false,
	)
	if err != nil {
		t.Fatalf("recordFinalResult() error = %v", err)
	}
	if approved {
		t.Fatal("recordFinalResult() approved a campaign that an administrator already resolved")
	}
	if review.Progress != superseded {
		t.Fatalf("Progress = %q, want the administrator's %s", review.Progress, superseded)
	}
}

func TestCampaignReviewFlowDoesNotOverwriteAnAdministratorApproval(t *testing.T) {
	campaign := campaignReviewTestCampaign(models.CampaignStatusWaitingForApproval)
	flow, reviewRepo, _ := newCampaignReviewTestFlow(campaign, nil, nil)
	input, err := flow.reviewInput(context.Background(), campaign, 1500)
	if err != nil {
		t.Fatalf("reviewInput() error = %v", err)
	}
	review, err := models.NewCampaignReview(input, time.Now().UTC())
	if err != nil {
		t.Fatalf("NewCampaignReview() error = %v", err)
	}
	approved := models.CampaignReviewProgressApproved
	reviewRepo.guardTerminal = true
	reviewRepo.stored = &models.CampaignReview{
		CampaignID: campaign.ID,
		Progress:   approved,
	}

	if err := flow.supersedeReview(context.Background(), review); err != nil {
		t.Fatalf("supersedeReview() error = %v", err)
	}
	if review.Progress != approved {
		t.Fatalf("Progress = %q, want the administrator's %s", review.Progress, approved)
	}
}

func TestPrepareFinalizedReviewFreezesPolicyBeforeEvaluation(t *testing.T) {
	campaign := campaignReviewTestCampaign(models.CampaignStatusWaitingForApproval)
	engine := &campaignReviewTestRatingEngine{result: campaignReviewTestCodePass()}
	flow, repo, _ := newCampaignReviewTestFlow(campaign, engine, &campaignReviewTestAIReviewer{result: campaignReviewTestAIPass()})
	flow.SetReviewFactSources(&config.CampaignReviewPolicy{Version: "test", BrandDomains: map[string][]string{"acme": {"example.com"}, "unrelated": {"other.example"}}}, nil)
	run, err := flow.PrepareFinalizedCampaignReview(context.Background(), campaign, 1500)
	if err != nil || run == nil || repo.created == nil || engine.calls != 0 {
		t.Fatalf("preparation: stored=%v calls=%d err=%v", repo.created != nil, engine.calls, err)
	}
	var snapshot models.CampaignReviewInput
	if err := json.Unmarshal(repo.created.InputSnapshot, &snapshot); err != nil {
		t.Fatal(err)
	}
	if len(snapshot.DestinationPolicyBrands) != 1 || snapshot.DestinationPolicyBrands[0] != "acme" {
		t.Fatalf("frozen policy brands: %v", snapshot.DestinationPolicyBrands)
	}
	_, err = run(context.Background())
	if err != nil || engine.calls != 1 {
		t.Fatalf("post-commit work: calls=%d err=%v", engine.calls, err)
	}
}
