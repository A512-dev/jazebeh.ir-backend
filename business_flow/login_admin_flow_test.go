package businessflow

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/app/services"
	"github.com/amirphl/Yamata-no-Orochi/config"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/utils"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"
)

type adminAuthTestRepository struct {
	admin *models.Admin
}

func (r *adminAuthTestRepository) ByID(_ context.Context, id uint) (*models.Admin, error) {
	if r.admin == nil || r.admin.ID != id {
		return nil, nil
	}
	admin := *r.admin
	return &admin, nil
}

func (r *adminAuthTestRepository) ByUUID(_ context.Context, id string) (*models.Admin, error) {
	if r.admin == nil || r.admin.UUID.String() != id {
		return nil, nil
	}
	admin := *r.admin
	return &admin, nil
}

func (r *adminAuthTestRepository) ByUsername(_ context.Context, username string) (*models.Admin, error) {
	if r.admin == nil || r.admin.Username != username {
		return nil, nil
	}
	admin := *r.admin
	return &admin, nil
}

func (r *adminAuthTestRepository) ByFilter(context.Context, models.AdminFilter, string, int, int) ([]*models.Admin, error) {
	return nil, nil
}
func (r *adminAuthTestRepository) Save(context.Context, *models.Admin) error { return nil }
func (r *adminAuthTestRepository) SaveBatch(context.Context, []*models.Admin) error {
	return nil
}
func (r *adminAuthTestRepository) Count(context.Context, models.AdminFilter) (int64, error) {
	return 0, nil
}
func (r *adminAuthTestRepository) Exists(context.Context, models.AdminFilter) (bool, error) {
	return false, nil
}

type adminAuthTestCaptcha struct{}

func (adminAuthTestCaptcha) GenerateRotate(context.Context) (*services.RotateChallenge, error) {
	return &services.RotateChallenge{ID: "captcha-id"}, nil
}
func (adminAuthTestCaptcha) VerifyRotate(context.Context, string, float64) bool { return true }

type adminAuthTestSMS struct {
	mu         sync.Mutex
	messages   []string
	recipients []string
	adminIDs   []uint
	sendErr    error
}

func (s *adminAuthTestSMS) SendOTP(_ context.Context, recipient, message string, adminID *int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sendErr != nil {
		return s.sendErr
	}
	s.messages = append(s.messages, message)
	s.recipients = append(s.recipients, recipient)
	if adminID != nil {
		s.adminIDs = append(s.adminIDs, uint(*adminID))
	}
	return nil
}
func (s *adminAuthTestSMS) SendSMS(context.Context, string, string, *int64) error { return nil }
func (s *adminAuthTestSMS) SendBulk(context.Context, []string, string, *int64) error {
	return nil
}
func (s *adminAuthTestSMS) sentCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.messages)
}
func (s *adminAuthTestSMS) lastCode(t *testing.T) string {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.messages) == 0 {
		t.Fatal("expected an OTP message")
	}
	fields := strings.Fields(s.messages[len(s.messages)-1])
	return fields[len(fields)-1]
}

type adminAuthTestTokens struct {
	calls atomic.Int64
}

func (s *adminAuthTestTokens) GenerateTokens(uint) (string, string, error) {
	return "", "", errors.New("not implemented")
}
func (s *adminAuthTestTokens) ValidateToken(string) (*services.TokenClaims, error) {
	return nil, errors.New("not implemented")
}
func (s *adminAuthTestTokens) RefreshToken(string) (string, string, error) {
	return "", "", errors.New("not implemented")
}
func (s *adminAuthTestTokens) RevokeToken(string) error { return nil }
func (s *adminAuthTestTokens) GetTokenClaims(string) (*services.TokenClaims, error) {
	return nil, errors.New("not implemented")
}
func (s *adminAuthTestTokens) IsTokenRevoked(string) bool { return false }
func (s *adminAuthTestTokens) GenerateAdminTokens(adminID uint) (string, string, error) {
	call := s.calls.Add(1)
	return fmt.Sprintf("access-%d-%d", adminID, call), fmt.Sprintf("refresh-%d-%d", adminID, call), nil
}
func (s *adminAuthTestTokens) ValidateAdminToken(string) (*services.AdminTokenClaims, error) {
	return nil, errors.New("not implemented")
}
func (s *adminAuthTestTokens) GenerateBotTokens(uint) (string, string, error) {
	return "", "", errors.New("not implemented")
}
func (s *adminAuthTestTokens) ValidateBotToken(string) (*services.BotTokenClaims, error) {
	return nil, errors.New("not implemented")
}

type adminAuthTestFixture struct {
	flow   *AdminAuthFlowImpl
	repo   *adminAuthTestRepository
	sms    *adminAuthTestSMS
	tokens *adminAuthTestTokens
	redis  *miniredis.Miniredis
}

func newAdminAuthTestFixture(t *testing.T) *adminAuthTestFixture {
	t.Helper()
	passwordHash, err := bcrypt.GenerateFromPassword([]byte("correct-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	active := true
	repo := &adminAuthTestRepository{admin: &models.Admin{
		ID:           42,
		UUID:         uuid.New(),
		Username:     "admin",
		PasswordHash: string(passwordHash),
		IsActive:     &active,
	}}
	cache := miniredis.RunT(t)
	rc := redis.NewClient(&redis.Options{Addr: cache.Addr()})
	t.Cleanup(func() { _ = rc.Close() })
	sms := &adminAuthTestSMS{}
	tokens := &adminAuthTestTokens{}
	flow := &AdminAuthFlowImpl{
		adminRepo:    repo,
		tokenService: tokens,
		captchaSvc:   adminAuthTestCaptcha{},
		otpSMSSvc:    sms,
		adminConfig: config.AdminConfig{TwoFAMobiles: map[string]string{
			"admin": "989123456789",
		}},
		messageCfg: config.MessageConfig{SigninVerificationCodeTemplate: "Admin verification code %s"},
		rc:         rc,
	}
	return &adminAuthTestFixture{flow: flow, repo: repo, sms: sms, tokens: tokens, redis: cache}
}

func adminAuthTestAngle(angle float64) *float64 {
	return &angle
}

func (f *adminAuthTestFixture) loginRequest() *dto.AdminCaptchaVerifyRequest {
	return &dto.AdminCaptchaVerifyRequest{
		ChallengeID: "captcha-id",
		Username:    "admin",
		Password:    "correct-password",
		UserAngle:   adminAuthTestAngle(90),
	}
}

func (f *adminAuthTestFixture) startLogin(t *testing.T) *dto.AdminLoginInitResponse {
	t.Helper()
	resp, err := f.flow.Verify(context.Background(), f.loginRequest(), nil)
	if err != nil {
		t.Fatalf("start admin login: %v", err)
	}
	return resp
}

func TestAdminLoginOTPLifecycle(t *testing.T) {
	t.Parallel()
	f := newAdminAuthTestFixture(t)

	initResp := f.startLogin(t)
	if !initResp.RequiresTwoFactor || !initResp.OTPSent || initResp.AlreadySent {
		t.Fatalf("unexpected login response: %+v", initResp)
	}
	if initResp.Session != nil || initResp.Admin != nil {
		t.Fatal("password verification must not issue a session before OTP verification")
	}
	if initResp.ChallengeID == "" || len(initResp.ChallengeID) != 64 {
		t.Fatalf("unexpected challenge ID: %q", initResp.ChallengeID)
	}
	if initResp.OTPExpiresAt.Before(utils.UTCNow()) {
		t.Fatal("OTP expiry must be in the future")
	}
	if got := f.sms.recipients[0]; got != "989123456789" {
		t.Fatalf("unexpected OTP recipient: %q", got)
	}
	if got := f.sms.adminIDs[0]; got != f.repo.admin.ID {
		t.Fatalf("unexpected SMS admin ID: %d", got)
	}

	code := f.sms.lastCode(t)
	loginResp, err := f.flow.VerifyOTP(context.Background(), &dto.AdminLoginVerifyOTPRequest{
		ChallengeID: initResp.ChallengeID,
		OTPCode:     code,
	}, nil)
	if err != nil {
		t.Fatalf("verify admin OTP: %v", err)
	}
	if loginResp.Admin.ID != f.repo.admin.ID || loginResp.Session.AccessToken == "" || loginResp.Session.RefreshToken == "" {
		t.Fatalf("unexpected login response: %+v", loginResp)
	}

	_, err = f.flow.VerifyOTP(context.Background(), &dto.AdminLoginVerifyOTPRequest{
		ChallengeID: initResp.ChallengeID,
		OTPCode:     code,
	}, nil)
	if !IsNoValidOTPFound(err) {
		t.Fatalf("reused OTP should have no valid challenge, got: %v", err)
	}
	if got := f.tokens.calls.Load(); got != 1 {
		t.Fatalf("OTP replay issued %d sessions, want 1", got)
	}
}

func TestAdminLoginReusesActiveOTP(t *testing.T) {
	t.Parallel()
	f := newAdminAuthTestFixture(t)
	first := f.startLogin(t)
	second := f.startLogin(t)

	if first.ChallengeID != second.ChallengeID {
		t.Fatalf("active OTP was replaced: %q != %q", first.ChallengeID, second.ChallengeID)
	}
	if !second.AlreadySent {
		t.Fatal("second login should report an existing OTP")
	}
	if got := f.sms.sentCount(); got != 1 {
		t.Fatalf("reused login sent %d messages, want 1", got)
	}
}

func TestAdminLoginOTPExpires(t *testing.T) {
	t.Parallel()
	f := newAdminAuthTestFixture(t)
	initResp := f.startLogin(t)
	code := f.sms.lastCode(t)
	f.redis.FastForward(utils.OTPExpiry + time.Second)

	_, err := f.flow.VerifyOTP(context.Background(), &dto.AdminLoginVerifyOTPRequest{
		ChallengeID: initResp.ChallengeID,
		OTPCode:     code,
	}, nil)
	if !IsNoValidOTPFound(err) {
		t.Fatalf("expired OTP should have no valid challenge, got: %v", err)
	}
	if got := f.tokens.calls.Load(); got != 0 {
		t.Fatalf("expired OTP issued %d sessions", got)
	}
}

func TestAdminLoginOTPStopsAfterFiveFailures(t *testing.T) {
	t.Parallel()
	f := newAdminAuthTestFixture(t)
	initResp := f.startLogin(t)
	correctCode := f.sms.lastCode(t)
	wrongCode := "000000"
	if correctCode == wrongCode {
		wrongCode = "000001"
	}

	for attempt := 1; attempt <= adminLoginOTPMaxAttempts; attempt++ {
		_, err := f.flow.VerifyOTP(context.Background(), &dto.AdminLoginVerifyOTPRequest{
			ChallengeID: initResp.ChallengeID,
			OTPCode:     wrongCode,
		}, nil)
		if !IsInvalidOTPCode(err) {
			t.Fatalf("attempt %d returned unexpected error: %v", attempt, err)
		}
	}
	_, err := f.flow.VerifyOTP(context.Background(), &dto.AdminLoginVerifyOTPRequest{
		ChallengeID: initResp.ChallengeID,
		OTPCode:     correctCode,
	}, nil)
	if !IsNoValidOTPFound(err) {
		t.Fatalf("challenge should be deleted after five failures, got: %v", err)
	}
	if got := f.tokens.calls.Load(); got != 0 {
		t.Fatalf("failed verification issued %d sessions", got)
	}
}

func TestAdminLoginOTPCleanupAfterSMSFailure(t *testing.T) {
	t.Parallel()
	f := newAdminAuthTestFixture(t)
	f.sms.sendErr = errors.New("SMS unavailable")

	_, err := f.flow.Verify(context.Background(), f.loginRequest(), nil)
	if err == nil {
		t.Fatal("expected SMS failure")
	}
	if got := len(f.redis.Keys()); got != 0 {
		t.Fatalf("SMS failure left %d challenge keys", got)
	}

	f.sms.sendErr = nil
	if resp := f.startLogin(t); !resp.OTPSent || resp.AlreadySent {
		t.Fatalf("retry after SMS failure did not create a fresh OTP: %+v", resp)
	}
}

func TestAdminLoginOTPConcurrentVerificationIssuesOneSession(t *testing.T) {
	f := newAdminAuthTestFixture(t)
	initResp := f.startLogin(t)
	code := f.sms.lastCode(t)

	const requestCount = 16
	start := make(chan struct{})
	results := make(chan error, requestCount)
	var wg sync.WaitGroup
	for range requestCount {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := f.flow.VerifyOTP(context.Background(), &dto.AdminLoginVerifyOTPRequest{
				ChallengeID: initResp.ChallengeID,
				OTPCode:     code,
			}, nil)
			results <- err
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	successes := 0
	for err := range results {
		if err == nil {
			successes++
		}
	}
	if successes != 1 || f.tokens.calls.Load() != 1 {
		t.Fatalf("concurrent OTP verification produced %d responses and %d sessions, want 1", successes, f.tokens.calls.Load())
	}
}

func TestAdminLoginConcurrentPasswordVerificationReusesOneChallenge(t *testing.T) {
	f := newAdminAuthTestFixture(t)

	const requestCount = 16
	start := make(chan struct{})
	type result struct {
		resp *dto.AdminLoginInitResponse
		err  error
	}
	results := make(chan result, requestCount)
	var wg sync.WaitGroup
	for range requestCount {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			resp, err := f.flow.Verify(context.Background(), f.loginRequest(), nil)
			results <- result{resp: resp, err: err}
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	challengeID := ""
	for result := range results {
		if result.err != nil {
			t.Fatalf("concurrent login failed: %v", result.err)
		}
		if challengeID == "" {
			challengeID = result.resp.ChallengeID
		}
		if result.resp.ChallengeID != challengeID {
			t.Fatalf("concurrent login created multiple challenges: %q and %q", challengeID, result.resp.ChallengeID)
		}
	}
	if got := f.sms.sentCount(); got != 1 {
		t.Fatalf("concurrent login sent %d OTP messages, want 1", got)
	}
}

func TestAdminLoginOldChallengeCleanupPreservesCurrentIndex(t *testing.T) {
	t.Parallel()
	for _, operation := range []string{"delete", "consume"} {
		t.Run(operation, func(t *testing.T) {
			f := newAdminAuthTestFixture(t)
			oldChallenge := &adminLoginChallenge{ChallengeID: "old", AdminID: f.repo.admin.ID}
			currentChallenge := &adminLoginChallenge{ChallengeID: "current", AdminID: f.repo.admin.ID}
			created, err := f.flow.saveAdminLoginChallenge(context.Background(), oldChallenge, time.Minute)
			if err != nil || !created {
				t.Fatalf("save old challenge: created=%t, err=%v", created, err)
			}
			created, err = f.flow.saveAdminLoginChallenge(context.Background(), currentChallenge, time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			if created {
				t.Fatal("second challenge should not replace an active challenge")
			}
			if err := f.flow.rc.Set(context.Background(), f.flow.adminLoginIndexKey(f.repo.admin.ID), currentChallenge.ChallengeID, time.Minute).Err(); err != nil {
				t.Fatal(err)
			}

			if operation == "delete" {
				err = f.flow.deleteAdminLoginChallenge(context.Background(), oldChallenge.ChallengeID, oldChallenge.AdminID)
			} else {
				var consumed bool
				consumed, err = f.flow.consumeAdminLoginChallenge(context.Background(), oldChallenge.ChallengeID, oldChallenge.AdminID)
				if !consumed {
					t.Fatal("old challenge should still be consumed")
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			indexedID, err := f.flow.rc.Get(context.Background(), f.flow.adminLoginIndexKey(f.repo.admin.ID)).Result()
			if err != nil {
				t.Fatalf("current challenge index was removed: %v", err)
			}
			if indexedID != currentChallenge.ChallengeID {
				t.Fatalf("current challenge index = %q, want %q", indexedID, currentChallenge.ChallengeID)
			}
		})
	}
}

func TestAdminLoginRejectsInvalidCredentialsWithoutSendingOTP(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		username string
		password string
		inactive bool
	}{
		{name: "unknown admin", username: "unknown", password: "correct-password"},
		{name: "wrong password", username: "admin", password: "wrong-password"},
		{name: "inactive admin", username: "admin", password: "correct-password", inactive: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			f := newAdminAuthTestFixture(t)
			if test.inactive {
				active := false
				f.repo.admin.IsActive = &active
			}
			req := f.loginRequest()
			req.Username = test.username
			req.Password = test.password

			_, err := f.flow.Verify(context.Background(), req, nil)
			if !IsAuthenticationFailed(err) {
				t.Fatalf("unexpected error: %v", err)
			}
			if got := f.sms.sentCount(); got != 0 {
				t.Fatalf("invalid credentials sent %d OTP messages", got)
			}
			if got := f.tokens.calls.Load(); got != 0 {
				t.Fatalf("invalid credentials issued %d sessions", got)
			}
		})
	}
}

func TestAdminLoginRateLimitsRepeatedPasswordFailures(t *testing.T) {
	t.Parallel()
	f := newAdminAuthTestFixture(t)
	metadata := NewClientMetadata("192.0.2.10", "test-agent")

	for attempt := 1; attempt <= authLoginMaxFailures; attempt++ {
		req := f.loginRequest()
		req.Password = "wrong-password"
		_, err := f.flow.Verify(context.Background(), req, metadata)
		if !IsAuthenticationFailed(err) {
			t.Fatalf("attempt %d returned unexpected error: %v", attempt, err)
		}
	}
	_, err := f.flow.Verify(context.Background(), f.loginRequest(), metadata)
	if !IsRateLimitExceeded(err) {
		t.Fatalf("valid password after repeated failures should be rate limited, got: %v", err)
	}
	if got := f.sms.sentCount(); got != 0 {
		t.Fatalf("rate-limited login sent %d OTP messages", got)
	}
}

func TestAdminLoginOTPRechecksAdminActiveStatus(t *testing.T) {
	t.Parallel()
	f := newAdminAuthTestFixture(t)
	initResp := f.startLogin(t)
	active := false
	f.repo.admin.IsActive = &active

	_, err := f.flow.VerifyOTP(context.Background(), &dto.AdminLoginVerifyOTPRequest{
		ChallengeID: initResp.ChallengeID,
		OTPCode:     f.sms.lastCode(t),
	}, nil)
	if !IsAdminInactive(err) {
		t.Fatalf("deactivated admin OTP returned unexpected error: %v", err)
	}
	if got := f.tokens.calls.Load(); got != 0 {
		t.Fatalf("deactivated admin received %d sessions", got)
	}
}
