package businessflow

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/config"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
)

type deactivationSettingsRepo struct {
	repository.PlatformSettingsRepository
	row       *models.PlatformSettings
	updateErr error
}

func (r *deactivationSettingsRepo) ByID(context.Context, uint) (*models.PlatformSettings, error) {
	return r.row, nil
}
func (r *deactivationSettingsRepo) UpdateStatus(_ context.Context, _ uint, _ models.PlatformSettingsStatus) error {
	return r.updateErr
}

type deactivationCustomerRepo struct {
	repository.CustomerRepository
	customer *models.Customer
	err      error
}

func (r *deactivationCustomerRepo) ByID(context.Context, uint) (*models.Customer, error) {
	return r.customer, r.err
}

type deactivationNotifier struct {
	mobile, message string
	customerID      int64
	calls           int
	err             error
}

func (n *deactivationNotifier) SendSMS(_ context.Context, mobile, message string, customerID *int64) error {
	n.calls++
	n.mobile = mobile
	n.message = message
	n.customerID = *customerID
	return n.err
}
func (*deactivationNotifier) SendSMSBulk(context.Context, []string, string, *int64) error { return nil }
func (*deactivationNotifier) SendEmail(string, string, string) error                      { return nil }

func TestPlatformSettingsDeactivationNotification(t *testing.T) {
	for _, tc := range []struct {
		name                           string
		previous                       models.PlatformSettingsStatus
		target                         string
		updateErr, customerErr, smsErr error
		wantCalls                      int
		wantErr                        bool
	}{
		{name: "deactivation", previous: models.PlatformSettingsStatusActive, target: "inactive", wantCalls: 1},
		{name: "already inactive", previous: models.PlatformSettingsStatusInactive, target: "inactive"},
		{name: "activation", previous: models.PlatformSettingsStatusInactive, target: "active"},
		{name: "update fails", previous: models.PlatformSettingsStatusActive, target: "inactive", updateErr: errors.New("update failed"), wantErr: true},
		{name: "customer lookup fails", previous: models.PlatformSettingsStatusActive, target: "inactive", customerErr: errors.New("lookup failed")},
		{name: "SMS fails", previous: models.PlatformSettingsStatusActive, target: "inactive", smsErr: errors.New("send failed"), wantCalls: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			name := "نمونه"
			settings := &deactivationSettingsRepo{row: &models.PlatformSettings{ID: 7, CustomerID: 42, Name: &name, Platform: "بله", Status: tc.previous}, updateErr: tc.updateErr}
			customers := &deactivationCustomerRepo{customer: &models.Customer{ID: 42, RepresentativeMobile: "09123456789"}, err: tc.customerErr}
			notifier := &deactivationNotifier{err: tc.smsErr}
			flow := NewPlatformSettingsAdminFlow(settings, nil, customers, notifier, config.MessageConfig{PlatformSettingsDeactivatedTemplate: "سرویس {} در {}"})
			_, err := flow.ChangePlatformSettingsStatusByAdmin(context.Background(), &dto.AdminChangePlatformSettingsStatusRequest{ID: 7, Status: tc.target}, nil)
			if (err != nil) != tc.wantErr {
				t.Fatalf("error = %v, want error %v", err, tc.wantErr)
			}
			if notifier.calls != tc.wantCalls {
				t.Fatalf("SMS calls = %d, want %d", notifier.calls, tc.wantCalls)
			}
			if tc.wantCalls > 0 && (notifier.mobile != "989123456789" || notifier.customerID != 42 || !strings.Contains(notifier.message, name) || !strings.Contains(notifier.message, "بله")) {
				t.Fatalf("unexpected SMS: %+v", notifier)
			}
		})
	}
}

func TestPlatformSettingsDeactivationMessageTemplate(t *testing.T) {
	for _, tc := range []struct{ name, template, want string }{
		{name: "missing"},
		{name: "configured", template: "سرویس {} در {}", want: "سرویس فروشگاه در بله"},
		{name: "invalid", template: "سرویس {}"},
		{name: "too many placeholders", template: "{} {} {}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			name := "فروشگاه"
			settings := &deactivationSettingsRepo{row: &models.PlatformSettings{ID: 7, CustomerID: 42, Name: &name, Platform: "بله", Status: models.PlatformSettingsStatusActive}}
			customers := &deactivationCustomerRepo{customer: &models.Customer{ID: 42, RepresentativeMobile: "09123456789"}}
			notifier := &deactivationNotifier{}
			flow := NewPlatformSettingsAdminFlow(settings, nil, customers, notifier, config.MessageConfig{PlatformSettingsDeactivatedTemplate: tc.template})
			_, err := flow.ChangePlatformSettingsStatusByAdmin(context.Background(), &dto.AdminChangePlatformSettingsStatusRequest{ID: 7, Status: "inactive"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if notifier.message != tc.want {
				t.Fatalf("message = %q, want %q", notifier.message, tc.want)
			}
			if tc.want == "" && notifier.calls != 0 {
				t.Fatalf("unexpected SMS calls: %d", notifier.calls)
			}
		})
	}
}
