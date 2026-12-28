package businessflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/app/services"
	"github.com/amirphl/Yamata-no-Orochi/config"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
	"github.com/amirphl/Yamata-no-Orochi/utils"
)

const (
	campaignReviewAutoApprovedNotification = "campaign_review_auto_approved"
	campaignReviewBaleRecipient            = "bale"
)

var (
	// ErrCampaignReviewApprovalInProgress reports that another dispatch owns
	// the durable approval claim. The caller must not start a second approval.
	ErrCampaignReviewApprovalInProgress = errors.New("campaign review approval is already in progress")
	// ErrCampaignReviewInputChanged reports that the locked campaign no longer
	// matches the frozen review snapshot.
	ErrCampaignReviewInputChanged = errors.New("campaign review input changed before approval")
	// ErrCampaignReviewApprovalUnavailable reports that the guarded approval
	// path was invoked without the repositories it needs.
	ErrCampaignReviewApprovalUnavailable = errors.New("campaign review approval is unavailable")
)

// ReviewedCampaignApprovalExecutor performs the transactional approval shared
// with the administrator path. Implementations must re-read the campaign under
// its row lock and must return only after the budget transition commits.
type ReviewedCampaignApprovalExecutor interface {
	ApproveCampaignForReview(
		ctx context.Context,
		review *models.CampaignReview,
		at time.Time,
	) (*models.Campaign, *models.Customer, error)
}

// CampaignReviewApproverImpl connects the guarded review approval to the
// campaign approval transaction and deduplicates post-approval notifications.
type CampaignReviewApproverImpl struct {
	adminNotifier services.AdminNotifier
	executor      ReviewedCampaignApprovalExecutor
	notifications repository.CampaignReviewNotificationRepository
	notifier      services.NotificationService
	adminConfig   config.AdminConfig
	now           func() time.Time
}

var _ CampaignReviewApprover = (*CampaignReviewApproverImpl)(nil)

// NewCampaignReviewApprover creates the production approver. The executor is
// required; notification dependencies are optional so approval still succeeds
// when delivery is unavailable.
func NewCampaignReviewApprover(
	adminNotifier services.AdminNotifier,
	executor ReviewedCampaignApprovalExecutor,
	notifications repository.CampaignReviewNotificationRepository,
	notifier services.NotificationService,
	adminConfig config.AdminConfig,
) CampaignReviewApprover {
	return &CampaignReviewApproverImpl{
		adminNotifier: adminNotifier,
		executor:      executor,
		notifications: notifications,
		notifier:      notifier,
		adminConfig:   adminConfig,
		now:           time.Now,
	}
}

// ApproveReviewedCampaign performs the approval transaction and then attempts
// best-effort notifications. Notification failures never turn a committed
// approval into a failure: the campaign is already approved and the ledger
// records the delivery outcome.
func (s *CampaignReviewApproverImpl) ApproveReviewedCampaign(
	ctx context.Context,
	campaign *models.Campaign,
	review *models.CampaignReview,
) error {
	if s == nil || s.executor == nil || campaign == nil || review == nil {
		return ErrCampaignReviewApprovalUnavailable
	}
	if campaign.ID != review.CampaignID {
		return models.ErrCampaignReviewIdentityMismatch
	}
	approved, customer, err := s.executor.ApproveCampaignForReview(ctx, review, s.now().UTC())
	if err != nil {
		return err
	}
	if approved == nil {
		return ErrCampaignNotFound
	}
	s.notifyApproved(approved, customer)
	return nil
}

func (s *CampaignReviewApproverImpl) notifyApproved(campaign *models.Campaign, customer *models.Customer) {
	if s.notifications == nil || campaign == nil {
		return
	}
	title := campaign.UUID.String()
	if campaign.Spec.Title != nil && strings.TrimSpace(*campaign.Spec.Title) != "" {
		title = *campaign.Spec.Title
	}
	recipients := make(map[string]*int64)
	if customer != nil {
		recipient := normalizeIranMobile(strings.TrimSpace(customer.RepresentativeMobile))
		if recipient != "" {
			customerID := int64(customer.ID)
			recipients[recipient] = &customerID
		}
	}
	for _, mobile := range s.adminConfig.ActiveMobiles() {
		recipient := normalizeIranMobile(strings.TrimSpace(mobile))
		if recipient != "" {
			if _, exists := recipients[recipient]; !exists {
				recipients[recipient] = nil
			}
		}
	}
	if s.adminNotifier != nil {
		available, hasAvailability := s.adminNotifier.(interface{ Available() bool })
		if !hasAvailability || available.Available() {
			message := fmt.Sprintf("Campaign automatically approved after review:\n%s", title)
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				s.deliverOnce(ctx, campaign.ID, campaignReviewBaleRecipient, "BALE_SEND_FAILED", func(ctx context.Context) error {
					return services.NotifyAdmin(ctx, s.adminNotifier, message)
				})
			}()
		}
	}
	if s.notifier == nil || len(recipients) == 0 {
		return
	}

	notificationCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	for recipient, customerID := range recipients {
		message := fmt.Sprintf("Campaign automatically approved after review:\n%s", title)
		if customerID != nil {
			message = fmt.Sprintf("Your campaign '%s' has been approved.", title)
		}
		s.deliverOnce(notificationCtx, campaign.ID, recipient, "SMS_SEND_FAILED", func(ctx context.Context) error {
			return s.notifier.SendSMS(ctx, recipient, message, customerID)
		})
	}
}

// deliverOnce claims the campaign/type/recipient ledger key before calling the
// provider. Any existing claim suppresses the send, including a failed or
// uncertain prior attempt, because a repeated notification cannot be recalled.
func (s *CampaignReviewApproverImpl) deliverOnce(
	ctx context.Context,
	campaignID uint,
	recipient, failureCode string,
	send func(context.Context) error,
) {
	notification := &models.CampaignReviewNotification{
		CampaignID:       campaignID,
		NotificationType: campaignReviewAutoApprovedNotification,
		Recipient:        recipient,
		DeliveryState:    models.CampaignReviewNotificationPending,
	}
	if err := s.notifications.Claim(ctx, notification); err != nil {
		if !errors.Is(err, repository.ErrCampaignReviewNotificationExists) {
			log.Printf("campaign review notification claim failed for campaign %d: %v", campaignID, err)
		}
		return
	}

	attemptedAt := s.now().UTC()
	notification.AttemptedAt = &attemptedAt
	notification.DeliveryState = models.CampaignReviewNotificationAttempted
	if err := s.notifications.Update(ctx, notification); err != nil {
		log.Printf("campaign review notification attempt could not be recorded for campaign %d: %v", campaignID, err)
		return
	}

	sendErr := send(ctx)
	if sendErr != nil {
		code := failureCode
		notification.ErrorCode = &code
		notification.DeliveryState = models.CampaignReviewNotificationFailed
	} else {
		notification.ErrorCode = nil
		notification.DeliveryState = models.CampaignReviewNotificationAccepted
	}
	if err := s.notifications.Update(ctx, notification); err != nil {
		log.Printf("campaign review notification result could not be recorded for campaign %d: %v", campaignID, err)
	}
}

// ApproveCampaignForReview is the review-facing entry point into the shared
// approval transaction. It returns the committed campaign and owner so the
// approver can enqueue deduplicated notifications.
func (s *AdminCampaignFlowImpl) ApproveCampaignForReview(
	ctx context.Context,
	review *models.CampaignReview,
	at time.Time,
) (*models.Campaign, *models.Customer, error) {
	if s == nil || review == nil || review.ID == 0 {
		return nil, nil, ErrCampaignReviewApprovalUnavailable
	}
	if at.IsZero() {
		at = utils.UTCNow()
	}
	campaign, customer, err := s.approveCampaign(ctx, campaignApprovalInput{
		campaignID: review.CampaignID,
		source:     models.CampaignApprovalReviewSource,
		operation:  models.CampaignApprovalDebitOperation,
		review:     review,
		at:         at.UTC(),
	})
	if err != nil {
		logAdminAction(ctx, s.auditRepo, models.AuditActionCampaignReviewAutoApproved, "Automatic campaign approval failed", false, nil, map[string]any{
			"campaign_id": review.CampaignID,
			"review_id":   review.ID,
		}, err)
		return nil, nil, NewBusinessError("CAMPAIGN_REVIEW_APPROVAL_FAILED", "Failed to approve reviewed campaign", err)
	}
	var customerID *uint
	if customer != nil {
		customerID = &customer.ID
	}
	logAdminAction(ctx, s.auditRepo, models.AuditActionCampaignReviewAutoApproved, "Campaign automatically approved after review", true, customerID, map[string]any{
		"campaign_id": review.CampaignID,
		"review_id":   review.ID,
	}, nil)
	return campaign, customer, nil
}

// rebuildReviewInputForApproval rebuilds the campaign-derived facts from the
// locked row and retains the snapshot-only facts that cannot change after
// finalization. Comparing its hash with the stored hash catches every campaign
// edit, including changes to the short-link domain or the rendered body that a
// field-by-field comparison could miss.
func rebuildReviewInputForApproval(
	snapshot models.CampaignReviewInput,
	campaign *models.Campaign,
) models.CampaignReviewInput {
	fresh := campaignReviewCampaignFacts(campaign)
	fresh.ReviewType = snapshot.ReviewType
	fresh.PolicyVersion = snapshot.PolicyVersion
	fresh.DestinationPolicyBrands = snapshot.DestinationPolicyBrands
	fresh.LinePriceFactor = snapshot.LinePriceFactor
	fresh.SegmentFactor = snapshot.SegmentFactor
	fresh.AccountUUID = snapshot.AccountUUID
	fresh.AccountType = snapshot.AccountType
	fresh.TotalCost = snapshot.TotalCost
	// The owning-account diagnostic is not campaign-derived. Keep it, drop the
	// render diagnostic from the snapshot, and append the rebuilt one so the
	// order matches the review that produced the stored hash.
	diagnostics := make([]models.CampaignReviewStageError, 0, len(snapshot.PreparationDiagnostics)+len(fresh.PreparationDiagnostics))
	for _, diagnostic := range snapshot.PreparationDiagnostics {
		if diagnostic.Code != campaignReviewRenderedBodyDiagnosticCode {
			diagnostics = append(diagnostics, diagnostic)
		}
	}
	fresh.PreparationDiagnostics = append(diagnostics, fresh.PreparationDiagnostics...)
	return fresh
}

// resolveReviewForApproval rechecks and resolves the review while the campaign
// row is locked. The flow's earlier eligibility check closes the normal race,
// and this check closes the remaining window between that read and the budget
// transaction.
func (s *AdminCampaignFlowImpl) resolveReviewForApproval(
	ctx context.Context,
	campaign *models.Campaign,
	review *models.CampaignReview,
	at time.Time,
	totalCost uint64,
) error {
	if s == nil || s.reviewRepo == nil {
		return ErrCampaignReviewApprovalUnavailable
	}
	if review == nil || review.ID == 0 || review.CampaignID != campaign.ID {
		return models.ErrCampaignReviewIdentityMismatch
	}
	if err := s.reviewRepo.LockForUpdate(ctx, campaign.ID); err != nil {
		return err
	}
	stored, err := s.reviewRepo.ByCampaignID(ctx, campaign.ID)
	if err != nil {
		return err
	}
	if stored == nil || stored.ID != review.ID {
		return models.ErrCampaignReviewIdentityMismatch
	}
	if stored.ApprovalProgress == nil || *stored.ApprovalProgress != models.CampaignReviewApprovalInProgress {
		return ErrCampaignReviewApprovalInProgress
	}
	var snapshot models.CampaignReviewInput
	if err := json.Unmarshal(stored.InputSnapshot, &snapshot); err != nil {
		return fmt.Errorf("decode campaign review input snapshot: %w", err)
	}
	fresh := rebuildReviewInputForApproval(snapshot, campaign)
	if !fresh.MatchesCampaign(campaign) || fresh.TotalCost != totalCost {
		return ErrCampaignReviewInputChanged
	}
	freshHash, err := fresh.Hash()
	if err != nil {
		return err
	}
	if freshHash != stored.InputHash {
		return ErrCampaignReviewInputChanged
	}
	eligible, err := stored.ApprovalEligible(fresh)
	if err != nil {
		return err
	}
	if !eligible {
		return ErrCampaignReviewInputChanged
	}
	if err := stored.MarkApproved(at); err != nil {
		return err
	}
	if err := s.reviewRepo.Update(ctx, stored); err != nil {
		return err
	}
	*review = *stored
	return nil
}

// supersedeOpenReview records that a caller resolved the campaign
// outside the automatic path. The campaign lock is already held, and locking
// the review row keeps the write ordered with the review pipeline.
func supersedeOpenReview(
	ctx context.Context,
	repo repository.CampaignReviewRepository,
	campaign *models.Campaign,
	at time.Time,
) error {
	if repo == nil {
		return nil
	}
	if err := repo.LockForUpdate(ctx, campaign.ID); err != nil {
		return err
	}
	stored, err := repo.ByCampaignID(ctx, campaign.ID)
	if err != nil {
		if errors.Is(err, repository.ErrCampaignReviewNotFound) {
			return nil
		}
		return err
	}
	if stored == nil || stored.Progress == models.CampaignReviewProgressApproved || stored.Progress == models.CampaignReviewProgressSuperseded {
		return nil
	}
	if err := stored.MarkSuperseded(at); err != nil {
		return err
	}
	return repo.Update(ctx, stored)
}
