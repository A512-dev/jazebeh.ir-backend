package businessflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/config"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
	"github.com/google/uuid"
)

type campaignReviewApprovalTestExecutor struct {
	campaign *models.Campaign
	customer *models.Customer
	err      error
	calls    int
}

func (e *campaignReviewApprovalTestExecutor) ApproveCampaignForReview(
	context.Context,
	*models.CampaignReview,
	time.Time,
) (*models.Campaign, *models.Customer, error) {
	e.calls++
	return e.campaign, e.customer, e.err
}

type campaignReviewApprovalTestNotifications struct {
	claims    map[string]*models.CampaignReviewNotification
	updates   int
	claimErr  error
	updateErr error
}

func campaignReviewApprovalNotificationKey(campaignID uint, notificationType, recipient string) string {
	return fmt.Sprintf("%d/%s/%s", campaignID, notificationType, recipient)
}

func (r *campaignReviewApprovalTestNotifications) Claim(_ context.Context, notification *models.CampaignReviewNotification) error {
	if r.claimErr != nil {
		return r.claimErr
	}
	if r.claims == nil {
		r.claims = make(map[string]*models.CampaignReviewNotification)
	}
	key := campaignReviewApprovalNotificationKey(notification.CampaignID, notification.NotificationType, notification.Recipient)
	if _, exists := r.claims[key]; exists {
		return fmt.Errorf("%w: %s", repository.ErrCampaignReviewNotificationExists, key)
	}
	copy := *notification
	r.claims[key] = &copy
	notification.ID = uint64(len(r.claims))
	return nil
}

func (r *campaignReviewApprovalTestNotifications) ByRecipient(_ context.Context, campaignID uint, notificationType, recipient string) (*models.CampaignReviewNotification, error) {
	notification, ok := r.claims[campaignReviewApprovalNotificationKey(campaignID, notificationType, recipient)]
	if !ok {
		return nil, repository.ErrCampaignReviewNotificationNotFound
	}
	return notification, nil
}

func (r *campaignReviewApprovalTestNotifications) Update(_ context.Context, notification *models.CampaignReviewNotification) error {
	if r.updateErr != nil {
		return r.updateErr
	}
	r.updates++
	key := campaignReviewApprovalNotificationKey(notification.CampaignID, notification.NotificationType, notification.Recipient)
	copy := *notification
	r.claims[key] = &copy
	return nil
}

type campaignReviewApprovalTestNotifier struct {
	calls       []string
	failures    map[string]error
	customerIDs map[string]*int64
}

func (n *campaignReviewApprovalTestNotifier) SendSMS(_ context.Context, mobile, _ string, customerID *int64) error {
	n.calls = append(n.calls, mobile)
	if n.failures != nil {
		if err := n.failures[mobile]; err != nil {
			return err
		}
	}
	if n.customerIDs == nil {
		n.customerIDs = make(map[string]*int64)
	}
	n.customerIDs[mobile] = customerID
	return nil
}

func (n *campaignReviewApprovalTestNotifier) SendSMSBulk(context.Context, []string, string, *int64) error {
	return nil
}

func (n *campaignReviewApprovalTestNotifier) SendEmail(string, string, string) error {
	return nil
}

func campaignReviewApprovalTestCampaign() (*models.Campaign, *models.Customer) {
	title := "Approved campaign"
	campaign := &models.Campaign{
		ID:   41,
		UUID: uuid.MustParse("1f0f5e1c-0000-0000-0000-000000000041"),
		Spec: models.CampaignSpec{Title: &title},
	}
	customer := &models.Customer{
		ID:                   9,
		RepresentativeMobile: "09121234567",
	}
	return campaign, customer
}

func TestCampaignReviewApproverNotifiesEachNormalizedRecipientOnce(t *testing.T) {
	campaign, customer := campaignReviewApprovalTestCampaign()
	executor := &campaignReviewApprovalTestExecutor{campaign: campaign, customer: customer}
	notifications := &campaignReviewApprovalTestNotifications{}
	notifier := &campaignReviewApprovalTestNotifier{}
	adminConfig := config.AdminConfig{Mobiles: []string{"09121234567", "09350000000"}}
	approver := NewCampaignReviewApprover(nil, executor, notifications, notifier, adminConfig).(*CampaignReviewApproverImpl)
	approver.now = func() time.Time { return time.Date(2026, 8, 1, 10, 0, 0, 0, time.UTC) }

	review := &models.CampaignReview{ID: 7, CampaignID: campaign.ID}
	if err := approver.ApproveReviewedCampaign(context.Background(), campaign, review); err != nil {
		t.Fatalf("ApproveReviewedCampaign() error = %v", err)
	}
	if executor.calls != 1 {
		t.Fatalf("executor calls = %d, want 1", executor.calls)
	}
	if len(notifications.claims) != 2 {
		t.Fatalf("ledger claims = %d, want 2: %+v", len(notifications.claims), notifications.claims)
	}
	if len(notifier.calls) != 2 {
		t.Fatalf("SMS calls = %d, want 2: %v", len(notifier.calls), notifier.calls)
	}
	for _, recipient := range []string{"989121234567", "989350000000"} {
		claim := notifications.claims[campaignReviewApprovalNotificationKey(campaign.ID, campaignReviewAutoApprovedNotification, recipient)]
		if claim == nil || claim.DeliveryState != models.CampaignReviewNotificationAccepted {
			t.Fatalf("ledger claim for %s = %+v, want accepted", recipient, claim)
		}
	}
	if notifier.customerIDs["989121234567"] == nil {
		t.Fatal("the customer SMS lost its customer id")
	}
	if notifier.customerIDs["989350000000"] != nil {
		t.Fatal("the admin SMS must not be attributed to the customer")
	}
}

func TestCampaignReviewApproverSuppressesAnExistingLedgerClaim(t *testing.T) {
	campaign, customer := campaignReviewApprovalTestCampaign()
	executor := &campaignReviewApprovalTestExecutor{campaign: campaign, customer: customer}
	notifications := &campaignReviewApprovalTestNotifications{claims: map[string]*models.CampaignReviewNotification{
		campaignReviewApprovalNotificationKey(campaign.ID, campaignReviewAutoApprovedNotification, "989121234567"): {
			CampaignID:       campaign.ID,
			NotificationType: campaignReviewAutoApprovedNotification,
			Recipient:        "989121234567",
			DeliveryState:    models.CampaignReviewNotificationFailed,
		},
	}}
	notifier := &campaignReviewApprovalTestNotifier{}
	approver := NewCampaignReviewApprover(nil, executor, notifications, notifier, config.AdminConfig{}).(*CampaignReviewApproverImpl)

	if err := approver.ApproveReviewedCampaign(context.Background(), campaign, &models.CampaignReview{ID: 7, CampaignID: campaign.ID}); err != nil {
		t.Fatalf("ApproveReviewedCampaign() error = %v", err)
	}
	if len(notifier.calls) != 0 {
		t.Fatalf("SMS calls = %v, want none for an existing claim", notifier.calls)
	}
}

func TestCampaignReviewApproverReturnsExecutorFailureWithoutNotifying(t *testing.T) {
	campaign, customer := campaignReviewApprovalTestCampaign()
	approvalErr := errors.New("approval unavailable")
	executor := &campaignReviewApprovalTestExecutor{campaign: campaign, customer: customer, err: approvalErr}
	notifications := &campaignReviewApprovalTestNotifications{}
	notifier := &campaignReviewApprovalTestNotifier{}
	approver := NewCampaignReviewApprover(nil, executor, notifications, notifier, config.AdminConfig{})

	err := approver.ApproveReviewedCampaign(context.Background(), campaign, &models.CampaignReview{ID: 7, CampaignID: campaign.ID})
	if !errors.Is(err, approvalErr) {
		t.Fatalf("ApproveReviewedCampaign() error = %v, want approval failure", err)
	}
	if len(notifications.claims) != 0 || len(notifier.calls) != 0 {
		t.Fatal("a failed approval must not enqueue notifications")
	}
}

func TestCampaignReviewApproverRecordsFailedDelivery(t *testing.T) {
	campaign, customer := campaignReviewApprovalTestCampaign()
	executor := &campaignReviewApprovalTestExecutor{campaign: campaign, customer: customer}
	notifications := &campaignReviewApprovalTestNotifications{}
	notifier := &campaignReviewApprovalTestNotifier{failures: map[string]error{"989121234567": errors.New("provider down")}}
	approver := NewCampaignReviewApprover(nil, executor, notifications, notifier, config.AdminConfig{}).(*CampaignReviewApproverImpl)

	if err := approver.ApproveReviewedCampaign(context.Background(), campaign, &models.CampaignReview{ID: 7, CampaignID: campaign.ID}); err != nil {
		t.Fatalf("ApproveReviewedCampaign() error = %v, want notification failure to be best-effort", err)
	}
	claim := notifications.claims[campaignReviewApprovalNotificationKey(campaign.ID, campaignReviewAutoApprovedNotification, "989121234567")]
	if claim == nil || claim.DeliveryState != models.CampaignReviewNotificationFailed || claim.ErrorCode == nil {
		t.Fatalf("ledger claim = %+v, want failed with an error code", claim)
	}
}

func TestRebuildReviewInputForApprovalMatchesTheFrozenHash(t *testing.T) {
	campaign := campaignReviewTestCampaign(models.CampaignStatusWaitingForApproval)
	schedule := time.Date(2026, 9, 1, 12, 30, 0, 0, time.UTC)
	audience := uint64(1200)
	campaign.Spec.ScheduleAt = &schedule
	campaign.Spec.Level2s = []string{"one", "two"}
	campaign.Spec.Tags = []string{"tag"}
	campaign.NumAudience = &audience
	flow, _, _ := newCampaignReviewTestFlow(campaign, nil, nil)
	frozen, err := flow.reviewInput(context.Background(), campaign, 1500)
	if err != nil {
		t.Fatalf("reviewInput() error = %v", err)
	}
	frozenHash, err := frozen.Hash()
	if err != nil {
		t.Fatalf("Hash() error = %v", err)
	}

	// Approval decodes the stored snapshot, so the comparison must survive the
	// JSON round trip instead of relying on in-memory pointers.
	encoded, err := json.Marshal(frozen)
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	var snapshot models.CampaignReviewInput
	if err := json.Unmarshal(encoded, &snapshot); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}
	rebuilt := rebuildReviewInputForApproval(snapshot, campaign)
	rebuiltHash, err := rebuilt.Hash()
	if err != nil {
		t.Fatalf("rebuilt Hash() error = %v", err)
	}
	if rebuiltHash != frozenHash {
		t.Fatalf("rebuilt hash = %s, want frozen hash %s", rebuiltHash, frozenHash)
	}
}

func TestRebuildReviewInputForApprovalDetectsShortLinkDomainChanges(t *testing.T) {
	campaign := campaignReviewTestCampaign(models.CampaignStatusWaitingForApproval)
	flow, _, _ := newCampaignReviewTestFlow(campaign, nil, nil)
	frozen, err := flow.reviewInput(context.Background(), campaign, 1500)
	if err != nil {
		t.Fatalf("reviewInput() error = %v", err)
	}
	frozenHash, err := frozen.Hash()
	if err != nil {
		t.Fatalf("Hash() error = %v", err)
	}

	changed := *campaign
	domain := "https://short.example"
	changed.Spec.ShortLinkDomain = &domain
	if !frozen.MatchesCampaign(&changed) {
		t.Fatal("MatchesCampaign() rejected a field it does not compare; the test setup is invalid")
	}
	rebuilt := rebuildReviewInputForApproval(frozen, &changed)
	rebuiltHash, err := rebuilt.Hash()
	if err != nil {
		t.Fatalf("rebuilt Hash() error = %v", err)
	}
	if rebuiltHash == frozenHash {
		t.Fatal("the rebuilt hash did not change after the short-link domain changed")
	}
}

func TestRebuildReviewInputForApprovalPreservesTheAccountDiagnostic(t *testing.T) {
	campaign := campaignReviewTestCampaign(models.CampaignStatusWaitingForApproval)
	flow, _, _ := newCampaignReviewTestFlow(campaign, nil, nil)
	flow.customerRepo = &campaignReviewTestCustomerRepository{err: errors.New("account lookup failed")}
	frozen, err := flow.reviewInput(context.Background(), campaign, 1500)
	if err != nil {
		t.Fatalf("reviewInput() error = %v", err)
	}
	if len(frozen.PreparationDiagnostics) != 1 || frozen.PreparationDiagnostics[0].Code != campaignReviewAccountDiagnosticCode {
		t.Fatalf("preparation diagnostics = %+v, want the account diagnostic", frozen.PreparationDiagnostics)
	}
	frozenHash, err := frozen.Hash()
	if err != nil {
		t.Fatalf("Hash() error = %v", err)
	}

	rebuilt := rebuildReviewInputForApproval(frozen, campaign)
	rebuiltHash, err := rebuilt.Hash()
	if err != nil {
		t.Fatalf("rebuilt Hash() error = %v", err)
	}
	if rebuiltHash != frozenHash {
		t.Fatalf("rebuilt hash = %s, want frozen hash %s", rebuiltHash, frozenHash)
	}
	if len(rebuilt.PreparationDiagnostics) != 1 || rebuilt.PreparationDiagnostics[0].Code != campaignReviewAccountDiagnosticCode {
		t.Fatalf("rebuilt diagnostics = %+v, want only the preserved account diagnostic", rebuilt.PreparationDiagnostics)
	}
}
