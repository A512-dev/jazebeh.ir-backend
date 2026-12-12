package businessflow

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
)

type campaignReviewAdminRepositoryStub struct {
	repository.CampaignReviewRepository
	review    *models.CampaignReview
	err       error
	summaries map[uint]models.CampaignReviewSummary
}

func (r *campaignReviewAdminRepositoryStub) ByCampaignID(context.Context, uint) (*models.CampaignReview, error) {
	return r.review, r.err
}

func (r *campaignReviewAdminRepositoryStub) SummariesByCampaignIDs(
	_ context.Context,
	ids []uint,
) (map[uint]models.CampaignReviewSummary, error) {
	result := make(map[uint]models.CampaignReviewSummary, len(ids))
	for _, id := range ids {
		if summary, ok := r.summaries[id]; ok {
			result[id] = summary
		}
	}
	return result, r.err
}

func TestCampaignReviewAdminStatusDistinguishesMissingProcessingLegacyAndFinal(t *testing.T) {
	processing := models.CampaignReviewSummary{Progress: models.CampaignReviewProgressProcessing}
	legacy := models.CampaignReviewSummary{Progress: models.CampaignReviewProgressManualReview}
	approved := models.CampaignReviewSummary{
		Progress:    models.CampaignReviewProgressApproved,
		FinalResult: reviewAdminStringPtr(models.CampaignReviewFinalResultApproved),
	}
	suspicious := models.CampaignReviewSummary{
		Progress:    models.CampaignReviewProgressManualReview,
		FinalResult: reviewAdminStringPtr(models.CampaignReviewFinalResultSuspicious),
	}
	checks := []struct {
		name string
		got  string
		want string
	}{
		{name: "missing", got: campaignReviewSummaryDTO(1, nil, true).Status, want: "missing"},
		{name: "unavailable", got: campaignReviewSummaryDTO(1, nil, false).Status, want: "unavailable"},
		{name: "processing", got: campaignReviewAdminStatus(processing.Progress, processing.FinalResult), want: "processing"},
		{name: "legacy", got: campaignReviewAdminStatus(legacy.Progress, legacy.FinalResult), want: "legacy"},
		{name: "approved", got: campaignReviewAdminStatus(approved.Progress, approved.FinalResult), want: "approved"},
		{name: "suspicious", got: campaignReviewAdminStatus(suspicious.Progress, suspicious.FinalResult), want: "suspicious"},
	}
	for _, check := range checks {
		t.Run(check.name, func(t *testing.T) {
			if check.got != check.want {
				t.Fatalf("status = %q, want %q", check.got, check.want)
			}
		})
	}
}

func TestGetCampaignReviewReturnsCriteriaAndSanitizedDiagnostics(t *testing.T) {
	campaign := previewTestCampaign()
	decision := models.ReviewUnconfigured
	secretDiagnostic := "provider failed at /private/bundle with token secret-value"
	snapshot, err := json.Marshal(models.CampaignReviewInput{
		PolicyVersion: "policy-v7",
		PreparationDiagnostics: []models.CampaignReviewStageError{{
			Code: "ACCOUNT_UNAVAILABLE", Message: secretDiagnostic,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	criteria, err := json.Marshal([]models.CampaignReviewCriterion{{
		Code: "A01", Source: "ai", Status: "matched", Description: "Prohibited content",
		Evidence: "specific evidence", Points: 2,
	}})
	if err != nil {
		t.Fatal(err)
	}
	review := &models.CampaignReview{
		ID: 31, CampaignID: campaign.ID, Progress: models.CampaignReviewProgressManualReview,
		InputSnapshot: snapshot, InputHash: strings.Repeat("a", 64),
		FinalResult:      reviewAdminStringPtr(models.CampaignReviewFinalResultSuspicious),
		FinalExplanation: reviewAdminStringPtr("The campaign requires manual review."),
		TotalPoints:      reviewAdminIntPtr(2), ScoreComplete: reviewAdminBoolPtr(true), Criteria: criteria,
		AlgorithmicDecision:     &decision,
		AlgorithmicErrorCode:    reviewAdminStringPtr("AI_CONFIGURATION_INVALID"),
		AlgorithmicErrorMessage: &secretDiagnostic,
		AIProviderResponse:      reviewAdminStringPtr("provider-secret-response-id"),
		CreatedAt:               time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC),
		UpdatedAt:               time.Date(2026, 12, 12, 10, 1, 0, 0, time.UTC),
	}
	subject := &AdminCampaignFlowImpl{
		campaignRepo: &previewTestCampaignRepo{campaign: &campaign},
		reviewRepo:   &campaignReviewAdminRepositoryStub{review: review},
	}
	detail, err := subject.GetCampaignReview(context.Background(), campaign.ID)
	if err != nil {
		t.Fatalf("GetCampaignReview() error = %v", err)
	}
	if detail.Status != "suspicious" || detail.Classification != models.CampaignReviewClassificationSuspicious {
		t.Fatalf("review status/classification = %q/%q", detail.Status, detail.Classification)
	}
	if detail.PolicyVersion != "policy-v7" || len(detail.Criteria) != 1 || detail.Criteria[0].Evidence != "specific evidence" {
		t.Fatalf("review policy/criteria = %q/%+v", detail.PolicyVersion, detail.Criteria)
	}
	if detail.Algorithmic == nil || detail.Algorithmic.Error == nil || detail.Algorithmic.Error.Message == secretDiagnostic {
		t.Fatalf("technical diagnostic was not safely projected: %+v", detail.Algorithmic)
	}
	encoded, err := json.Marshal(detail)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "secret-value") || strings.Contains(string(encoded), "provider-secret-response-id") || strings.Contains(string(encoded), "specific evidence") == false {
		t.Fatalf("detail JSON leaked diagnostics, omitted evidence, or exposed provider data: %s", encoded)
	}
}

func TestGetCampaignReviewRepresentsMissingReviewExplicitly(t *testing.T) {
	campaign := previewTestCampaign()
	subject := &AdminCampaignFlowImpl{
		campaignRepo: &previewTestCampaignRepo{campaign: &campaign},
		reviewRepo:   &campaignReviewAdminRepositoryStub{err: repository.ErrCampaignReviewNotFound},
	}
	detail, err := subject.GetCampaignReview(context.Background(), campaign.ID)
	if err != nil {
		t.Fatalf("GetCampaignReview() error = %v", err)
	}
	if detail.Status != "missing" || detail.ReviewID != nil || len(detail.Criteria) != 0 {
		t.Fatalf("missing review detail = %+v", detail)
	}
}

func reviewAdminStringPtr(value string) *string { return &value }
func reviewAdminIntPtr(value int) *int          { return &value }
func reviewAdminBoolPtr(value bool) *bool       { return &value }
