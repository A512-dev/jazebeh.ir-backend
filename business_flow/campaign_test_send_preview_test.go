package businessflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/config"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
	"github.com/google/uuid"
)

func previewTestCampaign() models.Campaign {
	content := "Test {YOUR_LINK}"
	campaign := models.Campaign{
		UUID:       uuid.New(),
		CustomerID: 5,
		Status:     models.CampaignStatusInProgress,
		Spec: models.CampaignSpec{
			Platform: models.CampaignPlatformSMS,
			Content:  &content,
		},
	}
	campaign.ID = 42
	return campaign
}

func TestPreviewPricingUsesCurrentLineAndSmartTargetingFactor(t *testing.T) {
	campaign := previewTestCampaign()
	line := "10001"
	method := models.CampaignAudienceTargetingSmart
	campaign.Spec.LineNumber = &line
	campaign.Spec.AudienceTargetingMethod = &method
	subject := &CampaignFlowImpl{lineNumberRepo: &previewTestLineNumberRepo{line: &models.LineNumber{
		LineNumber: line, PriceFactor: 1.5, IsActive: previewTestBoolPtr(true),
	}}}
	lineFactor, segmentFactor := subject.reviewPreviewPricingFactors(context.Background(), &campaign)
	if lineFactor == nil || *lineFactor != 1.5 || segmentFactor == nil || *segmentFactor != 1 {
		t.Fatalf("preview pricing factors = %v, %v; want 1.5, 1", lineFactor, segmentFactor)
	}
	campaign.Spec.Platform = models.CampaignPlatformRubika
	lineFactor, segmentFactor = subject.reviewPreviewPricingFactors(context.Background(), &campaign)
	if lineFactor != nil || segmentFactor == nil || *segmentFactor != 1 {
		t.Fatalf("messenger preview factors = %v, %v; want nil, 1", lineFactor, segmentFactor)
	}
}

func previewTestAttempt(t *testing.T, campaign models.Campaign, fingerprint string) *models.CampaignReviewPreviewAttempt {
	t.Helper()
	preparation, err := json.Marshal(campaignTestPreviewPreparation{Body: "approved body"})
	if err != nil {
		t.Fatalf("encode preparation: %v", err)
	}
	return &models.CampaignReviewPreviewAttempt{
		ID:               77,
		CampaignID:       campaign.ID,
		CustomerID:       campaign.CustomerID,
		IdempotencyKey:   "key-1",
		Recipient:        "989121234567",
		InputFingerprint: fingerprint,
		Preparation:      preparation,
		PreparationState: models.CampaignReviewPreviewPreparationCompleted,
		ReviewState:      models.CampaignReviewPreviewReviewCompleted,
		FinalResult:      previewTestStringPtr(models.CampaignReviewFinalResultApproved),
		ScoreComplete:    previewTestBoolPtr(true),
		DeliveryState:    models.CampaignReviewPreviewDeliveryAccepted,
	}
}

func previewTestPendingCampaignTestAttempt(campaign models.Campaign, key string) *models.CampaignReviewPreviewAttempt {
	return &models.CampaignReviewPreviewAttempt{
		ID:               77,
		CampaignID:       campaign.ID,
		CustomerID:       campaign.CustomerID,
		IdempotencyKey:   key,
		Recipient:        "989121234567",
		InputFingerprint: strings.Repeat("c", 64),
		PreparationState: models.CampaignReviewPreviewPreparationPending,
		ReviewState:      models.CampaignReviewPreviewReviewPending,
		DeliveryState:    models.CampaignReviewPreviewDeliveryNotStarted,
	}
}

func previewTestStringPtr(value string) *string { return &value }
func previewTestBoolPtr(value bool) *bool       { return &value }

func previewTestError(t *testing.T, err error) *CampaignTestPreviewError {
	t.Helper()
	var previewErr *CampaignTestPreviewError
	if !errors.As(err, &previewErr) {
		t.Fatalf("error %v is not a CampaignTestPreviewError", err)
	}
	return previewErr
}

func TestCampaignTestPreviewFingerprintNormalizesRecipientAndDetectsEdits(t *testing.T) {
	campaign := previewTestCampaign()
	normalized, err := normalizeOTPMobile("+989121234567")
	if err != nil {
		t.Fatalf("normalize recipient: %v", err)
	}
	fingerprint, err := campaignTestPreviewFingerprint(&campaign, normalized)
	if err != nil {
		t.Fatalf("fingerprint: %v", err)
	}
	if len(fingerprint) != 64 {
		t.Fatalf("fingerprint length = %d, want 64", len(fingerprint))
	}

	alternate, err := normalizeOTPMobile("989121234567")
	if err != nil || alternate != normalized {
		t.Fatalf("alternate normalization = (%q, %v), want %q", alternate, err, normalized)
	}
	alternateFingerprint, err := campaignTestPreviewFingerprint(&campaign, alternate)
	if err != nil {
		t.Fatalf("alternate fingerprint: %v", err)
	}
	if alternateFingerprint != fingerprint {
		t.Fatal("equivalent recipients produced different fingerprints")
	}

	editedCampaign := campaign
	editedContent := "Edited {YOUR_LINK}"
	editedCampaign.Spec.Content = &editedContent
	editedFingerprint, err := campaignTestPreviewFingerprint(&editedCampaign, normalized)
	if err != nil {
		t.Fatalf("edited fingerprint: %v", err)
	}
	if editedFingerprint == fingerprint {
		t.Fatal("edited campaign content reused the original fingerprint")
	}

	otherCampaign := campaign
	otherCampaign.UUID = uuid.New()
	otherFingerprint, err := campaignTestPreviewFingerprint(&otherCampaign, normalized)
	if err != nil {
		t.Fatalf("other campaign fingerprint: %v", err)
	}
	if otherFingerprint == fingerprint {
		t.Fatal("different campaigns produced the same fingerprint")
	}

	recipientFingerprint, err := campaignTestPreviewFingerprint(&campaign, "989121234568")
	if err != nil {
		t.Fatalf("recipient fingerprint: %v", err)
	}
	if recipientFingerprint == fingerprint {
		t.Fatal("different recipients produced the same fingerprint")
	}
}

func TestCampaignTestPreviewGateRequiresBoundedIdempotencyKey(t *testing.T) {
	campaign := previewTestCampaign()
	subject := &CampaignFlowImpl{previewAttemptRepo: &fakeCampaignTestPreviewRepo{}}
	base := &dto.SendCampaignTestMessageRequest{
		UUID:              campaign.UUID.String(),
		CustomerID:        campaign.CustomerID,
		TargetPhoneNumber: "+989121234567",
	}

	_, err := subject.sendReviewedCampaignTestMessage(
		context.Background(), base, models.Customer{ID: campaign.CustomerID}, campaign, models.CampaignPlatformSMS, nil,
	)
	if got := previewTestError(t, err); got.Code != campaignTestPreviewKeyRequiredCode ||
		!errors.Is(err, ErrCampaignTestIdempotencyKeyRequired) {
		t.Fatalf("missing key error = %+v", got)
	}

	tooLong := *base
	tooLong.IdempotencyKey = strings.Repeat("ک", 129)
	_, err = subject.sendReviewedCampaignTestMessage(
		context.Background(), &tooLong, models.Customer{ID: campaign.CustomerID}, campaign, models.CampaignPlatformSMS, nil,
	)
	if got := previewTestError(t, err); got.Code != campaignTestPreviewKeyInvalidCode ||
		!errors.Is(err, ErrCampaignTestIdempotencyKeyRequired) {
		t.Fatalf("oversized key error = %+v", got)
	}

	// The limit is expressed in characters, not UTF-8 bytes, so a 128-character
	// non-ASCII key is accepted and replays its stored outcome.
	fingerprint, err := campaignTestPreviewFingerprint(&campaign, "989121234567")
	if err != nil {
		t.Fatalf("fingerprint: %v", err)
	}
	bounded := *base
	bounded.IdempotencyKey = strings.Repeat("ک", 128)
	boundedSubject := &CampaignFlowImpl{
		previewAttemptRepo: &fakeCampaignTestPreviewRepo{
			attempt: previewTestAttempt(t, campaign, fingerprint),
		},
	}
	response, err := boundedSubject.sendReviewedCampaignTestMessage(
		context.Background(), &bounded, models.Customer{ID: campaign.CustomerID}, campaign, models.CampaignPlatformSMS, nil,
	)
	if err != nil {
		t.Fatalf("bounded key replay: %v", err)
	}
	if response == nil || !response.Duplicate {
		t.Fatalf("bounded key response = %+v", response)
	}

	unconfigured := &CampaignFlowImpl{}
	_, err = unconfigured.sendReviewedCampaignTestMessage(
		context.Background(), base, models.Customer{ID: campaign.CustomerID}, campaign, models.CampaignPlatformSMS, nil,
	)
	if got := previewTestError(t, err); got.Code != campaignTestPreviewUnavailableCode ||
		!errors.Is(err, ErrCampaignReviewUnavailable) {
		t.Fatalf("unconfigured gate error = %+v", got)
	}
}

func TestPreviewPreparationRoundTripPreservesExactBodyAndFactors(t *testing.T) {
	link := "https://short.example/123456"
	lineFactor := 1.2
	segmentFactor := 1.1
	encoded, err := json.Marshal(campaignTestPreviewPreparation{
		Body:            "exact rendered body",
		ResolvedLink:    &link,
		LinePriceFactor: &lineFactor,
		SegmentFactor:   &segmentFactor,
	})
	if err != nil {
		t.Fatalf("encode preparation: %v", err)
	}
	preparation, err := previewPreparationFromAttempt(&models.CampaignReviewPreviewAttempt{Preparation: encoded})
	if err != nil {
		t.Fatalf("decode preparation: %v", err)
	}
	if preparation.Body != "exact rendered body" || preparation.ResolvedLink == nil || *preparation.ResolvedLink != link {
		t.Fatalf("preparation did not round-trip: %+v", preparation)
	}
	if preparation.LinePriceFactor == nil || *preparation.LinePriceFactor != lineFactor ||
		preparation.SegmentFactor == nil || *preparation.SegmentFactor != segmentFactor {
		t.Fatalf("billed factors did not round-trip: %+v", preparation)
	}

	if _, err := previewPreparationFromAttempt(&models.CampaignReviewPreviewAttempt{}); err == nil {
		t.Fatal("missing preparation must not be treated as deliverable")
	}
	if _, err := previewPreparationFromAttempt(&models.CampaignReviewPreviewAttempt{
		Preparation: []byte(`{"body":"   "}`),
	}); err == nil {
		t.Fatal("blank prepared body must not be treated as deliverable")
	}
}

func TestResolveExistingCampaignTestPreviewAttemptReturnsStoredOutcome(t *testing.T) {
	campaign := previewTestCampaign()
	fingerprint, err := campaignTestPreviewFingerprint(&campaign, "989121234567")
	if err != nil {
		t.Fatalf("fingerprint: %v", err)
	}
	subject := &CampaignFlowImpl{}

	attempt := previewTestAttempt(t, campaign, fingerprint)
	response, err := subject.resolveExistingCampaignTestPreviewAttempt(
		context.Background(), attempt, &campaign, models.CampaignPlatformSMS, "+989121234567", fingerprint, nil,
	)
	if err != nil {
		t.Fatalf("accepted attempt resolve: %v", err)
	}
	if !response.Duplicate || response.ReviewID != attempt.ID || response.ReviewResult != models.CampaignReviewFinalResultApproved {
		t.Fatalf("duplicate response = %+v", response)
	}
	if response.Delivery != "accepted" {
		t.Fatalf("duplicate delivery = %q, want accepted", response.Delivery)
	}

	conflict := previewTestAttempt(t, campaign, fingerprint)
	conflict.CampaignID++
	_, err = subject.resolveExistingCampaignTestPreviewAttempt(
		context.Background(), conflict, &campaign, models.CampaignPlatformSMS, "+989121234567", fingerprint, nil,
	)
	if got := previewTestError(t, err); got.Code != campaignTestPreviewKeyConflictCode ||
		!errors.Is(err, ErrCampaignTestIdempotencyConflict) {
		t.Fatalf("cross-campaign error = %+v", got)
	}

	changedRecipient := previewTestAttempt(t, campaign, fingerprint)
	_, err = subject.resolveExistingCampaignTestPreviewAttempt(
		context.Background(), changedRecipient, &campaign, models.CampaignPlatformSMS, "+989121234568", fingerprint, nil,
	)
	if got := previewTestError(t, err); got.Code != campaignTestPreviewKeyConflictCode {
		t.Fatalf("changed recipient error = %+v", got)
	}

	editedFingerprint := strings.Repeat("b", 64)
	_, err = subject.resolveExistingCampaignTestPreviewAttempt(
		context.Background(), previewTestAttempt(t, campaign, fingerprint), &campaign,
		models.CampaignPlatformSMS, "+989121234567", editedFingerprint, nil,
	)
	if got := previewTestError(t, err); got.Code != campaignTestPreviewKeyConflictCode {
		t.Fatalf("edited input error = %+v", got)
	}
}

func TestResolveExistingCampaignTestPreviewAttemptNeverSendsBlockedOrUncertainWork(t *testing.T) {
	campaign := previewTestCampaign()
	fingerprint, err := campaignTestPreviewFingerprint(&campaign, "989121234567")
	if err != nil {
		t.Fatalf("fingerprint: %v", err)
	}
	subject := &CampaignFlowImpl{}

	blocked := previewTestAttempt(t, campaign, fingerprint)
	blocked.FinalResult = previewTestStringPtr(models.CampaignReviewFinalResultSuspicious)
	_, err = subject.resolveExistingCampaignTestPreviewAttempt(
		context.Background(), blocked, &campaign, models.CampaignPlatformSMS, "+989121234567", fingerprint, nil,
	)
	blockedErr := previewTestError(t, err)
	if blockedErr.Code != campaignTestPreviewBlockedCode ||
		blockedErr.FinalResult != models.CampaignReviewFinalResultSuspicious ||
		!errors.Is(err, ErrCampaignTestReviewNotApproved) {
		t.Fatalf("blocked error = %+v", blockedErr)
	}

	incomplete := previewTestAttempt(t, campaign, fingerprint)
	incomplete.FinalResult = previewTestStringPtr(models.CampaignReviewFinalResultSuspicious)
	incomplete.ScoreComplete = previewTestBoolPtr(false)
	_, err = subject.resolveExistingCampaignTestPreviewAttempt(
		context.Background(), incomplete, &campaign, models.CampaignPlatformSMS, "+989121234567", fingerprint, nil,
	)
	if got := previewTestError(t, err); got.Code != campaignTestPreviewUnavailableCode {
		t.Fatalf("incomplete review error = %+v", got)
	}

	uncertain := previewTestAttempt(t, campaign, fingerprint)
	uncertain.DeliveryState = models.CampaignReviewPreviewDeliveryUncertain
	_, err = subject.resolveExistingCampaignTestPreviewAttempt(
		context.Background(), uncertain, &campaign, models.CampaignPlatformSMS, "+989121234567", fingerprint, nil,
	)
	if got := previewTestError(t, err); got.Code != campaignTestPreviewDeliveryUnsafeCode ||
		!errors.Is(err, ErrCampaignTestDeliveryUncertain) {
		t.Fatalf("uncertain delivery error = %+v", got)
	}

	claimed := previewTestAttempt(t, campaign, fingerprint)
	claimed.DeliveryState = models.CampaignReviewPreviewDeliveryClaimed
	_, err = subject.resolveExistingCampaignTestPreviewAttempt(
		context.Background(), claimed, &campaign, models.CampaignPlatformSMS, "+989121234567", fingerprint, nil,
	)
	if got := previewTestError(t, err); got.Code != campaignTestPreviewInProgressCode ||
		!errors.Is(err, ErrCampaignTestReviewInProgress) {
		t.Fatalf("claimed delivery error = %+v", got)
	}

	processing := previewTestAttempt(t, campaign, fingerprint)
	processing.ReviewState = models.CampaignReviewPreviewReviewProcessing
	_, err = subject.resolveExistingCampaignTestPreviewAttempt(
		context.Background(), processing, &campaign, models.CampaignPlatformSMS, "+989121234567", fingerprint, nil,
	)
	if got := previewTestError(t, err); got.Code != campaignTestPreviewInProgressCode {
		t.Fatalf("processing review error = %+v", got)
	}

	pendingPreparation := previewTestAttempt(t, campaign, fingerprint)
	pendingPreparation.PreparationState = models.CampaignReviewPreviewPreparationPending
	_, err = subject.resolveExistingCampaignTestPreviewAttempt(
		context.Background(), pendingPreparation, &campaign, models.CampaignPlatformSMS, "+989121234567", fingerprint, nil,
	)
	if got := previewTestError(t, err); got.Code != campaignTestPreviewInProgressCode {
		t.Fatalf("pending preparation error = %+v", got)
	}
}

func TestCampaignTestPreviewPreparationFailureNeverReviewsOrDelivers(t *testing.T) {
	campaign := previewTestCampaign()
	adLink := "https://example.com/{uid}"
	shortLinkDomain := "short.example"
	campaign.Spec.AdLink = &adLink
	campaign.Spec.ShortLinkDomain = &shortLinkDomain
	attempt := previewTestPendingCampaignTestAttempt(campaign, "preparation-failure")
	repo := &fakeCampaignTestPreviewRepo{attempt: attempt}
	subject := &CampaignFlowImpl{
		previewAttemptRepo: repo,
		shortLinkRepo:      &previewTestShortLinkRepo{err: errors.New("short-link lookup failed")},
	}

	response, err := subject.runClaimedCampaignTestPreview(
		context.Background(), attempt, campaign.CustomerID, attempt.IdempotencyKey, &campaign,
		models.CampaignPlatformSMS, "+989121234567", attempt.InputFingerprint, nil,
	)
	if response != nil {
		t.Fatalf("preparation failure response = %+v", response)
	}
	if got := previewTestError(t, err); got.Code != campaignTestPreviewPreparationCode {
		t.Fatalf("preparation failure code = %q", got.Code)
	}
	if repo.failedPreparation != 1 || repo.preparationCode != "PREPARATION_FAILED" {
		t.Fatalf("preparation failure record = %d/%q", repo.failedPreparation, repo.preparationCode)
	}
	if repo.claimReview != 0 || repo.claimDelivery != 0 || len(repo.recordedDelivery) != 0 {
		t.Fatalf(
			"preparation failure advanced state: review=%d delivery=%d recorded=%v",
			repo.claimReview, repo.claimDelivery, repo.recordedDelivery,
		)
	}
}

func TestCampaignTestPreviewReviewFailureAndInvalidResultNeverDeliver(t *testing.T) {
	cases := []struct {
		name         string
		outcome      models.CampaignReviewFinalOutcome
		reviewErr    error
		wantFailCode string
	}{
		{
			name:         "review error",
			reviewErr:    errors.New("review provider timed out"),
			wantFailCode: "REVIEW_ERROR",
		},
		{
			name: "invalid final result",
			outcome: models.CampaignReviewFinalOutcome{
				Result: "not-a-final-result", Complete: true,
			},
			wantFailCode: "REVIEW_RESULT_INVALID",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			campaign := previewTestCampaign()
			attempt := previewTestPendingCampaignTestAttempt(campaign, "review-failure")
			repo := &fakeCampaignTestPreviewRepo{attempt: attempt}
			flow := &previewTestReviewFlow{outcome: tc.outcome, err: tc.reviewErr}
			subject := &CampaignFlowImpl{previewAttemptRepo: repo, previewReviewFlow: flow}

			response, err := subject.runClaimedCampaignTestPreview(
				context.Background(), attempt, campaign.CustomerID, attempt.IdempotencyKey, &campaign,
				models.CampaignPlatformSMS, "+989121234567", attempt.InputFingerprint, nil,
			)
			if response != nil {
				t.Fatalf("review failure response = %+v", response)
			}
			if got := previewTestError(t, err); got.Code != campaignTestPreviewUnavailableCode {
				t.Fatalf("review failure code = %q", got.Code)
			}
			if flow.calls != 1 || repo.failedReview != 1 || repo.reviewCode != tc.wantFailCode {
				t.Fatalf(
					"review failure record = calls=%d failed=%d code=%q, want calls=1 failed=1 code=%q",
					flow.calls, repo.failedReview, repo.reviewCode, tc.wantFailCode,
				)
			}
			if repo.claimDelivery != 0 || len(repo.recordedDelivery) != 0 {
				t.Fatalf("review failure claimed or recorded delivery: %d/%v", repo.claimDelivery, repo.recordedDelivery)
			}
		})
	}
}

func TestCampaignTestPreviewApprovedReviewSendsExactlyOnce(t *testing.T) {
	campaign := previewTestCampaign()
	lineNumber := "10001"
	campaign.Spec.LineNumber = &lineNumber
	attempt := previewTestPendingCampaignTestAttempt(campaign, "approved-send")
	attempt.InputFingerprint, _ = campaignTestPreviewFingerprint(&campaign, attempt.Recipient)
	repo := &fakeCampaignTestPreviewRepo{attempt: attempt}
	flow := &previewTestReviewFlow{outcome: models.CampaignReviewFinalOutcome{
		Result:      models.CampaignReviewFinalResultApproved,
		Explanation: "approved",
		Complete:    true,
	}}
	campaignRepo := &previewTestCampaignRepo{campaign: &campaign}
	subject := &CampaignFlowImpl{
		campaignRepo:       campaignRepo,
		previewAttemptRepo: repo,
		previewReviewFlow:  flow,
		lineNumberRepo: &previewTestLineNumberRepo{line: &models.LineNumber{
			LineNumber:  lineNumber,
			Provider:    models.SMSProviderPayamSMS,
			PriceFactor: 1,
			IsActive:    previewTestBoolPtr(true),
		}},
		mockExternal: true,
	}

	response, err := subject.runClaimedCampaignTestPreview(
		context.Background(), attempt, campaign.CustomerID, attempt.IdempotencyKey, &campaign,
		models.CampaignPlatformSMS, "+989121234567", attempt.InputFingerprint, nil,
	)
	if err != nil {
		t.Fatalf("approved preview delivery: %v", err)
	}
	if response == nil || response.Delivery != "accepted" || response.Duplicate ||
		response.ReviewID != attempt.ID || response.ReviewResult != models.CampaignReviewFinalResultApproved {
		t.Fatalf("approved preview response = %+v", response)
	}
	if flow.calls != 1 || repo.claimReview != 1 || repo.completeReview != 1 || repo.claimDelivery != 1 {
		t.Fatalf(
			"approved preview transitions = review=%d claimReview=%d completeReview=%d delivery=%d",
			flow.calls, repo.claimReview, repo.completeReview, repo.claimDelivery,
		)
	}
	if len(repo.recordedDelivery) != 1 || repo.recordedDelivery[0] != models.CampaignReviewPreviewDeliveryAccepted {
		t.Fatalf("approved delivery records = %v", repo.recordedDelivery)
	}

	replay, err := subject.resolveExistingCampaignTestPreviewAttempt(
		context.Background(), attempt, &campaign, models.CampaignPlatformSMS, "+989121234567",
		attempt.InputFingerprint, nil,
	)
	if err != nil {
		t.Fatalf("approved preview replay: %v", err)
	}
	if replay == nil || !replay.Duplicate || replay.ReviewID != attempt.ID {
		t.Fatalf("approved preview replay = %+v", replay)
	}
	if repo.claimDelivery != 1 {
		t.Fatalf("approved preview replay claimed delivery %d times", repo.claimDelivery)
	}
}

func TestCampaignTestPreviewRejectsRevokedLineBeforeDeliveryClaim(t *testing.T) {
	campaign := previewTestCampaign()
	lineNumber := "10001"
	campaign.Spec.LineNumber = &lineNumber
	attempt := previewTestAttempt(t, campaign, "")
	attempt.DeliveryState = models.CampaignReviewPreviewDeliveryNotStarted
	fingerprint, err := campaignTestPreviewFingerprint(&campaign, attempt.Recipient)
	if err != nil {
		t.Fatalf("fingerprint: %v", err)
	}
	attempt.InputFingerprint = fingerprint
	repo := &fakeCampaignTestPreviewRepo{attempt: attempt}
	subject := &CampaignFlowImpl{
		campaignRepo:       &previewTestCampaignRepo{campaign: &campaign},
		previewAttemptRepo: repo,
		lineNumberRepo:     &customerLineAccessStub{err: repository.ErrLineNumberNotAssigned},
	}

	response, err := subject.deliverCampaignTestPreviewAttempt(
		context.Background(),
		attempt,
		&campaign,
		models.CampaignPlatformSMS,
		"+989121234567",
		campaignTestPreviewPreparation{Body: "approved body"},
		nil,
	)
	if response != nil {
		t.Fatalf("revoked line response = %+v", response)
	}
	if got := previewTestError(t, err); got.Code != "LINE_NUMBER_NOT_ASSIGNED" {
		t.Fatalf("revoked line code = %q, want LINE_NUMBER_NOT_ASSIGNED", got.Code)
	}
	if repo.claimDelivery != 0 || len(repo.recordedDelivery) != 0 {
		t.Fatalf("revoked line claimed/recorded delivery: %d/%v", repo.claimDelivery, repo.recordedDelivery)
	}
}

func TestFailCampaignTestPreviewDeliveryClassifiesProviderErrors(t *testing.T) {
	campaign := previewTestCampaign()
	cases := []struct {
		name         string
		contacted    bool
		wantState    models.CampaignReviewPreviewDeliveryState
		wantCode     string
		wantTechCode string
		wantUnsafe   bool
	}{
		{
			name:         "before provider contact",
			wantState:    models.CampaignReviewPreviewDeliveryFailed,
			wantCode:     campaignTestPreviewDeliveryFailCode,
			wantTechCode: "DELIVERY_FAILED",
		},
		{
			name:         "after provider contact",
			contacted:    true,
			wantState:    models.CampaignReviewPreviewDeliveryUncertain,
			wantCode:     campaignTestPreviewDeliveryUnsafeCode,
			wantTechCode: "DELIVERY_UNCERTAIN",
			wantUnsafe:   true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			attempt := previewTestPendingCampaignTestAttempt(campaign, "delivery-classification")
			repo := &fakeCampaignTestPreviewRepo{attempt: attempt}
			subject := &CampaignFlowImpl{previewAttemptRepo: repo}

			err := subject.failCampaignTestPreviewDelivery(
				context.Background(), attempt, &campaign, models.CampaignPlatformSMS, "+989121234567",
				campaignTestPreviewPreparation{Body: "rendered body"}, nil, tc.contacted,
				errors.New("provider timeout"),
			)
			got := previewTestError(t, err)
			if got.Code != tc.wantCode {
				t.Fatalf("classification code = %q, want %q", got.Code, tc.wantCode)
			}
			if errors.Is(err, ErrCampaignTestDeliveryUncertain) != tc.wantUnsafe {
				t.Fatalf(
					"uncertain classification = %v, want %v",
					errors.Is(err, ErrCampaignTestDeliveryUncertain), tc.wantUnsafe,
				)
			}
			if len(repo.recordedDelivery) != 1 || repo.recordedDelivery[0] != tc.wantState {
				t.Fatalf("recorded delivery = %v, want %s", repo.recordedDelivery, tc.wantState)
			}
			if len(repo.deliveryCodes) != 1 || repo.deliveryCodes[0] != tc.wantTechCode {
				t.Fatalf("technical delivery code = %v, want %q", repo.deliveryCodes, tc.wantTechCode)
			}
		})
	}
}

// fakeCampaignTestPreviewRepo records state transitions the flow performs.
type fakeCampaignTestPreviewRepo struct {
	attempt             *models.CampaignReviewPreviewAttempt
	claim               int
	completePreparation int
	failedPreparation   int
	preparationCode     string
	claimReview         int
	completeReview      int
	failedReview        int
	reviewCode          string
	claimDeliveryErr    error
	claimDelivery       int
	recordedDelivery    []models.CampaignReviewPreviewDeliveryState
	deliveryCodes       []string
}

func TestCampaignTestPreviewDoesNotDeliverWhenCampaignChangesDuringReview(t *testing.T) {
	campaign := previewTestCampaign()
	attempt := previewTestPendingCampaignTestAttempt(campaign, "changed-during-review")
	attempt.InputFingerprint, _ = campaignTestPreviewFingerprint(&campaign, attempt.Recipient)
	repo := &fakeCampaignTestPreviewRepo{attempt: attempt}
	current := campaign
	campaignRepo := &previewTestCampaignRepo{campaign: &current}
	changedContent := "Edited while review was running"
	flow := &previewTestReviewFlow{
		outcome: models.CampaignReviewFinalOutcome{
			Result:   models.CampaignReviewFinalResultApproved,
			Complete: true,
		},
		afterReview: func() { current.Spec.Content = &changedContent },
	}
	subject := &CampaignFlowImpl{
		campaignRepo:       campaignRepo,
		previewAttemptRepo: repo,
		previewReviewFlow:  flow,
		mockExternal:       true,
	}

	response, err := subject.runClaimedCampaignTestPreview(
		context.Background(), attempt, campaign.CustomerID, attempt.IdempotencyKey, &campaign,
		models.CampaignPlatformSMS, "+989121234567", attempt.InputFingerprint, nil,
	)
	if response != nil {
		t.Fatalf("changed-input preview response = %+v", response)
	}
	if got := previewTestError(t, err); got.Code != campaignTestPreviewInputsChangedCode {
		t.Fatalf("changed-input preview error = %+v", got)
	}
	if repo.claimDelivery != 0 || len(repo.recordedDelivery) != 0 {
		t.Fatalf("changed-input preview reached delivery: claims=%d records=%v", repo.claimDelivery, repo.recordedDelivery)
	}
	if repo.attempt.ReviewState != models.CampaignReviewPreviewReviewFailed ||
		repo.attempt.TechnicalErrorCode == nil || *repo.attempt.TechnicalErrorCode != "CAMPAIGN_INPUTS_CHANGED" {
		t.Fatalf("stale review was not invalidated: %+v", repo.attempt)
	}
}

func (f *fakeCampaignTestPreviewRepo) Claim(_ context.Context, attempt *models.CampaignReviewPreviewAttempt) error {
	f.claim++
	if attempt.ID == 0 {
		attempt.ID = 77
	}
	f.attempt = attempt
	return nil
}

func (f *fakeCampaignTestPreviewRepo) ByIdempotencyKey(context.Context, uint, string) (*models.CampaignReviewPreviewAttempt, error) {
	if f.attempt == nil {
		return nil, repository.ErrCampaignReviewPreviewAttemptNotFound
	}
	return f.attempt, nil
}

func (f *fakeCampaignTestPreviewRepo) Update(context.Context, *models.CampaignReviewPreviewAttempt) error {
	return errors.New("unexpected update")
}

func (f *fakeCampaignTestPreviewRepo) CompletePreparation(_ context.Context, attempt *models.CampaignReviewPreviewAttempt) error {
	f.completePreparation++
	if f.attempt != nil {
		f.attempt.Preparation = attempt.Preparation
		f.attempt.PreparationState = models.CampaignReviewPreviewPreparationCompleted
	}
	return nil
}

func (f *fakeCampaignTestPreviewRepo) FailPreparation(_ context.Context, _ uint64, code string) error {
	f.failedPreparation++
	f.preparationCode = code
	if f.attempt != nil {
		f.attempt.PreparationState = models.CampaignReviewPreviewPreparationFailed
	}
	return nil
}

func (f *fakeCampaignTestPreviewRepo) ClaimReview(context.Context, uint64) error {
	f.claimReview++
	if f.attempt != nil {
		f.attempt.ReviewState = models.CampaignReviewPreviewReviewProcessing
	}
	return nil
}

func (f *fakeCampaignTestPreviewRepo) CompleteReview(_ context.Context, attempt *models.CampaignReviewPreviewAttempt) error {
	f.completeReview++
	if f.attempt != nil {
		f.attempt.PreparationState = attempt.PreparationState
		f.attempt.ReviewState = attempt.ReviewState
		f.attempt.FinalResult = attempt.FinalResult
		f.attempt.FinalExplanation = attempt.FinalExplanation
		f.attempt.TotalPoints = attempt.TotalPoints
		f.attempt.ScoreComplete = attempt.ScoreComplete
		f.attempt.Criteria = attempt.Criteria
		f.attempt.TechnicalErrorCode = attempt.TechnicalErrorCode
	}
	return nil
}

func (f *fakeCampaignTestPreviewRepo) FailReview(_ context.Context, _ uint64, code string) error {
	f.failedReview++
	f.reviewCode = code
	if f.attempt != nil {
		f.attempt.ReviewState = models.CampaignReviewPreviewReviewFailed
	}
	return nil
}

func (f *fakeCampaignTestPreviewRepo) InvalidateReview(_ context.Context, _ uint64, code string) error {
	f.reviewCode = code
	if f.attempt != nil {
		f.attempt.ReviewState = models.CampaignReviewPreviewReviewFailed
		f.attempt.TechnicalErrorCode = &code
	}
	return nil
}

func (f *fakeCampaignTestPreviewRepo) ClaimDelivery(context.Context, uint64) error {
	f.claimDelivery++
	if f.claimDeliveryErr != nil {
		if f.claimDelivery > 1 {
			panic("recursive delivery claim")
		}
		return f.claimDeliveryErr
	}
	if f.attempt != nil {
		f.attempt.DeliveryState = models.CampaignReviewPreviewDeliveryClaimed
	}
	return nil
}

func (f *fakeCampaignTestPreviewRepo) RecordDelivery(
	_ context.Context,
	_ uint64,
	state models.CampaignReviewPreviewDeliveryState,
	code string,
) error {
	f.recordedDelivery = append(f.recordedDelivery, state)
	f.deliveryCodes = append(f.deliveryCodes, code)
	if f.attempt != nil {
		f.attempt.DeliveryState = state
	}
	return nil
}

// previewTestLineNumberRepo supplies the active SMS line used by the real
// delivery switch without a database.
type previewTestLineNumberRepo struct {
	repository.LineNumberRepository
	line *models.LineNumber
	err  error
}

func (r *previewTestLineNumberRepo) ByValue(context.Context, string) (*models.LineNumber, error) {
	return r.line, r.err
}

func (r *previewTestLineNumberRepo) ByValueForCustomer(context.Context, uint, string) (*models.LineNumber, error) {
	return r.line, r.err
}

// previewTestShortLinkRepo forces preparation to fail before review.
type previewTestShortLinkRepo struct {
	repository.ShortLinkRepository
	err error
}

func (r *previewTestShortLinkRepo) ByAllocationKey(context.Context, string) ([]*models.ShortLink, error) {
	return nil, r.err
}

// previewTestReviewFlow implements both review interfaces so the preview state
// machine can be driven without the deterministic or AI pipeline.
type previewTestReviewFlow struct {
	outcome     models.CampaignReviewFinalOutcome
	err         error
	calls       int
	afterReview func()
}

func (f *previewTestReviewFlow) PrepareFinalizedCampaignReview(context.Context, *models.Campaign, uint64) (PreparedCampaignReview, error) {
	return nil, errors.New("unexpected finalized campaign review")
}

func (f *previewTestReviewFlow) ReviewFinalizedCampaign(
	context.Context,
	*models.Campaign,
	uint64,
) (*models.CampaignReview, error) {
	return nil, errors.New("unexpected finalized campaign review")
}

func (f *previewTestReviewFlow) ReviewPreview(
	context.Context,
	*models.Campaign,
	string,
	*float64,
	*float64,
) (models.CampaignReviewFinalOutcome, error) {
	f.calls++
	if f.afterReview != nil {
		f.afterReview()
	}
	return f.outcome, f.err
}

type previewTestCampaignRepo struct {
	repository.CampaignRepository
	campaign *models.Campaign
	err      error
}

func (r *previewTestCampaignRepo) ByID(context.Context, uint) (*models.Campaign, error) {
	if r.err != nil {
		return nil, r.err
	}
	if r.campaign == nil {
		return nil, ErrCampaignNotFound
	}
	campaign := *r.campaign
	return &campaign, nil
}

func TestDeliverCampaignTestPreviewAttemptRecordsFailureOnceAndNeverResends(t *testing.T) {
	campaign := previewTestCampaign()
	fingerprint, err := campaignTestPreviewFingerprint(&campaign, "989121234567")
	if err != nil {
		t.Fatalf("fingerprint: %v", err)
	}
	attempt := previewTestAttempt(t, campaign, fingerprint)
	attempt.DeliveryState = models.CampaignReviewPreviewDeliveryNotStarted
	repo := &fakeCampaignTestPreviewRepo{attempt: attempt}
	subject := &CampaignFlowImpl{
		campaignRepo:       &previewTestCampaignRepo{campaign: &campaign},
		previewAttemptRepo: repo,
	}

	// An unsupported provider fails before any provider call. The attempt is
	// terminal and must be recorded as failed rather than uncertain.
	preparation, err := previewPreparationFromAttempt(attempt)
	if err != nil {
		t.Fatalf("preparation: %v", err)
	}
	response, err := subject.deliverCampaignTestPreviewAttempt(
		context.Background(), attempt, &campaign, "unsupported-provider", "+989121234567", preparation, nil,
	)
	if response != nil {
		t.Fatalf("failed delivery response = %+v", response)
	}
	if got := previewTestError(t, err); got.Code != campaignTestPreviewDeliveryFailCode {
		t.Fatalf("delivery failure code = %q", got.Code)
	}
	if repo.claimDelivery != 1 {
		t.Fatalf("delivery claim count = %d, want 1", repo.claimDelivery)
	}
	if len(repo.recordedDelivery) != 1 || repo.recordedDelivery[0] != models.CampaignReviewPreviewDeliveryFailed {
		t.Fatalf("recorded deliveries = %v", repo.recordedDelivery)
	}

	_, err = subject.resolveExistingCampaignTestPreviewAttempt(
		context.Background(), repo.attempt, &campaign, "unsupported-provider", "+989121234567", fingerprint, nil,
	)
	if got := previewTestError(t, err); got.Code != campaignTestPreviewDeliveryFailCode {
		t.Fatalf("replayed delivery error = %+v", got)
	}
	if repo.claimDelivery != 1 {
		t.Fatalf("retry claimed delivery again: %d", repo.claimDelivery)
	}
}

func TestCampaignTestPreviewApprovedIncompleteNeverDelivers(t *testing.T) {
	campaign := previewTestCampaign()
	fingerprint, err := campaignTestPreviewFingerprint(&campaign, "989121234567")
	if err != nil {
		t.Fatalf("fingerprint: %v", err)
	}
	repo := &fakeCampaignTestPreviewRepo{}
	subject := &CampaignFlowImpl{previewAttemptRepo: repo}

	for _, complete := range []*bool{nil, previewTestBoolPtr(false)} {
		attempt := previewTestAttempt(t, campaign, fingerprint)
		attempt.DeliveryState = models.CampaignReviewPreviewDeliveryNotStarted
		attempt.ScoreComplete = complete
		repo.attempt = attempt

		response, err := subject.deliverCampaignTestPreviewAttempt(
			context.Background(), attempt, &campaign, models.CampaignPlatformSMS, "+989121234567",
			campaignTestPreviewPreparation{Body: "approved body"}, nil,
		)
		if response != nil {
			t.Fatalf("incomplete approved delivery response = %+v", response)
		}
		previewErr := previewTestError(t, err)
		if previewErr.Code != campaignTestPreviewUnavailableCode ||
			previewErr.Message != campaignTestPreviewIncompleteMessage {
			t.Fatalf("incomplete approved delivery error = %+v", previewErr)
		}
		if repo.claimDelivery != 0 {
			t.Fatalf("incomplete approved review claimed delivery %d times", repo.claimDelivery)
		}

		_, err = subject.resolveExistingCampaignTestPreviewAttempt(
			context.Background(), attempt, &campaign, models.CampaignPlatformSMS, "+989121234567", fingerprint, nil,
		)
		if got := previewTestError(t, err); got.Code != campaignTestPreviewUnavailableCode {
			t.Fatalf("incomplete approved replay error = %+v", got)
		}
		if repo.claimDelivery != 0 {
			t.Fatalf("incomplete approved replay claimed delivery %d times", repo.claimDelivery)
		}
	}
}

func TestCampaignTestPreviewBlockedDeliveryIsStable(t *testing.T) {
	campaign := previewTestCampaign()
	fingerprint, err := campaignTestPreviewFingerprint(&campaign, "989121234567")
	if err != nil {
		t.Fatalf("fingerprint: %v", err)
	}
	subject := &CampaignFlowImpl{}
	attempt := previewTestAttempt(t, campaign, fingerprint)
	attempt.FinalResult = previewTestStringPtr(models.CampaignReviewFinalResultSuspicious)

	response, err := subject.deliverCampaignTestPreviewAttempt(
		context.Background(), attempt, &campaign, models.CampaignPlatformSMS, "+989121234567",
		campaignTestPreviewPreparation{}, nil,
	)
	if response != nil {
		t.Fatalf("blocked delivery response = %+v", response)
	}
	previewErr := previewTestError(t, err)
	if previewErr.Code != campaignTestPreviewBlockedCode ||
		previewErr.Message != campaignTestPreviewBlockedMessage ||
		previewErr.ReviewID != attempt.ID ||
		previewErr.FinalResult != models.CampaignReviewFinalResultSuspicious {
		t.Fatalf("blocked delivery error = %+v", previewErr)
	}
}

func TestReviewedCandooDeliveryReplaysProviderOutcome(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   models.CampaignReviewPreviewDeliveryState
		code   string
	}{
		{"rejected", 200, `[{"customerId":5,"status":"REJECTED","statusCode":-4}]`, models.CampaignReviewPreviewDeliveryFailed, campaignTestPreviewDeliveryFailCode},
		{"missing acknowledgement", 200, "[]", models.CampaignReviewPreviewDeliveryUncertain, campaignTestPreviewDeliveryUnsafeCode},
		{"rate limited", 429, "", models.CampaignReviewPreviewDeliveryFailed, campaignTestPreviewDeliveryFailCode},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls.Add(1)
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			campaign := previewTestCampaign()
			line := "50001234"
			campaign.Spec.LineNumber = &line
			fp, err := campaignTestPreviewFingerprint(&campaign, "989121234567")
			if err != nil {
				t.Fatal(err)
			}
			attempt := previewTestAttempt(t, campaign, fp)
			attempt.DeliveryState = models.CampaignReviewPreviewDeliveryNotStarted
			repo := &fakeCampaignTestPreviewRepo{attempt: attempt}
			subject := &CampaignFlowImpl{
				campaignRepo: &previewTestCampaignRepo{campaign: &campaign}, previewAttemptRepo: repo,
				lineNumberRepo:  &previewTestLineNumberRepo{line: &models.LineNumber{LineNumber: line, Provider: models.SMSProviderCandoo, PriceFactor: 1, IsActive: previewTestBoolPtr(true)}},
				candooSMSConfig: config.CandooSMSConfig{Enabled: true, APIKey: "test", BaseURL: server.URL, HTTPMaxAttempts: 3, StatusCodeMap: map[string]string{"100": "successful"}},
			}
			for i := 0; i < 2; i++ {
				resp, err := subject.resolveExistingCampaignTestPreviewAttempt(context.Background(), attempt, &campaign, models.CampaignPlatformSMS, "+989121234567", fp, nil)
				if resp != nil || previewTestError(t, err).Code != tc.code {
					t.Fatalf("request %d: response=%v err=%v", i, resp, err)
				}
			}
			if calls.Load() != 1 || repo.claimDelivery != 1 || len(repo.recordedDelivery) != 1 || repo.recordedDelivery[0] != tc.want {
				t.Fatalf("provider calls=%d claims=%d states=%v", calls.Load(), repo.claimDelivery, repo.recordedDelivery)
			}
		})
	}
}

func TestFailedPreviewDeliveryClaimReturnsWithoutReclaiming(t *testing.T) {
	c := previewTestCampaign()
	fp, err := campaignTestPreviewFingerprint(&c, "989121234567")
	if err != nil {
		t.Fatal(err)
	}
	a := previewTestAttempt(t, c, fp)
	a.DeliveryState = models.CampaignReviewPreviewDeliveryNotStarted
	repo := &fakeCampaignTestPreviewRepo{attempt: a, claimDeliveryErr: errors.New("write unavailable")}
	subject := CampaignFlowImpl{campaignRepo: &previewTestCampaignRepo{campaign: &c}, previewAttemptRepo: repo}
	resp, err := subject.resolveExistingCampaignTestPreviewAttempt(context.Background(), a, &c, models.CampaignPlatformBale, "+989121234567", fp, nil)
	if resp != nil || previewTestError(t, err).Code != campaignTestPreviewUnavailableCode || repo.claimDelivery != 1 || len(repo.recordedDelivery) != 0 || a.DeliveryState != models.CampaignReviewPreviewDeliveryNotStarted {
		t.Fatalf("claims=%d state=%s err=%v", repo.claimDelivery, a.DeliveryState, err)
	}
}

func TestInvalidPreviewTimeoutPreservesReplayAndBlocksNewDelivery(t *testing.T) {
	c := previewTestCampaign()
	fp, err := campaignTestPreviewFingerprint(&c, "989121234567")
	if err != nil {
		t.Fatal(err)
	}
	repo := &fakeCampaignTestPreviewRepo{}
	subject := CampaignFlowImpl{}
	subject.SetCampaignReviewPreviewGate(config.CampaignReviewConfig{TestEnabled: true, Diagnostics: []config.CampaignReviewDiagnostic{{Code: config.CampaignReviewPreviewTimeoutInvalid}}}, repo)
	send := func() (*dto.SendCampaignTestMessageResponse, error) {
		return subject.sendReviewedCampaignTestMessage(context.Background(), &dto.SendCampaignTestMessageRequest{IdempotencyKey: "key-1", TargetPhoneNumber: "+989121234567"}, models.Customer{ID: c.CustomerID}, c, models.CampaignPlatformSMS, nil)
	}
	if _, err := send(); previewTestError(t, err).Code != campaignTestPreviewUnavailableCode || repo.claim != 0 {
		t.Fatalf("new preview: claims=%d err=%v", repo.claim, err)
	}
	repo.attempt = previewTestAttempt(t, c, fp)
	if resp, err := send(); err != nil || !resp.Duplicate || resp.Delivery != "accepted" {
		t.Fatalf("replay: %+v %v", resp, err)
	}
	repo.attempt.DeliveryState = models.CampaignReviewPreviewDeliveryNotStarted
	if _, err := send(); previewTestError(t, err).Code != campaignTestPreviewUnavailableCode || repo.claimDelivery != 0 {
		t.Fatalf("existing approval: claims=%d err=%v", repo.claimDelivery, err)
	}
}

func TestPublicPreviewReplaysAcceptedReceiptAfterFinalization(t *testing.T) {
	c := previewTestCampaign()
	method := models.CampaignAudienceTargetingSmart
	c.Phase = models.CampaignPhaseTest
	c.Spec.AudienceTargetingMethod = &method
	fp, err := campaignTestPreviewFingerprint(&c, "989121234567")
	if err != nil {
		t.Fatal(err)
	}
	a := previewTestAttempt(t, c, fp)
	a.InputSnapshot = campaignTestPreviewInputSnapshot(context.Background(), &c, a.Recipient)
	repo := &fakeCampaignTestPreviewRepo{attempt: a}
	flow := &CampaignFlowImpl{
		customerRepo:         &campaignTestSendCustomerRepository{customer: &models.Customer{ID: c.CustomerID, IsActive: previewTestBoolPtr(true)}},
		campaignRepo:         &campaignTestSendCampaignRepository{campaign: &c},
		previewReviewEnabled: true, previewAttemptRepo: repo,
	}
	req := &dto.SendCampaignTestMessageRequest{UUID: c.UUID.String(), CustomerID: c.CustomerID, TargetPhoneNumber: a.Recipient, IdempotencyKey: a.IdempotencyKey}
	c.Status = models.CampaignStatusWaitingForApproval
	applyFinalizedCampaignCost(&c, &dto.CalculateCampaignCostResponse{TotalCost: 1000})
	send := func() (*dto.SendCampaignTestMessageResponse, error) {
		return flow.SendCampaignTestMessage(context.Background(), req, nil)
	}
	if got, err := send(); err != nil || !got.Duplicate || got.ReviewID != a.ID || got.Delivery != "accepted" {
		t.Fatalf("receipt=%+v err=%v", got, err)
	}
	req.TargetPhoneNumber = "989121234568"
	if _, err := send(); !errors.Is(err, ErrCampaignTestIdempotencyConflict) {
		t.Fatalf("different recipient: %v", err)
	}
	req.TargetPhoneNumber = a.Recipient
	a.DeliveryState = models.CampaignReviewPreviewDeliveryNotStarted
	c.Spec.Budget = nil
	if _, err := send(); !errors.Is(err, ErrCampaignTestStateNotAllowed) {
		t.Fatalf("unclaimed delivery: %v", err)
	}
	repo.attempt = nil
	if _, err := send(); !errors.Is(err, ErrCampaignTestStateNotAllowed) {
		t.Fatalf("new key: %v", err)
	}
	if repo.claim != 0 || repo.claimDelivery != 0 {
		t.Fatal("finalized campaign claimed new work")
	}
}
