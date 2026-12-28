package businessflow

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/app/scheduler"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
)

// campaignTestPreviewTimeout bounds detached persistence after a preview
// provider call. The request context may already be canceled, but a claimed
// delivery must still be recorded so a retry can never send it again.
const campaignTestPreviewTimeout = 15 * time.Second

const (
	campaignTestPreviewKeyRequiredCode    = "CAMPAIGN_TEST_SEND_IDEMPOTENCY_KEY_REQUIRED"
	campaignTestPreviewKeyInvalidCode     = "CAMPAIGN_TEST_SEND_IDEMPOTENCY_KEY_INVALID"
	campaignTestPreviewKeyConflictCode    = "CAMPAIGN_TEST_SEND_IDEMPOTENCY_CONFLICT"
	campaignTestPreviewRecipientCode      = "CAMPAIGN_TEST_SEND_RECIPIENT_INVALID"
	campaignTestPreviewInProgressCode     = "CAMPAIGN_TEST_SEND_REVIEW_IN_PROGRESS"
	campaignTestPreviewBlockedCode        = "CAMPAIGN_TEST_SEND_REVIEW_BLOCKED"
	campaignTestPreviewUnavailableCode    = "CAMPAIGN_TEST_SEND_REVIEW_UNAVAILABLE"
	campaignTestPreviewPreparationCode    = "CAMPAIGN_TEST_SEND_PREPARATION_FAILED"
	campaignTestPreviewDeliveryFailCode   = "CAMPAIGN_TEST_SEND_DELIVERY_FAILED"
	campaignTestPreviewDeliveryUnsafeCode = "CAMPAIGN_TEST_SEND_DELIVERY_UNCERTAIN"
	campaignTestPreviewInputsChangedCode  = "CAMPAIGN_TEST_SEND_INPUTS_CHANGED"
)

const (
	campaignTestPreviewBlockedMessage    = "محتوای این پیام تست تأیید نشد و ارسال نشد. لطفاً متن پیام را اصلاح کنید یا با پشتیبانی به شماره ۰۲۱۲۶۲۱۳۹۶۲ تماس بگیرید."
	campaignTestPreviewIncompleteMessage = "بررسی خودکار این پیام تست کامل نشد و برای جلوگیری از ارسال، پیامی ارسال نشد. لطفاً دوباره تلاش کنید یا با پشتیبانی به شماره ۰۲۱۲۶۲۱۳۹۶۲ تماس بگیرید."
)

// CampaignTestPreviewError is returned only by the gated preview path. It keeps
// the stable error code and the preview attempt id together so the caller can
// explain a blocked review or resolve an uncertain delivery without resending.
type CampaignTestPreviewError struct {
	Code        string
	Message     string
	ReviewID    uint64
	FinalResult string
	Err         error
}

func (e *CampaignTestPreviewError) Error() string {
	if e == nil {
		return ""
	}
	if e.Err != nil {
		return fmt.Sprintf("%s: %v", e.Message, e.Err)
	}
	return e.Message
}

func (e *CampaignTestPreviewError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// campaignTestPreviewPreparation is the durable message fact set. A retry that
// finds an already approved attempt reuses this exact body and link instead of
// rendering a new preview, so an idempotent retry cannot send different text.
type campaignTestPreviewPreparation struct {
	Body            string   `json:"body"`
	ResolvedLink    *string  `json:"resolved_link,omitempty"`
	LinePriceFactor *float64 `json:"line_price_factor,omitempty"`
	SegmentFactor   *float64 `json:"segment_factor,omitempty"`
}

func campaignTestPreviewContext(ctx context.Context) (context.Context, context.CancelFunc) {
	base := context.Background()
	if ctx != nil {
		base = context.WithoutCancel(ctx)
	}
	return context.WithTimeout(base, campaignTestPreviewTimeout)
}

func campaignTestPreviewAttemptError(attempt *models.CampaignReviewPreviewAttempt, code, message string, err error) error {
	var reviewID uint64
	finalResult := ""
	if attempt != nil {
		reviewID = attempt.ID
		if attempt.FinalResult != nil {
			finalResult = *attempt.FinalResult
		}
	}
	return &CampaignTestPreviewError{
		Code:        code,
		Message:     message,
		ReviewID:    reviewID,
		FinalResult: finalResult,
		Err:         err,
	}
}

func campaignTestPreviewFingerprint(campaign *models.Campaign, normalizedRecipient string) (string, error) {
	if campaign == nil {
		return "", ErrCampaignNotFound
	}
	payload, err := json.Marshal(struct {
		CampaignUUID string              `json:"campaign_uuid"`
		Recipient    string              `json:"recipient"`
		Spec         models.CampaignSpec `json:"spec"`
	}{
		CampaignUUID: campaign.UUID.String(),
		Recipient:    normalizedRecipient,
		Spec:         campaign.Spec,
	})
	if err != nil {
		return "", fmt.Errorf("campaign test preview fingerprint: %w", err)
	}
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:]), nil
}

func campaignTestPreviewInputSnapshot(ctx context.Context, campaign *models.Campaign, recipient string) []byte {
	if campaign == nil {
		return nil
	}
	// A replica with a shorter local timeout must respect the claiming request's deadline.
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(campaignReviewFinalizationTimeout)
	}
	encoded, err := json.Marshal(map[string]any{
		"recovery_not_before_unix": deadline.Add(asyncCampaignTestSendTimeout + campaignTestPreviewTimeout).Unix(),
		"campaign_id":              campaign.ID,
		"campaign_uuid":            campaign.UUID.String(),
		"recipient":                recipient,
		"platform":                 campaign.Spec.Platform,
		"title":                    campaign.Spec.Title,
		"content":                  campaign.Spec.Content,
		"ad_link":                  campaign.Spec.AdLink,
		"short_link_host":          campaign.Spec.ShortLinkDomain,
		"line_number":              campaign.Spec.LineNumber,
		"media_uuid":               campaign.Spec.MediaUUID,
		"level1":                   campaign.Spec.Level1,
		"level2s":                  campaign.Spec.Level2s,
		"level3s":                  campaign.Spec.Level3s,
		"tags":                     campaign.Spec.Tags,
		"audience_grades":          campaign.Spec.AudienceGrades,
		"targeting_method":         campaign.Spec.AudienceTargetingMethod,
		"schedule_at":              campaign.Spec.ScheduleAt,
		"budget":                   campaign.Spec.Budget,
	})
	if err != nil {
		return nil
	}
	return encoded
}

func previewPreparationFromAttempt(attempt *models.CampaignReviewPreviewAttempt) (campaignTestPreviewPreparation, error) {
	var preparation campaignTestPreviewPreparation
	if attempt == nil || len(attempt.Preparation) == 0 {
		return preparation, errors.New("campaign test preview preparation is missing")
	}
	if err := json.Unmarshal(attempt.Preparation, &preparation); err != nil {
		return preparation, fmt.Errorf("decode campaign test preview preparation: %w", err)
	}
	if strings.TrimSpace(preparation.Body) == "" {
		return preparation, errors.New("campaign test preview body is empty")
	}
	return preparation, nil
}

func previewTechnicalErrorCode(outcome models.CampaignReviewFinalOutcome) string {
	if outcome.Complete {
		return ""
	}
	return "REVIEW_INCOMPLETE"
}

// sendReviewedCampaignTestMessage is the gated test-send path. It claims an
// idempotency key before any provider work, prepares the exact rendered body,
// reviews it, and only then claims the single-use delivery gate. A duplicate
// request with the same key observes the stored outcome instead of sending
// again; a request whose input changed is rejected as a conflict.
func (s *CampaignFlowImpl) sendReviewedCampaignTestMessage(
	ctx context.Context,
	req *dto.SendCampaignTestMessageRequest,
	customer models.Customer,
	campaign models.Campaign,
	platform string,
	metadata *ClientMetadata,
) (*dto.SendCampaignTestMessageResponse, error) {
	if s.previewAttemptRepo == nil {
		return nil, campaignTestPreviewAttemptError(
			nil,
			campaignTestPreviewUnavailableCode,
			"campaign test review is not configured; the message was not sent",
			ErrCampaignReviewUnavailable,
		)
	}
	key := strings.TrimSpace(req.IdempotencyKey)
	if key == "" {
		return nil, campaignTestPreviewAttemptError(
			nil,
			campaignTestPreviewKeyRequiredCode,
			"Idempotency-Key header is required when campaign test review is enabled",
			ErrCampaignTestIdempotencyKeyRequired,
		)
	}
	if utf8.RuneCountInString(key) > 128 {
		return nil, campaignTestPreviewAttemptError(
			nil,
			campaignTestPreviewKeyInvalidCode,
			"Idempotency-Key header must not exceed 128 characters",
			ErrCampaignTestIdempotencyKeyRequired,
		)
	}
	recipient := strings.TrimSpace(req.TargetPhoneNumber)
	normalizedRecipient, err := normalizeOTPMobile(recipient)
	if err != nil {
		return nil, campaignTestPreviewAttemptError(
			nil,
			campaignTestPreviewRecipientCode,
			"target phone number is invalid",
			ErrCampaignTestRecipientMissing,
		)
	}
	fingerprint, err := campaignTestPreviewFingerprint(&campaign, normalizedRecipient)
	if err != nil {
		return nil, campaignTestPreviewAttemptError(
			nil,
			campaignTestPreviewPreparationCode,
			"failed to prepare campaign test review; the message was not sent",
			err,
		)
	}

	lookupCtx, lookupCancel := campaignTestPreviewContext(ctx)
	existing, lookupErr := s.previewAttemptRepo.ByIdempotencyKey(lookupCtx, customer.ID, key)
	lookupCancel()
	if lookupErr == nil {
		return s.resolveExistingCampaignTestPreviewAttempt(
			ctx, existing, &campaign, platform, recipient, fingerprint, metadata,
		)
	}
	if !errors.Is(lookupErr, repository.ErrCampaignReviewPreviewAttemptNotFound) {
		return nil, campaignTestPreviewAttemptError(
			nil,
			campaignTestPreviewUnavailableCode,
			"failed to lookup campaign test review; the message was not sent",
			lookupErr,
		)
	}

	if !canTestSendCampaign(campaign.Status) {
		return nil, campaignTestStateError()
	}
	if s.previewTimeoutInvalid {
		return nil, campaignTestPreviewTimeoutError(nil)
	}
	// The cooldown stays in front of the claim for new keys so a rejected
	// request does not leave a terminal attempt behind. If a concurrent
	// request won the same key while the cooldown was checked, it is adopted
	// below instead of reporting a misleading rate limit.
	ok, ttl, err := s.tryAcquireCampaignTestCooldown(ctx, customer.ID, campaignTestCooldown)
	if err != nil {
		return nil, NewBusinessError(
			"CAMPAIGN_TEST_SEND_COOLDOWN_UNAVAILABLE",
			"failed to enforce campaign test cooldown",
			ErrCampaignTestCooldownUnavailable,
		)
	}
	if !ok {
		concurrentCtx, concurrentCancel := campaignTestPreviewContext(ctx)
		concurrent, concurrentErr := s.previewAttemptRepo.ByIdempotencyKey(concurrentCtx, customer.ID, key)
		concurrentCancel()
		if concurrentErr == nil {
			return s.resolveExistingCampaignTestPreviewAttempt(
				ctx, concurrent, &campaign, platform, recipient, fingerprint, metadata,
			)
		}
		secs := int(ttl.Seconds())
		if secs <= 0 {
			secs = int(campaignTestCooldown.Seconds())
		}
		return nil, NewBusinessErrorf(
			"CAMPAIGN_TEST_SEND_RATE_LIMITED",
			"Please wait %d seconds before sending another test message",
			ErrCampaignTestRateLimited,
			secs,
		)
	}

	attempt := &models.CampaignReviewPreviewAttempt{
		CampaignID:       campaign.ID,
		CustomerID:       customer.ID,
		IdempotencyKey:   key,
		InputFingerprint: fingerprint,
		Recipient:        normalizedRecipient,
		InputSnapshot:    campaignTestPreviewInputSnapshot(ctx, &campaign, normalizedRecipient),
		PreparationState: models.CampaignReviewPreviewPreparationPending,
		ReviewState:      models.CampaignReviewPreviewReviewPending,
		DeliveryState:    models.CampaignReviewPreviewDeliveryNotStarted,
	}
	claimCtx, claimCancel := campaignTestPreviewContext(ctx)
	err = s.previewAttemptRepo.Claim(claimCtx, attempt)
	claimCancel()
	if err != nil {
		if !errors.Is(err, repository.ErrCampaignReviewPreviewAttemptExists) {
			return nil, campaignTestPreviewAttemptError(
				nil,
				campaignTestPreviewPreparationCode,
				"failed to claim campaign test review; the message was not sent",
				err,
			)
		}
		existingCtx, existingCancel := campaignTestPreviewContext(ctx)
		existing, existingErr := s.previewAttemptRepo.ByIdempotencyKey(existingCtx, customer.ID, key)
		existingCancel()
		if existingErr != nil {
			return nil, campaignTestPreviewAttemptError(
				nil,
				campaignTestPreviewUnavailableCode,
				"failed to load campaign test review; the message was not sent",
				existingErr,
			)
		}
		return s.resolveExistingCampaignTestPreviewAttempt(
			ctx, existing, &campaign, platform, recipient, fingerprint, metadata,
		)
	}

	return s.runClaimedCampaignTestPreview(
		ctx, attempt, customer.ID, key, &campaign, platform, recipient, fingerprint, metadata,
	)
}

// runClaimedCampaignTestPreview advances an already claimed attempt through
// preparation, review and, only for a complete approval, one delivery claim.
// It is separate from key validation and cooldown so the state machine can be
// exercised without weakening the public request gate.
func (s *CampaignFlowImpl) runClaimedCampaignTestPreview(
	ctx context.Context,
	attempt *models.CampaignReviewPreviewAttempt,
	customerID uint,
	key string,
	campaign *models.Campaign,
	platform string,
	recipient string,
	fingerprint string,
	metadata *ClientMetadata,
) (*dto.SendCampaignTestMessageResponse, error) {
	preparation, err := s.prepareCampaignTestPreview(ctx, campaign, platform, recipient)
	if err != nil {
		failCtx, failCancel := campaignTestPreviewContext(ctx)
		_ = s.previewAttemptRepo.FailPreparation(failCtx, attempt.ID, "PREPARATION_FAILED")
		failCancel()
		return nil, campaignTestPreviewAttemptError(
			attempt,
			campaignTestPreviewPreparationCode,
			"failed to prepare campaign test review",
			err,
		)
	}
	preparationJSON, err := json.Marshal(preparation)
	if err != nil {
		failCtx, failCancel := campaignTestPreviewContext(ctx)
		_ = s.previewAttemptRepo.FailPreparation(failCtx, attempt.ID, "PREPARATION_ENCODING_FAILED")
		failCancel()
		return nil, campaignTestPreviewAttemptError(
			attempt,
			campaignTestPreviewPreparationCode,
			"failed to prepare campaign test review",
			err,
		)
	}
	attempt.Preparation = preparationJSON
	attempt.PreparationState = models.CampaignReviewPreviewPreparationCompleted
	prepCtx, prepCancel := campaignTestPreviewContext(ctx)
	err = s.previewAttemptRepo.CompletePreparation(prepCtx, attempt)
	prepCancel()
	if err != nil {
		return s.resolveCampaignTestPreviewTransitionError(
			ctx, attempt.ID, customerID, key, campaign, platform, recipient, fingerprint, metadata, err,
		)
	}

	reviewCtx, reviewCancel := campaignTestPreviewContext(ctx)
	err = s.previewAttemptRepo.ClaimReview(reviewCtx, attempt.ID)
	reviewCancel()
	if err != nil {
		return s.resolveCampaignTestPreviewTransitionError(
			ctx, attempt.ID, customerID, key, campaign, platform, recipient, fingerprint, metadata, err,
		)
	}
	attempt.ReviewState = models.CampaignReviewPreviewReviewProcessing
	outcome, err := s.reviewCampaignTestPreview(ctx, campaign, preparation)
	if err != nil {
		failCtx, failCancel := campaignTestPreviewContext(ctx)
		_ = s.previewAttemptRepo.FailReview(failCtx, attempt.ID, "REVIEW_ERROR")
		failCancel()
		return nil, campaignTestPreviewAttemptError(
			attempt,
			campaignTestPreviewUnavailableCode,
			"campaign test review could not be completed; the message was not sent",
			err,
		)
	}
	if !models.ValidCampaignReviewFinalResult(outcome.Result) {
		invalidErr := fmt.Errorf("campaign test review returned invalid final result %q", outcome.Result)
		failCtx, failCancel := campaignTestPreviewContext(ctx)
		_ = s.previewAttemptRepo.FailReview(failCtx, attempt.ID, "REVIEW_RESULT_INVALID")
		failCancel()
		return nil, campaignTestPreviewAttemptError(
			attempt,
			campaignTestPreviewUnavailableCode,
			"campaign test review could not be completed; the message was not sent",
			invalidErr,
		)
	}
	attempt.ReviewState = models.CampaignReviewPreviewReviewCompleted
	attempt.FinalResult = stringPtr(outcome.Result)
	attempt.FinalExplanation = stringPtr(outcome.Explanation)
	attempt.TotalPoints = intPtr(outcome.TotalPoints)
	attempt.ScoreComplete = previewBoolPtr(outcome.Complete)
	if encoded, marshalErr := json.Marshal(outcome.Criteria); marshalErr == nil {
		attempt.Criteria = encoded
	}
	if code := previewTechnicalErrorCode(outcome); code != "" {
		attempt.TechnicalErrorCode = stringPtr(code)
	}
	completeCtx, completeCancel := campaignTestPreviewContext(ctx)
	err = s.previewAttemptRepo.CompleteReview(completeCtx, attempt)
	completeCancel()
	if err != nil {
		return s.resolveCampaignTestPreviewTransitionError(
			ctx, attempt.ID, customerID, key, campaign, platform, recipient, fingerprint, metadata, err,
		)
	}

	return s.deliverCampaignTestPreviewAttempt(ctx, attempt, campaign, platform, recipient, preparation, metadata)
}

func (s *CampaignFlowImpl) prepareCampaignTestPreview(
	ctx context.Context,
	campaign *models.Campaign,
	platform string,
	recipient string,
) (campaignTestPreviewPreparation, error) {
	var preparation campaignTestPreviewPreparation
	if campaign == nil {
		return preparation, ErrCampaignNotFound
	}
	fakeResolvedLink, err := s.resolveCampaignTestLink(ctx, *campaign, recipient, buildFakeAudienceUID())
	if err != nil {
		return preparation, err
	}
	preparation.ResolvedLink = fakeResolvedLink
	preparation.Body = buildCampaignTestMessageBody(platform, campaign.Spec.Content, fakeResolvedLink)
	preparation.LinePriceFactor, preparation.SegmentFactor = s.reviewPreviewPricingFactors(ctx, campaign)
	return preparation, nil
}

// reviewPreviewPricingFactors uses billed facts when present and otherwise
// derives preview facts using the same inputs as campaign finalization.
func (s *CampaignFlowImpl) reviewPreviewPricingFactors(ctx context.Context, campaign *models.Campaign) (*float64, *float64) {
	line, segment := s.ReviewBilledFactors(ctx, campaign.ID)
	if line == nil && campaign.Spec.Platform == models.CampaignPlatformSMS && s.lineNumberRepo != nil {
		if value, err := s.fetchLineNumberPriceFactor(ctx, campaign.CustomerID, campaign.Spec.LineNumber); err == nil && value > 0 {
			line = &value
		}
	}
	if segment == nil {
		if campaign.Spec.UsesSmartTargeting() || campaign.Spec.UsesExcelTargeting() {
			value := defaultSegmentPriceFactor
			segment = &value
		} else if s.segmentPriceRepo != nil {
			if value, err := s.fetchSegmentPriceFactor(ctx, campaign.Spec.Level3s, campaign.Spec.Platform); err == nil && value > 0 {
				segment = &value
			}
		}
	}
	return line, segment
}

func (s *CampaignFlowImpl) reviewCampaignTestPreview(
	ctx context.Context,
	campaign *models.Campaign,
	preparation campaignTestPreviewPreparation,
) (models.CampaignReviewFinalOutcome, error) {
	if s.previewReviewFlow == nil {
		return models.CampaignReviewFinalOutcome{}, ErrCampaignReviewUnavailable
	}
	return s.previewReviewFlow.ReviewPreview(
		ctx,
		campaign,
		preparation.Body,
		preparation.LinePriceFactor,
		preparation.SegmentFactor,
	)
}

// resolveCampaignTestPreviewTransitionError adopts the state another caller
// wrote. It never retries a transition blindly, because a lost compare-and-swap
// must not become a second provider call.
func (s *CampaignFlowImpl) resolveCampaignTestPreviewTransitionError(
	ctx context.Context,
	attemptID uint64,
	customerID uint,
	key string,
	campaign *models.Campaign,
	platform string,
	recipient string,
	fingerprint string,
	metadata *ClientMetadata,
	transitionErr error,
) (*dto.SendCampaignTestMessageResponse, error) {
	lookupCtx, lookupCancel := campaignTestPreviewContext(ctx)
	existing, err := s.previewAttemptRepo.ByIdempotencyKey(lookupCtx, customerID, key)
	lookupCancel()
	if err != nil {
		return nil, campaignTestPreviewAttemptError(
			&models.CampaignReviewPreviewAttempt{ID: attemptID},
			campaignTestPreviewUnavailableCode,
			"campaign test review state could not be loaded",
			transitionErr,
		)
	}
	return s.resolveExistingCampaignTestPreviewAttempt(
		ctx, existing, campaign, platform, recipient, fingerprint, metadata,
	)
}

// resolveExistingCampaignTestPreviewAttempt maps a stored attempt to the only
// safe action for a retry. Terminal outcomes are returned without any provider
// work. A completed approval whose delivery was never claimed may claim and
// deliver exactly once; every state that may already have reached a provider
// is reported as in progress or uncertain instead of being resent.
func (s *CampaignFlowImpl) resolveExistingCampaignTestPreviewAttempt(
	ctx context.Context,
	attempt *models.CampaignReviewPreviewAttempt,
	campaign *models.Campaign,
	platform string,
	recipient string,
	fingerprint string,
	metadata *ClientMetadata,
) (*dto.SendCampaignTestMessageResponse, error) {
	if attempt == nil || campaign == nil {
		return nil, campaignTestPreviewAttemptError(
			attempt,
			campaignTestPreviewUnavailableCode,
			"campaign test review state is missing; the message was not sent",
			ErrCampaignReviewUnavailable,
		)
	}
	normalizedRecipient, err := normalizeOTPMobile(recipient)
	if err != nil {
		return nil, campaignTestPreviewAttemptError(
			attempt,
			campaignTestPreviewRecipientCode,
			"target phone number is invalid",
			ErrCampaignTestRecipientMissing,
		)
	}
	sendable := canTestSendCampaign(campaign.Status)
	matches := attempt.InputFingerprint == fingerprint
	// Finalization replaces the smart test budget with its calculated price.
	// Compare the original budget while still checking every other spec field.
	if !matches && !sendable && attempt.DeliveryState == models.CampaignReviewPreviewDeliveryAccepted &&
		campaign.Spec.UsesSmartTargeting() && campaign.Phase == models.CampaignPhaseTest {
		var snapshot struct {
			Budget json.RawMessage `json:"budget"`
		}
		if json.Unmarshal(attempt.InputSnapshot, &snapshot) == nil && len(snapshot.Budget) > 0 {
			original := *campaign
			original.Spec.Budget = nil
			if json.Unmarshal(snapshot.Budget, &original.Spec.Budget) == nil {
				hash, err := campaignTestPreviewFingerprint(&original, normalizedRecipient)
				matches = err == nil && hash == attempt.InputFingerprint
			}
		}
	}
	if attempt.CampaignID != campaign.ID || attempt.Recipient != normalizedRecipient || !matches {
		return nil, campaignTestPreviewAttemptError(
			attempt,
			campaignTestPreviewKeyConflictCode,
			"Idempotency-Key was already used for a different test message",
			ErrCampaignTestIdempotencyConflict,
		)
	}

	if !sendable && attempt.DeliveryState != models.CampaignReviewPreviewDeliveryAccepted {
		return nil, campaignTestStateError()
	}

	switch attempt.PreparationState {
	case models.CampaignReviewPreviewPreparationFailed:
		return nil, campaignTestPreviewAttemptError(
			attempt,
			campaignTestPreviewPreparationCode,
			"campaign test review preparation failed; the message was not sent",
			ErrCampaignReviewUnavailable,
		)
	case models.CampaignReviewPreviewPreparationPending:
		return nil, campaignTestPreviewAttemptError(
			attempt,
			campaignTestPreviewInProgressCode,
			"campaign test review is still in progress; the message was not sent again",
			ErrCampaignTestReviewInProgress,
		)
	case models.CampaignReviewPreviewPreparationCompleted:
	default:
		return nil, campaignTestPreviewAttemptError(
			attempt,
			campaignTestPreviewUnavailableCode,
			"campaign test review state is invalid",
			ErrCampaignReviewUnavailable,
		)
	}

	switch attempt.ReviewState {
	case models.CampaignReviewPreviewReviewFailed:
		return nil, campaignTestPreviewAttemptError(
			attempt,
			campaignTestPreviewUnavailableCode,
			"campaign test review could not be completed; the message was not sent",
			ErrCampaignReviewUnavailable,
		)
	case models.CampaignReviewPreviewReviewPending, models.CampaignReviewPreviewReviewProcessing:
		return nil, campaignTestPreviewAttemptError(
			attempt,
			campaignTestPreviewInProgressCode,
			"campaign test review is still in progress; the message was not sent again",
			ErrCampaignTestReviewInProgress,
		)
	case models.CampaignReviewPreviewReviewCompleted:
	default:
		return nil, campaignTestPreviewAttemptError(
			attempt,
			campaignTestPreviewUnavailableCode,
			"campaign test review state is invalid",
			ErrCampaignReviewUnavailable,
		)
	}

	finalResult := ""
	if attempt.FinalResult != nil {
		finalResult = *attempt.FinalResult
	}
	if finalResult != models.CampaignReviewFinalResultApproved || !campaignTestPreviewReviewComplete(attempt) {
		return nil, campaignTestPreviewBlockedError(attempt, finalResult)
	}

	switch attempt.DeliveryState {
	case models.CampaignReviewPreviewDeliveryAccepted:
		return &dto.SendCampaignTestMessageResponse{
			Message:      "Campaign test message was already sent",
			Platform:     platform,
			Recipient:    recipient,
			Delivery:     "accepted",
			ReviewID:     attempt.ID,
			ReviewResult: finalResult,
			Duplicate:    true,
		}, nil
	case models.CampaignReviewPreviewDeliveryFailed:
		return nil, campaignTestPreviewAttemptError(
			attempt,
			campaignTestPreviewDeliveryFailCode,
			"campaign test delivery failed; the same request will not be sent again",
			errors.New("campaign test delivery failed"),
		)
	case models.CampaignReviewPreviewDeliveryUncertain:
		return nil, campaignTestPreviewAttemptError(
			attempt,
			campaignTestPreviewDeliveryUnsafeCode,
			"campaign test delivery outcome is uncertain and will not be retried automatically",
			ErrCampaignTestDeliveryUncertain,
		)
	case models.CampaignReviewPreviewDeliveryClaimed:
		return nil, campaignTestPreviewAttemptError(
			attempt,
			campaignTestPreviewInProgressCode,
			"campaign test delivery is still in progress; the message was not sent again",
			ErrCampaignTestReviewInProgress,
		)
	case models.CampaignReviewPreviewDeliveryNotStarted:
		preparation, prepErr := previewPreparationFromAttempt(attempt)
		if prepErr != nil {
			return nil, campaignTestPreviewAttemptError(
				attempt,
				campaignTestPreviewUnavailableCode,
				"campaign test review preparation could not be restored",
				prepErr,
			)
		}
		return s.deliverCampaignTestPreviewAttempt(ctx, attempt, campaign, platform, recipient, preparation, metadata)
	default:
		return nil, campaignTestPreviewAttemptError(
			attempt,
			campaignTestPreviewUnavailableCode,
			"campaign test delivery state is invalid",
			ErrCampaignReviewUnavailable,
		)
	}
}

func campaignTestPreviewReviewComplete(attempt *models.CampaignReviewPreviewAttempt) bool {
	return attempt != nil && attempt.ScoreComplete != nil && *attempt.ScoreComplete
}

func campaignTestPreviewBlockedError(
	attempt *models.CampaignReviewPreviewAttempt,
	finalResult string,
) error {
	message := campaignTestPreviewBlockedMessage
	code := campaignTestPreviewBlockedCode
	if !campaignTestPreviewReviewComplete(attempt) {
		message = campaignTestPreviewIncompleteMessage
		code = campaignTestPreviewUnavailableCode
	}
	err := campaignTestPreviewAttemptError(attempt, code, message, ErrCampaignTestReviewNotApproved)
	err.(*CampaignTestPreviewError).FinalResult = finalResult
	return err
}

// deliverCampaignTestPreviewAttempt claims the single-use delivery gate and
// records the acknowledged, rejected or uncertain outcome before returning.
func campaignTestPreviewTimeoutError(attempt *models.CampaignReviewPreviewAttempt) error {
	return campaignTestPreviewAttemptError(attempt, campaignTestPreviewUnavailableCode, "campaign test review timeout is invalid; the message was not sent", ErrCampaignReviewUnavailable)
}

func (s *CampaignFlowImpl) deliverCampaignTestPreviewAttempt(
	ctx context.Context,
	attempt *models.CampaignReviewPreviewAttempt,
	campaign *models.Campaign,
	platform string,
	recipient string,
	preparation campaignTestPreviewPreparation,
	metadata *ClientMetadata,
) (*dto.SendCampaignTestMessageResponse, error) {
	if s.previewTimeoutInvalid {
		return nil, campaignTestPreviewTimeoutError(attempt)
	}
	if attempt == nil || campaign == nil {
		return nil, campaignTestPreviewAttemptError(
			attempt,
			campaignTestPreviewUnavailableCode,
			"campaign test review state is missing; the message was not sent",
			ErrCampaignReviewUnavailable,
		)
	}
	finalResult := ""
	if attempt.FinalResult != nil {
		finalResult = *attempt.FinalResult
	}
	if finalResult != models.CampaignReviewFinalResultApproved || !campaignTestPreviewReviewComplete(attempt) {
		return nil, campaignTestPreviewBlockedError(attempt, finalResult)
	}
	if s.campaignRepo == nil {
		return nil, campaignTestPreviewAttemptError(
			attempt,
			campaignTestPreviewUnavailableCode,
			"campaign test inputs could not be rechecked; the message was not sent",
			ErrCampaignReviewUnavailable,
		)
	}
	current, err := s.campaignRepo.ByID(ctx, campaign.ID)
	if err != nil {
		return nil, campaignTestPreviewAttemptError(
			attempt,
			campaignTestPreviewUnavailableCode,
			"campaign test inputs could not be rechecked; the message was not sent",
			err,
		)
	}
	currentFingerprint, fingerprintErr := campaignTestPreviewFingerprint(current, attempt.Recipient)
	inputsMatch := fingerprintErr == nil && current != nil &&
		current.ID == campaign.ID && current.UUID == campaign.UUID &&
		current.CustomerID == attempt.CustomerID && canTestSendCampaign(current.Status) &&
		currentFingerprint == attempt.InputFingerprint
	if inputsMatch && platform == models.CampaignPlatformSMS && current != nil {
		if _, accessErr := s.fetchAssignedLineNumber(ctx, current.CustomerID, current.Spec.LineNumber); accessErr != nil {
			code := "LINE_NUMBER_UNAVAILABLE"
			message := "Line number is unavailable"
			if errors.Is(accessErr, ErrLineNumberNotAssigned) {
				code = "LINE_NUMBER_NOT_ASSIGNED"
				message = "Line number is not assigned to this customer"
			}
			return nil, campaignTestPreviewAttemptError(attempt, code, message, accessErr)
		}
	}
	if inputsMatch && (preparation.LinePriceFactor != nil || preparation.SegmentFactor != nil) {
		line, segment := s.reviewPreviewPricingFactors(ctx, current)
		inputsMatch = previewPriceFactorEqual(preparation.LinePriceFactor, line) &&
			previewPriceFactorEqual(preparation.SegmentFactor, segment)
	}
	if !inputsMatch {
		invalidateCtx, invalidateCancel := campaignTestPreviewContext(ctx)
		invalidateErr := s.previewAttemptRepo.InvalidateReview(invalidateCtx, attempt.ID, "CAMPAIGN_INPUTS_CHANGED")
		invalidateCancel()
		return nil, campaignTestPreviewAttemptError(
			attempt,
			campaignTestPreviewInputsChangedCode,
			"campaign inputs changed during review; the message was not sent",
			errors.Join(ErrCampaignTestIdempotencyConflict, invalidateErr),
		)
	}
	campaign = current
	claimCtx, claimCancel := campaignTestPreviewContext(ctx)
	err = s.previewAttemptRepo.ClaimDelivery(claimCtx, attempt.ID)
	claimCancel()
	if err != nil {
		lookupCtx, cancel := campaignTestPreviewContext(ctx)
		defer cancel()
		stored, lookupErr := s.previewAttemptRepo.ByIdempotencyKey(lookupCtx, attempt.CustomerID, attempt.IdempotencyKey)
		if lookupErr != nil || stored == nil || stored.DeliveryState == models.CampaignReviewPreviewDeliveryNotStarted {
			return nil, campaignTestPreviewAttemptError(attempt, campaignTestPreviewUnavailableCode,
				"campaign test delivery could not be claimed; retry with the same key", errors.Join(err, lookupErr))
		}
		return s.resolveExistingCampaignTestPreviewAttempt(ctx, stored, campaign, platform, recipient, attempt.InputFingerprint, metadata)
	}

	contacted := false
	dispatch := func(
		sendCtx context.Context,
		dispatchPlatform string,
		dispatchRecipient string,
		send func(context.Context) error,
	) (entered bool, sendErr error) {
		if platform == models.CampaignPlatformSMS {
			sendCtx = scheduler.WithSingleSMSSubmission(sendCtx)
			if _, err := s.fetchAssignedLineNumber(sendCtx, campaign.CustomerID, campaign.Spec.LineNumber); err != nil {
				return false, err
			}
		}
		contacted = true
		defer func() {
			if recovered := recover(); recovered != nil {
				sendErr = fmt.Errorf("campaign test provider panic: %v", recovered)
			}
		}()
		return s.syncCampaignTestSendDispatch(sendCtx, dispatchPlatform, dispatchRecipient, send)
	}

	softErr, hardErr := s.deliverCampaignTestMessage(
		ctx, *campaign, platform, recipient, preparation.Body, dispatch,
	)
	if hardErr != nil {
		return nil, s.failCampaignTestPreviewDelivery(
			ctx, attempt, campaign, platform, recipient, preparation, metadata, contacted, hardErr,
		)
	}

	recordCtx, recordCancel := campaignTestPreviewContext(ctx)
	recordErr := s.previewAttemptRepo.RecordDelivery(
		recordCtx, attempt.ID, models.CampaignReviewPreviewDeliveryAccepted, "",
	)
	recordCancel()
	var warning *string
	if recordErr != nil {
		// The provider accepted the message. Reporting a failure here would
		// invite a retry that could deliver it twice, so the accepted outcome
		// is returned and the persistence error is logged instead.
		log.Printf("campaign test preview %d: provider accepted but delivery state was not recorded: %v", attempt.ID, recordErr)
		msg := "Message was accepted by the provider but its delivery state could not be recorded"
		warning = &msg
	}
	if softErr != nil {
		msg := fmt.Sprintf("Provider call returned a warning: %v", softErr)
		warning = &msg
	}
	s.auditCampaignTestPreview(ctx, campaign, platform, recipient, preparation, "accepted", false, softErr, metadata, attempt.ID)

	return &dto.SendCampaignTestMessageResponse{
		Message:      "Campaign test message accepted after automatic review",
		Platform:     platform,
		Recipient:    recipient,
		Delivery:     "accepted",
		ReviewID:     attempt.ID,
		ReviewResult: finalResult,
		Warning:      warning,
	}, nil
}

func previewPriceFactorEqual(a, b *float64) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

// failCampaignTestPreviewDelivery records whether provider code was entered.
// A definitive rejection is a failure even after contact. Other errors after
// contact leave delivery uncertain because the provider may have accepted it.
func (s *CampaignFlowImpl) failCampaignTestPreviewDelivery(
	ctx context.Context,
	attempt *models.CampaignReviewPreviewAttempt,
	campaign *models.Campaign,
	platform string,
	recipient string,
	preparation campaignTestPreviewPreparation,
	metadata *ClientMetadata,
	contacted bool,
	hardErr error,
) error {
	deliveryState := models.CampaignReviewPreviewDeliveryFailed
	technicalCode := "DELIVERY_FAILED"
	errorCode := campaignTestPreviewDeliveryFailCode
	message := "campaign test delivery failed; the same request will not be sent again"
	baseErr := hardErr
	if contacted && !errors.Is(hardErr, scheduler.ErrSMSSubmissionRejected) {
		deliveryState = models.CampaignReviewPreviewDeliveryUncertain
		technicalCode = "DELIVERY_UNCERTAIN"
		errorCode = campaignTestPreviewDeliveryUnsafeCode
		message = "campaign test delivery outcome is uncertain and will not be retried automatically"
		baseErr = fmt.Errorf("%w: %v", ErrCampaignTestDeliveryUncertain, hardErr)
	} else {
		switch {
		case errors.Is(hardErr, ErrLineNumberNotAssigned):
			technicalCode = "LINE_NUMBER_NOT_ASSIGNED"
			errorCode = "LINE_NUMBER_NOT_ASSIGNED"
			message = "Line number is not assigned to this customer"
		case errors.Is(hardErr, ErrLineNumberUnavailable):
			technicalCode = "LINE_NUMBER_UNAVAILABLE"
			errorCode = "LINE_NUMBER_UNAVAILABLE"
			message = "Line number is unavailable"
		}
	}
	recordCtx, recordCancel := campaignTestPreviewContext(ctx)
	recordErr := s.previewAttemptRepo.RecordDelivery(recordCtx, attempt.ID, deliveryState, technicalCode)
	recordCancel()
	if recordErr != nil {
		log.Printf("campaign test preview %d: failed to record %s delivery: %v", attempt.ID, deliveryState, recordErr)
	}
	s.auditCampaignTestPreview(
		ctx, campaign, platform, recipient, preparation, string(deliveryState), true, hardErr, metadata, attempt.ID,
	)
	return campaignTestPreviewAttemptError(attempt, errorCode, message, baseErr)
}

func (s *CampaignFlowImpl) auditCampaignTestPreview(
	ctx context.Context,
	campaign *models.Campaign,
	platform string,
	recipient string,
	preparation campaignTestPreviewPreparation,
	delivery string,
	hasError bool,
	auditErr error,
	metadata *ClientMetadata,
	attemptID uint64,
) {
	if campaign == nil || s.auditRepo == nil {
		return
	}
	description := map[string]any{
		"campaign_id":      campaign.ID,
		"campaign_uuid":    campaign.UUID.String(),
		"platform":         platform,
		"delivery":         delivery,
		"recipient_masked": maskPhoneNumber(recipient),
		"review_id":        attemptID,
		"reviewed":         true,
	}
	if preparation.ResolvedLink != nil {
		description["fake_resolved_link"] = *preparation.ResolvedLink
	}
	encoded, _ := json.Marshal(description)
	var errorMessage *string
	if auditErr != nil {
		value := auditErr.Error()
		errorMessage = &value
	}
	auditCtx, auditCancel := campaignTestPreviewContext(ctx)
	defer auditCancel()
	customer := &models.Customer{ID: campaign.CustomerID}
	_ = s.createAuditLog(
		auditCtx,
		customer,
		models.AuditActionCampaignTestSend,
		string(encoded),
		!hasError,
		errorMessage,
		metadata,
	)
}

func previewBoolPtr(value bool) *bool {
	return &value
}
