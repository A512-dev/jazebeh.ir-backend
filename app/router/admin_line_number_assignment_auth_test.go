package router

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/app/authorization"
	"github.com/amirphl/Yamata-no-Orochi/app/handlers"
	"github.com/amirphl/Yamata-no-Orochi/app/middleware"
	"github.com/amirphl/Yamata-no-Orochi/app/services"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
	"github.com/gofiber/fiber/v3"
)

type assignmentRouterToken struct{ services.TokenService }

func (assignmentRouterToken) ValidateToken(token string) (*services.TokenClaims, error) {
	if token == "customer" {
		return &services.TokenClaims{CustomerID: 7, TokenType: "access"}, nil
	}
	return nil, services.ErrTokenInvalid
}

func (assignmentRouterToken) ValidateAdminToken(token string) (*services.AdminTokenClaims, error) {
	ids := map[string]uint{
		"superadmin":   1,
		"finance":      2,
		"support":      3,
		"content":      4,
		"media_upload": 5,
		"readonly":     6,
		"inactive":     7,
		"missing":      8,
		"denied":       9,
	}
	id, ok := ids[token]
	if !ok {
		return nil, services.ErrTokenInvalid
	}
	return &services.AdminTokenClaims{AdminID: id, TokenType: "access"}, nil
}

type assignmentRouterAdminRepo struct{ repository.AdminRepository }

func (assignmentRouterAdminRepo) ByID(_ context.Context, id uint) (*models.Admin, error) {
	switch id {
	case 7:
		active := false
		return &models.Admin{Roles: []string{"superadmin"}, IsActive: &active}, nil
	case 8:
		return nil, nil
	case 9:
		return &models.Admin{
			Roles:             []string{"superadmin"},
			DeniedPermissions: []string{string(authorization.PermissionLineNumberAssignment)},
		}, nil
	}
	roles := map[uint]string{
		1: "superadmin",
		2: "finance",
		3: "support",
		4: "content",
		5: "media_upload",
		6: "readonly",
	}
	return &models.Admin{Roles: []string{roles[id]}}, nil
}

type assignmentAuthHandler struct {
	handlers.AdminLineNumberAssignmentHandlerInterface
}

func (assignmentAuthHandler) List(c fiber.Ctx) error     { return c.SendStatus(fiber.StatusNoContent) }
func (assignmentAuthHandler) Assign(c fiber.Ctx) error   { return c.SendStatus(fiber.StatusNoContent) }
func (assignmentAuthHandler) Deassign(c fiber.Ctx) error { return c.SendStatus(fiber.StatusNoContent) }
func (assignmentAuthHandler) ClearForCustomer(c fiber.Ctx) error {
	return c.SendStatus(fiber.StatusNoContent)
}

type assignmentLineNumberAdminHandler struct {
	handlers.LineNumberAdminHandlerInterface
}

func (assignmentLineNumberAdminHandler) CreateLineNumber(c fiber.Ctx) error {
	return c.SendStatus(fiber.StatusNoContent)
}

func newAssignmentAuthTestRouter() *fiber.App {
	app := fiber.New()
	r := &FiberRouter{
		app:                              app,
		authMiddleware:                   middleware.NewAuthMiddleware(assignmentRouterToken{}),
		authzMiddleware:                  middleware.NewAuthorizationMiddleware(assignmentRouterAdminRepo{}),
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
		lineNumberAdminHandler:           assignmentLineNumberAdminHandler{},
		segmentPriceFactorAdminHandler:   invoiceStubSegmentPriceFactorAdminHandlerInterface{},
		platformBasePriceAdminHandler:    invoiceStubPlatformBasePriceAdminHandlerInterface{},
		platformBasePriceHandler:         invoiceStubPlatformBasePriceHandlerInterface{},
		segmentPriceFactorHandler:        invoiceStubSegmentPriceFactorHandlerInterface{},
		adminCustomerManagementHandler:   invoiceStubAdminCustomerManagementHandlerInterface{},
		adminLineNumberAssignmentHandler: assignmentAuthHandler{},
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
	return app
}

func assignmentAuthRequest(t *testing.T, app *fiber.App, method, path, token string) (*http.Response, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var body map[string]any
	if resp.StatusCode >= 400 {
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
	}
	return resp, body
}

func TestAdminLineNumberAssignmentRouteAuthorization(t *testing.T) {
	app := newAssignmentAuthTestRouter()
	routes := []struct {
		method string
		path   string
	}{
		{method: http.MethodGet, path: "/api/v1/admin/line-number-assignments"},
		{method: http.MethodPost, path: "/api/v1/admin/line-number-assignments"},
		{method: http.MethodDelete, path: "/api/v1/admin/line-number-assignments"},
		{method: http.MethodDelete, path: "/api/v1/admin/line-number-assignments/42"},
	}
	for _, route := range routes {
		for _, tc := range []struct {
			name  string
			token string
			want  int
		}{
			{name: "unauthenticated", want: http.StatusUnauthorized},
			{name: "invalid token", token: "invalid", want: http.StatusUnauthorized},
			{name: "customer token", token: "customer", want: http.StatusUnauthorized},
			{name: "superadmin", token: "superadmin", want: http.StatusNoContent},
			{name: "finance", token: "finance", want: http.StatusNoContent},
			{name: "support", token: "support", want: http.StatusNoContent},
			{name: "content", token: "content", want: http.StatusNoContent},
			{name: "media upload", token: "media_upload", want: http.StatusNoContent},
			{name: "readonly", token: "readonly", want: http.StatusNoContent},
		} {
			t.Run(route.method+" "+route.path+"/"+tc.name, func(t *testing.T) {
				resp, _ := assignmentAuthRequest(t, app, route.method, route.path, tc.token)
				if resp.StatusCode != tc.want {
					t.Fatalf("status = %d, want %d", resp.StatusCode, tc.want)
				}
			})
		}
	}
}

func TestAdminLineNumberAssignmentRejectsInactiveOrDeniedAdmin(t *testing.T) {
	app := newAssignmentAuthTestRouter()
	path := "/api/v1/admin/line-number-assignments"
	for _, tc := range []struct {
		name     string
		token    string
		wantCode string
	}{
		{name: "inactive admin", token: "inactive", wantCode: "ADMIN_INACTIVE"},
		{name: "missing admin", token: "missing", wantCode: "ADMIN_INACTIVE"},
		{name: "explicit deny", token: "denied", wantCode: "PERMISSION_DENIED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp, body := assignmentAuthRequest(t, app, http.MethodGet, path, tc.token)
			if resp.StatusCode != http.StatusForbidden {
				t.Fatalf("status = %d, want 403", resp.StatusCode)
			}
			errObj := body["error"].(map[string]any)
			if errObj["code"] != tc.wantCode {
				t.Fatalf("error = %#v", errObj)
			}
			if tc.wantCode == "PERMISSION_DENIED" {
				details := errObj["details"].(map[string]any)
				if details["permission"] != string(authorization.PermissionLineNumberAssignment) {
					t.Fatalf("details = %#v", details)
				}
			}
		})
	}
}

func TestReadonlyRoleCannotMutateLineNumberInventory(t *testing.T) {
	app := newAssignmentAuthTestRouter()
	path := "/api/v1/admin/line-numbers"
	for _, tc := range []struct {
		name  string
		token string
		want  int
	}{
		{name: "readonly denied inventory write", token: "readonly", want: http.StatusForbidden},
		{name: "superadmin allowed inventory write", token: "superadmin", want: http.StatusNoContent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp, _ := assignmentAuthRequest(t, app, http.MethodPost, path, tc.token)
			if resp.StatusCode != tc.want {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tc.want)
			}
		})
	}
}
