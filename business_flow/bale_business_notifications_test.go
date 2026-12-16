package businessflow

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/config"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
	"github.com/amirphl/Yamata-no-Orochi/utils"
)

type businessAdminNotifier struct {
	calls chan string
	err   error
	wait  <-chan struct{}
}

func (n *businessAdminNotifier) NotifyAdmin(_ context.Context, message string) error {
	n.calls <- message
	if n.wait != nil {
		<-n.wait
	}
	return n.err
}
func expectAdminMessage(t *testing.T, calls <-chan string, parts ...string) {
	t.Helper()
	select {
	case message := <-calls:
		for _, part := range parts {
			if !strings.Contains(message, part) {
				t.Fatalf("message %q missing %q", message, part)
			}
		}
	case <-time.After(time.Second):
		t.Fatal("Bale notification was not attempted")
	}
}

type notificationTicketRepo struct {
	repository.TicketRepository
	original *models.Ticket
	saved    int
}

func (r *notificationTicketRepo) ByID(context.Context, uint) (*models.Ticket, error) {
	return r.original, nil
}
func (r *notificationTicketRepo) Save(_ context.Context, ticket *models.Ticket) error {
	r.saved++
	ticket.ID = uint(r.saved)
	return nil
}

type notificationSettingsRepo struct {
	repository.PlatformSettingsRepository
	saved bool
}

func (r *notificationSettingsRepo) Save(_ context.Context, settings *models.PlatformSettings) error {
	r.saved = true
	settings.ID = 7
	return nil
}

func TestTicketAlertsUseBaleWithoutFailingTicket(t *testing.T) {
	active := true
	customer := &models.Customer{ID: 1, IsActive: &active, RepresentativeFirstName: "Test"}
	repo := &notificationTicketRepo{original: &models.Ticket{ID: 42, CustomerID: 1, Title: "Help"}}
	pending, finishNotification := context.WithCancel(context.Background())
	defer finishNotification()
	notifier := &businessAdminNotifier{calls: make(chan string, 2), err: errors.New("Bale failure"), wait: pending.Done()}
	flow := &TicketFlowImpl{customerRepo: &transactionInvoiceTestCustomerRepository{customer: customer}, ticketRepo: repo, adminNotifier: notifier}
	created := make(chan error, 1)
	go func() {
		_, err := flow.CreateTicket(context.Background(), &dto.CreateTicketRequest{CustomerID: 1, Title: "Help", Content: "Question"}, nil)
		created <- err
	}()
	select {
	case err := <-created:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("ticket creation waited for the Bale send to finish")
	}
	expectAdminMessage(t, notifier.calls, "New ticket", "Help")
	finishNotification()
	if _, err := flow.CreateResponseTicket(context.Background(), &dto.CreateResponseTicketRequest{CustomerID: 1, TicketID: 42, Content: "Reply"}, nil); err != nil {
		t.Fatal(err)
	}
	expectAdminMessage(t, notifier.calls, "New response", "42", "Reply")
	if repo.saved != 2 {
		t.Fatalf("saved tickets=%d", repo.saved)
	}
}

func TestVerifiedCustomerAlertDoesNotWaitForBale(t *testing.T) {
	finishNotification := make(chan struct{})
	defer close(finishNotification)
	notifier := &businessAdminNotifier{calls: make(chan string, 1), err: errors.New("Bale failure"), wait: finishNotification}
	customer := &models.Customer{RepresentativeFirstName: "Test", RepresentativeLastName: "Customer"}

	returned := make(chan struct{})
	go func() {
		notifyAdminOfVerifiedCustomer(notifier, customer)
		close(returned)
	}()

	expectAdminMessage(t, notifier.calls, "New user verified: Test Customer")
	select {
	case <-returned:
	case <-time.After(time.Second):
		t.Fatal("verified-customer alert waited for the Bale send to finish")
	}
}

func TestPlatformSettingsAlertUsesBaleAfterSave(t *testing.T) {
	repo := &notificationSettingsRepo{}
	notifier := &businessAdminNotifier{calls: make(chan string, 1), err: errors.New("Bale failure")}
	flow := &PlatformSettingsFlowImpl{platformSettingsRepo: repo, adminNotifier: notifier}
	ctx := context.WithValue(context.Background(), utils.CustomerIDKey, uint(1))
	if _, err := flow.CreatePlatformSettings(ctx, &dto.CreatePlatformSettingsRequest{Platform: "bale"}, nil); err != nil {
		t.Fatal(err)
	}
	expectAdminMessage(t, notifier.calls, "New platform settings", "bale")
	if !repo.saved {
		t.Fatal("platform settings were not saved")
	}
}

func TestMissingSegmentPriceAlertsBale(t *testing.T) {
	notifier := &businessAdminNotifier{calls: make(chan string, 1), err: errors.New("Bale failure")}
	flow := &CampaignFlowImpl{adminNotifier: notifier}
	flow.notifyMissingSegmentPriceFactor([]string{"area1", "area2"})
	expectAdminMessage(t, notifier.calls, "Segment price factor missing", "area1,area2")
}

type receiptReviewerSMS struct{ calls chan string }

func (*receiptReviewerSMS) SendOTP(context.Context, string, string, *int64) error { return nil }
func (s *receiptReviewerSMS) SendSMS(_ context.Context, to, _ string, _ *int64) error {
	s.calls <- to
	return errors.New("SMS failure")
}
func (*receiptReviewerSMS) SendBulk(context.Context, []string, string, *int64) error {
	return nil
}

func TestDepositReceiptAlertsBaleAndRetainsReviewerSMS(t *testing.T) {
	for _, reviewers := range [][]string{nil, {"09120000000"}} {
		bale := &businessAdminNotifier{calls: make(chan string, 1), err: errors.New("Bale failure")}
		sms := &receiptReviewerSMS{calls: make(chan string, 1)}
		flow := &PaymentFlowImpl{adminNotifier: bale, notifier: sms, adminCfg: config.AdminConfig{DepositReviewers: reviewers}}
		flow.notifyDepositReceiptSubmitted()
		expectAdminMessage(t, bale.calls, "recharge")
		if len(reviewers) > 0 {
			select {
			case <-sms.calls:
			case <-time.After(time.Second):
				t.Fatal("reviewer SMS was not attempted")
			}
		}
	}
}

type campaignAdminSMS struct{ calls chan string }

func (s *campaignAdminSMS) SendSMS(_ context.Context, to, _ string, _ *int64) error {
	s.calls <- to
	return errors.New("SMS failure")
}
func (*campaignAdminSMS) SendSMSBulk(context.Context, []string, string, *int64) error {
	return nil
}
func (*campaignAdminSMS) SendEmail(string, string, string) error { return nil }

func TestCampaignAdminChannelsAreIndependent(t *testing.T) {
	title := "Campaign title"
	campaign := &models.Campaign{Spec: models.CampaignSpec{Title: &title}}
	customer := &models.Customer{ID: 9, RepresentativeMobile: "09120000000"}
	for _, tc := range []struct {
		name   string
		notify func(*AdminCampaignFlowImpl)
	}{
		{"rejected", func(f *AdminCampaignFlowImpl) { f.notifyCampaignRejected(campaign, customer) }},
		{"cancelled", func(f *AdminCampaignFlowImpl) { f.notifyCampaignCancelled(campaign, customer) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bale := &businessAdminNotifier{calls: make(chan string, 1), err: errors.New("Bale failure")}
			sms := &campaignAdminSMS{calls: make(chan string, 2)}
			flow := &AdminCampaignFlowImpl{adminNotifier: bale, notifier: sms, adminConfig: config.AdminConfig{Mobiles: []string{"09121111111"}}}
			tc.notify(flow)
			expectAdminMessage(t, bale.calls, title)
			for range 2 {
				select {
				case <-sms.calls:
				case <-time.After(time.Second):
					t.Fatal("customer and admin SMS should both be attempted")
				}
			}
			flow.notifier = nil
			tc.notify(flow)
			expectAdminMessage(t, bale.calls, title)
		})
	}
}

func TestCampaignSubmissionAlertsBothChannels(t *testing.T) {
	title := "Campaign title"
	campaign := &models.Campaign{Spec: models.CampaignSpec{Title: &title}}
	bale := &businessAdminNotifier{calls: make(chan string, 1), err: errors.New("Bale failure")}
	sms := &campaignAdminSMS{calls: make(chan string, 1)}
	flow := &CampaignFlowImpl{adminNotifier: bale, notifier: sms, adminConfig: config.AdminConfig{Mobiles: []string{"09121111111"}}}
	flow.notifyCampaignPendingApproval(campaign)
	expectAdminMessage(t, bale.calls, title)
	select {
	case <-sms.calls:
	case <-time.After(time.Second):
		t.Fatal("admin SMS was not attempted")
	}
	flow.notifier = nil
	flow.notifyCampaignPendingApproval(campaign)
	expectAdminMessage(t, bale.calls, title)
}
