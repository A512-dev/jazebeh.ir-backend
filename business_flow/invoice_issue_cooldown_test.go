package businessflow

import (
	"context"
	"errors"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/config"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

type invoiceIssueRedisHook struct {
	keys               map[string]string
	setCalls, delCalls int
}

func (h *invoiceIssueRedisHook) DialHook(next redis.DialHook) redis.DialHook { return next }
func (h *invoiceIssueRedisHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return next
}
func (h *invoiceIssueRedisHook) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		switch cmd.Name() {
		case "set", "setnx":
			h.setCalls++
			key := cmd.Args()[1].(string)
			if _, exists := h.keys[key]; exists {
				cmd.(*redis.BoolCmd).SetVal(false)
			} else {
				h.keys[key] = cmd.Args()[2].(string)
				cmd.(*redis.BoolCmd).SetVal(true)
			}
			return nil
		case "del":
			h.delCalls++
			key := cmd.Args()[1].(string)
			delete(h.keys, key)
			cmd.(*redis.IntCmd).SetVal(1)
			return nil
		default:
			return next(ctx, cmd)
		}
	}
}

type invoiceIssueSMS struct {
	calls int
	err   error
}

func (*invoiceIssueSMS) SendOTP(context.Context, string, string, *int64) error { return nil }
func (s *invoiceIssueSMS) SendSMS(context.Context, string, string, *int64) error {
	s.calls++
	return s.err
}
func (*invoiceIssueSMS) SendBulk(context.Context, []string, string, *int64) error { return nil }

func TestInvoiceIssueCooldownIsCustomerWideAndReleasedOnSMSError(t *testing.T) {
	active := true
	customerID := uint(5)
	customer := &models.Customer{ID: customerID, IsActive: &active, RepresentativeFirstName: "Buyer"}
	redisHook := &invoiceIssueRedisHook{keys: map[string]string{}}
	rc := redis.NewClient(&redis.Options{Addr: "unused"})
	rc.AddHook(redisHook)
	defer rc.Close()
	sms := &invoiceIssueSMS{}
	bale := &businessAdminNotifier{calls: make(chan string, 2), err: errors.New("Bale unavailable")}
	audit := &adminAuditTestRepository{}
	flow := &PaymentFlowImpl{
		adminNotifier:          bale,
		customerRepo:           &transactionInvoiceTestCustomerRepository{customer: customer},
		transactionRepo:        &invoiceIssueTransactions{customerID: customerID},
		transactionInvoiceRepo: &transactionInvoiceTestRepository{},
		auditRepo:              audit,
		rc:                     rc, notifier: sms, adminCfg: config.AdminConfig{DepositReviewers: []string{"09120000000"}},
		messageCfg: config.MessageConfig{InvoiceIssueRequestTemplate: "%s %s"},
	}
	first := uuid.New().String()
	second := uuid.New().String()
	req := func(id string) *dto.NotifyInvoiceIssueRequest {
		return &dto.NotifyInvoiceIssueRequest{TransactionUUID: id}
	}
	if _, err := flow.NotifyInvoiceIssueRequest(context.Background(), req(first), customerID, nil); err != nil {
		t.Fatal(err)
	}
	expectAdminMessage(t, bale.calls, "Buyer")
	if audit.saved == nil {
		t.Fatal("successful SMS did not record an audit")
	}
	if _, err := flow.NotifyInvoiceIssueRequest(context.Background(), req(second), customerID, nil); !errors.Is(err, ErrInvoiceIssueRequestRateLimited) {
		t.Fatalf("second transaction error=%v", err)
	}
	if redisHook.setCalls != 2 || sms.calls != 1 {
		t.Fatalf("set calls=%d SMS calls=%d", redisHook.setCalls, sms.calls)
	}
	redisHook.keys = map[string]string{}
	sms.err = errors.New("SMS failed")
	audit.saved = nil
	if _, err := flow.NotifyInvoiceIssueRequest(context.Background(), req(second), customerID, nil); err == nil {
		t.Fatal("expected SMS error")
	}
	expectAdminMessage(t, bale.calls, "Buyer")
	if audit.saved != nil {
		t.Fatal("failed SMS must not record a successful audit")
	}
	if redisHook.delCalls != 1 {
		t.Fatalf("cooldown cleanup calls=%d, want 1", redisHook.delCalls)
	}
}

type invoiceIssueTransactions struct {
	repository.TransactionRepository
	customerID uint
}

func (r *invoiceIssueTransactions) ByUUID(_ context.Context, value string) (*models.Transaction, error) {
	id, _ := uuid.Parse(value)
	return &models.Transaction{ID: 1, CustomerID: r.customerID, UUID: id}, nil
}
