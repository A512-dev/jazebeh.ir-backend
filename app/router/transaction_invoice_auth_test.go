package router

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/app/handlers"
	"github.com/amirphl/Yamata-no-Orochi/app/middleware"
	"github.com/amirphl/Yamata-no-Orochi/app/services"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
	"github.com/gofiber/fiber/v3"
)

type invoiceRouterToken struct{ services.TokenService }

func (invoiceRouterToken) ValidateToken(token string) (*services.TokenClaims, error) {
	if token == "customer" {
		return &services.TokenClaims{CustomerID: 42, TokenType: "access"}, nil
	}
	if token == "expired" {
		return nil, services.ErrTokenExpired
	}
	if token == "revoked" {
		return nil, services.ErrTokenRevoked
	}
	return nil, services.ErrTokenInvalid
}

func (invoiceRouterToken) ValidateAdminToken(token string) (*services.AdminTokenClaims, error) {
	if token != "finance" && token != "support" {
		return nil, services.ErrTokenInvalid
	}
	id := uint(1)
	if token == "support" {
		id = 2
	}
	return &services.AdminTokenClaims{AdminID: id, TokenType: "access"}, nil
}

type invoiceRouterAdminRepo struct{ repository.AdminRepository }

func (invoiceRouterAdminRepo) ByID(_ context.Context, id uint) (*models.Admin, error) {
	role := "finance"
	if id == 2 {
		role = "support"
	}
	return &models.Admin{Roles: []string{role}}, nil
}

type invoiceRouterPaymentHandler struct {
	handlers.PaymentAdminHandlerInterface
}

func (invoiceRouterPaymentHandler) GetTransactionInvoice(c fiber.Ctx) error { return c.SendStatus(204) }
func (invoiceRouterPaymentHandler) GetInvoiceAsset(c fiber.Ctx) error       { return c.SendStatus(204) }
func (invoiceRouterPaymentHandler) DetachInvoiceFromTransaction(c fiber.Ctx) error {
	return c.SendStatus(204)
}

type invoiceStubAuthHandlerInterface struct{ handlers.AuthHandlerInterface }
type invoiceStubBundleHandlerInterface struct {
	handlers.BundleHandlerInterface
}
type invoiceStubCampaignHandlerInterface struct {
	handlers.CampaignHandlerInterface
}
type invoiceStubPaymentHandlerInterface struct {
	handlers.PaymentHandlerInterface
}

func (invoiceStubPaymentHandlerInterface) GetTransactionInvoice(c fiber.Ctx) error {
	return c.SendStatus(204)
}

type invoiceStubAgencyHandlerInterface struct {
	handlers.AgencyHandlerInterface
}
type invoiceStubAuthAdminHandlerInterface struct {
	handlers.AuthAdminHandlerInterface
}
type invoiceStubAuthBotHandlerInterface struct {
	handlers.AuthBotHandlerInterface
}
type invoiceStubCampaignAdminHandlerInterface struct {
	handlers.CampaignAdminHandlerInterface
}

func (invoiceStubCampaignAdminHandlerInterface) CampaignResource(_ string, next fiber.Handler) fiber.Handler {
	return next
}

func (invoiceStubCampaignAdminHandlerInterface) GetCampaignReview(c fiber.Ctx) error {
	return c.SendStatus(204)
}

type invoiceStubLineNumberHandlerInterface struct {
	handlers.LineNumberHandlerInterface
}
type invoiceStubLineNumberAdminHandlerInterface struct {
	handlers.LineNumberAdminHandlerInterface
}
type invoiceStubSegmentPriceFactorAdminHandlerInterface struct {
	handlers.SegmentPriceFactorAdminHandlerInterface
}
type invoiceStubPlatformBasePriceAdminHandlerInterface struct {
	handlers.PlatformBasePriceAdminHandlerInterface
}
type invoiceStubPlatformBasePriceHandlerInterface struct {
	handlers.PlatformBasePriceHandlerInterface
}
type invoiceStubSegmentPriceFactorHandlerInterface struct {
	handlers.SegmentPriceFactorHandlerInterface
}
type invoiceStubAdminCustomerManagementHandlerInterface struct {
	handlers.AdminCustomerManagementHandlerInterface
}
type invoiceStubAdminLineNumberAssignmentHandlerInterface struct {
	handlers.AdminLineNumberAssignmentHandlerInterface
}
type invoiceStubCampaignBotHandlerInterface struct {
	handlers.CampaignBotHandlerInterface
}
type invoiceStubTicketHandlerInterface struct {
	handlers.TicketHandlerInterface
}
type invoiceStubShortLinkBotHandlerInterface struct {
	handlers.ShortLinkBotHandlerInterface
}
type invoiceStubShortLinkHandlerInterface struct {
	handlers.ShortLinkHandlerInterface
}
type invoiceStubShortLinkAdminHandlerInterface struct {
	handlers.ShortLinkAdminHandlerInterface
}
type invoiceStubCryptoPaymentHandlerInterface struct {
	handlers.CryptoPaymentHandlerInterface
}
type invoiceStubProfileHandlerInterface struct {
	handlers.ProfileHandlerInterface
}
type invoiceStubMultimediaHandlerInterface struct {
	handlers.MultimediaHandlerInterface
}
type invoiceStubMultimediaAdminHandlerInterface struct {
	handlers.MultimediaAdminHandlerInterface
}
type invoiceStubMultimediaBotHandlerInterface struct {
	handlers.MultimediaBotHandlerInterface
}
type invoiceStubPlatformSettingsHandlerInterface struct {
	handlers.PlatformSettingsHandlerInterface
}
type invoiceStubPlatformSettingsAdminHandlerInterface struct {
	handlers.PlatformSettingsAdminHandlerInterface
}
type invoiceStubAccessControlHandlerInterface struct {
	handlers.AccessControlHandlerInterface
}

func TestTransactionInvoiceFullRouterAuthorization(t *testing.T) {
	app := fiber.New()
	r := &FiberRouter{
		app:                              app,
		authMiddleware:                   middleware.NewAuthMiddleware(invoiceRouterToken{}),
		authzMiddleware:                  middleware.NewAuthorizationMiddleware(invoiceRouterAdminRepo{}),
		authHandler:                      invoiceStubAuthHandlerInterface{},
		bundleHandler:                    invoiceStubBundleHandlerInterface{},
		campaignHandler:                  invoiceStubCampaignHandlerInterface{},
		paymentHandler:                   invoiceStubPaymentHandlerInterface{},
		paymentAdminHandler:              invoiceRouterPaymentHandler{},
		agencyHandler:                    invoiceStubAgencyHandlerInterface{},
		authAdminHandler:                 invoiceStubAuthAdminHandlerInterface{},
		authBotHandler:                   invoiceStubAuthBotHandlerInterface{},
		campaignAdminHandler:             invoiceStubCampaignAdminHandlerInterface{},
		lineNumberHandler:                invoiceStubLineNumberHandlerInterface{},
		lineNumberAdminHandler:           invoiceStubLineNumberAdminHandlerInterface{},
		segmentPriceFactorAdminHandler:   invoiceStubSegmentPriceFactorAdminHandlerInterface{},
		platformBasePriceAdminHandler:    invoiceStubPlatformBasePriceAdminHandlerInterface{},
		platformBasePriceHandler:         invoiceStubPlatformBasePriceHandlerInterface{},
		segmentPriceFactorHandler:        invoiceStubSegmentPriceFactorHandlerInterface{},
		adminCustomerManagementHandler:   invoiceStubAdminCustomerManagementHandlerInterface{},
		adminLineNumberAssignmentHandler: invoiceStubAdminLineNumberAssignmentHandlerInterface{},
		campaignBotHandler:               invoiceStubCampaignBotHandlerInterface{},
		ticketHandler:                    invoiceStubTicketHandlerInterface{},
		shortLinkBotHandler:              invoiceStubShortLinkBotHandlerInterface{},
		shortLinkHandler:                 invoiceStubShortLinkHandlerInterface{},
		shortLinkAdminHandler:            invoiceStubShortLinkAdminHandlerInterface{},
		cryptoPaymentHandler:             invoiceStubCryptoPaymentHandlerInterface{},
		profileHandler:                   invoiceStubProfileHandlerInterface{},
		multimediaHandler:                invoiceStubMultimediaHandlerInterface{},
		multimediaAdminHandler:           invoiceStubMultimediaAdminHandlerInterface{},
		multimediaBotHandler:             invoiceStubMultimediaBotHandlerInterface{},
		platformSettingsHandler:          invoiceStubPlatformSettingsHandlerInterface{},
		platformSettingsAdminHandler:     invoiceStubPlatformSettingsAdminHandlerInterface{},
		accessControlHandler:             invoiceStubAccessControlHandlerInterface{},
	}
	r.SetupRoutes()
	for _, tc := range []struct {
		token string
		want  int
	}{{"", 401}, {"finance", 403}, {"support", 204}} {
		request := httptest.NewRequest("GET", "/api/v1/admin/campaigns/12/review", nil)
		if tc.token != "" {
			request.Header.Set("Authorization", "Bearer "+tc.token)
		}
		response, err := app.Test(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != tc.want {
			t.Errorf("campaign review token %q: got %d, want %d", tc.token, response.StatusCode, tc.want)
		}
	}
	for _, tc := range []struct {
		token string
		want  int
	}{{"", 401}, {"support", 403}, {"finance", 204}} {
		request := httptest.NewRequest("DELETE", "/api/v1/admin/payments/transactions/00000000-0000-0000-0000-000000000001/invoice", nil)
		if tc.token != "" {
			request.Header.Set("Authorization", "Bearer "+tc.token)
		}
		response, err := app.Test(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != tc.want {
			t.Errorf("detach token %q: got %d, want %d", tc.token, response.StatusCode, tc.want)
		}
	}
	for _, tc := range []struct {
		token string
		want  int
	}{{"", 401}, {"invalid", 401}, {"support", 403}, {"finance", 204}} {
		request := httptest.NewRequest("GET", "/api/v1/admin/payments/transaction-invoices/00000000-0000-0000-0000-000000000001", nil)
		if tc.token != "" {
			request.Header.Set("Authorization", "Bearer "+tc.token)
		}
		response, err := app.Test(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != tc.want {
			t.Errorf("token %q: status %d, want %d", tc.token, response.StatusCode, tc.want)
		}
	}
	for _, tc := range []struct {
		token string
		want  int
	}{{"", 401}, {"invalid", 401}, {"customer", 401}, {"support", 403}, {"finance", 204}} {
		request := httptest.NewRequest("GET", "/api/v1/admin/payments/invoice-assets/logo", nil)
		if tc.token != "" {
			request.Header.Set("Authorization", "Bearer "+tc.token)
		}
		response, err := app.Test(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != tc.want {
			t.Errorf("invoice asset token %q: status %d, want %d", tc.token, response.StatusCode, tc.want)
		}
	}
	for _, tc := range []struct {
		token string
		want  int
	}{{"", 401}, {"invalid", 401}, {"expired", 401}, {"revoked", 401}, {"customer", 204}} {
		request := httptest.NewRequest("GET", "/api/v1/payments/transaction-invoices/00000000-0000-0000-0000-000000000001", nil)
		if tc.token != "" {
			request.Header.Set("Authorization", "Bearer "+tc.token)
		}
		response, err := app.Test(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != tc.want {
			t.Errorf("customer token %q: status %d, want %d", tc.token, response.StatusCode, tc.want)
		}
		if response.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("customer token %q: Cache-Control=%q", tc.token, response.Header.Get("Cache-Control"))
		}
	}
}
