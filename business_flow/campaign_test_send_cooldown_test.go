package businessflow

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/config"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
	"github.com/redis/go-redis/v9"
)

// campaignTestSendRedisHook emulates SET NX for the customer-wide cooldown.
// TTL is intentionally left to the default hook (which fails against the unused
// address), so the flow's fallback to the requested TTL is exercised too.
type campaignTestSendRedisHook struct {
	keys     map[string]string
	setCalls int
}

func (h *campaignTestSendRedisHook) DialHook(next redis.DialHook) redis.DialHook { return next }
func (h *campaignTestSendRedisHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return next
}
func (h *campaignTestSendRedisHook) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		if cmd.Name() != "set" {
			return next(ctx, cmd)
		}
		h.setCalls++
		key := cmd.Args()[1].(string)
		boolCmd := cmd.(*redis.BoolCmd)
		if _, exists := h.keys[key]; exists {
			boolCmd.SetVal(false)
			return nil
		}
		h.keys[key] = cmd.Args()[2].(string)
		boolCmd.SetVal(true)
		return nil
	}
}

func newCampaignTestSendRedisClient(t *testing.T) (*redis.Client, *campaignTestSendRedisHook) {
	t.Helper()
	hook := &campaignTestSendRedisHook{keys: map[string]string{}}
	rc := redis.NewClient(&redis.Options{Addr: "unused"})
	rc.AddHook(hook)
	t.Cleanup(func() { _ = rc.Close() })
	return rc, hook
}

type campaignTestSendCustomerRepository struct {
	repository.CustomerRepository
	customer *models.Customer
	err      error
}

func (r *campaignTestSendCustomerRepository) ByID(context.Context, uint) (*models.Customer, error) {
	return r.customer, r.err
}

type campaignTestSendCampaignRepository struct {
	repository.CampaignRepository
	campaign *models.Campaign
	err      error
}

func (r *campaignTestSendCampaignRepository) ByUUID(context.Context, string) (*models.Campaign, error) {
	return r.campaign, r.err
}

type campaignTestSendAuditRepository struct {
	repository.AuditLogRepository
	saves int
}

func (r *campaignTestSendAuditRepository) Save(context.Context, *models.AuditLog) error {
	r.saves++
	return nil
}

func previewTestActiveSMSLine(lineNumber string) *models.LineNumber {
	return &models.LineNumber{
		LineNumber:  lineNumber,
		Provider:    models.SMSProviderPayamSMS,
		PriceFactor: 1,
		IsActive:    previewTestBoolPtr(true),
	}
}

func TestCampaignTestSendCooldownUsesAtomicRedisClaim(t *testing.T) {
	rc, hook := newCampaignTestSendRedisClient(t)
	subject := &CampaignFlowImpl{
		rc:          rc,
		cacheConfig: config.CacheConfig{RedisPrefix: "test"},
	}

	ok, ttl, err := subject.tryAcquireCampaignTestCooldown(context.Background(), 5, 30*time.Second)
	if err != nil || !ok {
		t.Fatalf("first cooldown claim = (%v, %v), want (true, nil)", ok, err)
	}
	if ttl != 30*time.Second {
		t.Fatalf("first cooldown ttl = %v, want 30s", ttl)
	}
	if _, exists := hook.keys["test:campaign_test_send:5"]; !exists {
		t.Fatal("cooldown did not claim the customer-wide key")
	}

	ok, ttl, err = subject.tryAcquireCampaignTestCooldown(context.Background(), 5, 30*time.Second)
	if err != nil || ok {
		t.Fatalf("second cooldown claim = (%v, %v), want (false, nil)", ok, err)
	}
	if ttl != 30*time.Second {
		t.Fatalf("second cooldown ttl = %v, want the fallback 30s", ttl)
	}
	if hook.setCalls != 2 {
		t.Fatalf("cooldown SET calls = %d, want 2", hook.setCalls)
	}

	if _, _, err := (&CampaignFlowImpl{}).tryAcquireCampaignTestCooldown(
		context.Background(), 5, 30*time.Second,
	); !errors.Is(err, ErrCampaignTestCooldownUnavailable) {
		t.Fatalf("missing redis error = %v, want ErrCampaignTestCooldownUnavailable", err)
	}
}

func TestCampaignTestSendWithoutPreviewFlagKeepsLegacyPath(t *testing.T) {
	campaign := previewTestCampaign()
	lineNumber := "10001"
	campaign.Spec.LineNumber = &lineNumber
	active := true
	customer := &models.Customer{ID: campaign.CustomerID, IsActive: &active}
	previewRepo := &fakeCampaignTestPreviewRepo{}
	auditRepo := &campaignTestSendAuditRepository{}
	rc, _ := newCampaignTestSendRedisClient(t)
	subject := &CampaignFlowImpl{
		customerRepo:       &campaignTestSendCustomerRepository{customer: customer},
		campaignRepo:       &campaignTestSendCampaignRepository{campaign: &campaign},
		lineNumberRepo:     &previewTestLineNumberRepo{line: previewTestActiveSMSLine(lineNumber)},
		previewAttemptRepo: previewRepo,
		auditRepo:          auditRepo,
		rc:                 rc,
		cacheConfig:        config.CacheConfig{RedisPrefix: "test"},
		mockExternal:       true,
	}
	req := &dto.SendCampaignTestMessageRequest{
		UUID:              campaign.UUID.String(),
		CustomerID:        campaign.CustomerID,
		TargetPhoneNumber: "+989121234567",
	}

	response, err := subject.SendCampaignTestMessage(context.Background(), req, nil)
	if err != nil {
		t.Fatalf("legacy test send: %v", err)
	}
	if response == nil || response.Delivery != "best_effort_attempted" || response.Platform != models.CampaignPlatformSMS {
		t.Fatalf("legacy test send response = %+v", response)
	}
	if previewRepo.claim != 0 {
		t.Fatalf("disabled preview gate claimed %d attempts", previewRepo.claim)
	}
	if auditRepo.saves == 0 {
		t.Fatal("legacy test send did not write its audit record")
	}

	_, err = subject.SendCampaignTestMessage(context.Background(), req, nil)
	var businessErr *BusinessError
	if !errors.As(err, &businessErr) || businessErr.Code != "CAMPAIGN_TEST_SEND_RATE_LIMITED" ||
		!errors.Is(err, ErrCampaignTestRateLimited) {
		t.Fatalf("legacy cooldown error = %v", err)
	}
	if previewRepo.claim != 0 {
		t.Fatalf("rate-limited legacy request claimed %d preview attempts", previewRepo.claim)
	}
}
