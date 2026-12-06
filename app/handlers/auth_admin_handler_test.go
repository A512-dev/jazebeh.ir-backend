package handlers_test

import (
	"context"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/app/handlers"
	businessflow "github.com/amirphl/Yamata-no-Orochi/business_flow"
	"github.com/gofiber/fiber/v3"
)

type adminAuthHandlerFlowStub struct {
	verifyCalls atomic.Int64
	angle       *float64
}

func (s *adminAuthHandlerFlowStub) InitCaptcha(context.Context) (*dto.AdminCaptchaInitResponse, error) {
	return &dto.AdminCaptchaInitResponse{}, nil
}
func (s *adminAuthHandlerFlowStub) Verify(_ context.Context, req *dto.AdminCaptchaVerifyRequest, _ *businessflow.ClientMetadata) (*dto.AdminLoginInitResponse, error) {
	s.verifyCalls.Add(1)
	s.angle = req.UserAngle
	return &dto.AdminLoginInitResponse{RequiresTwoFactor: true, OTPSent: true}, nil
}
func (s *adminAuthHandlerFlowStub) VerifyOTP(context.Context, *dto.AdminLoginVerifyOTPRequest, *businessflow.ClientMetadata) (*dto.AdminLoginResponse, error) {
	return &dto.AdminLoginResponse{}, nil
}

func TestAdminLoginAcceptsZeroCaptchaAngle(t *testing.T) {
	t.Parallel()
	flow := &adminAuthHandlerFlowStub{}
	app := fiber.New()
	app.Post("/admin/login", handlers.NewAuthAdminHandler(flow).VerifyLogin)

	req := httptest.NewRequest("POST", "/admin/login", strings.NewReader(`{
		"challenge_id":"captcha-id",
		"username":"admin",
		"password":"correct-password",
		"user_angle":0
	}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("zero captcha angle returned status %d, want 200", resp.StatusCode)
	}
	if flow.angle == nil || *flow.angle != 0 {
		t.Fatalf("flow received angle %v, want 0", flow.angle)
	}
}

func TestAdminLoginRequiresCaptchaAngle(t *testing.T) {
	t.Parallel()
	flow := &adminAuthHandlerFlowStub{}
	app := fiber.New()
	app.Post("/admin/login", handlers.NewAuthAdminHandler(flow).VerifyLogin)

	req := httptest.NewRequest("POST", "/admin/login", strings.NewReader(`{
		"challenge_id":"captcha-id",
		"username":"admin",
		"password":"correct-password"
	}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != fiber.StatusBadRequest {
		t.Fatalf("missing captcha angle returned status %d, want 400", resp.StatusCode)
	}
	if got := flow.verifyCalls.Load(); got != 0 {
		t.Fatalf("flow called %d times for invalid request", got)
	}
}
