package middleware_test

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/app/middleware"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
	"github.com/gofiber/fiber/v3"
)

type invoiceAuthorizationAdminRepo struct {
	repository.AdminRepository
	admin *models.Admin
}

func (r invoiceAuthorizationAdminRepo) ByID(context.Context, uint) (*models.Admin, error) {
	return r.admin, nil
}

func TestTransactionInvoiceAuthorization(t *testing.T) {
	for _, tc := range []struct {
		name, role    string
		authenticated bool
		want          int
	}{
		{name: "unauthenticated", want: 401},
		{name: "finance", role: "finance", authenticated: true, want: 200},
		{name: "support", role: "support", authenticated: true, want: 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := fiber.New()
			auth := middleware.NewAuthorizationMiddleware(invoiceAuthorizationAdminRepo{admin: &models.Admin{Roles: []string{tc.role}}})
			app.Use(func(c fiber.Ctx) error {
				if tc.authenticated {
					c.Locals("admin_id", uint(1))
				}
				return c.Next()
			})
			app.Get("/api/v1/admin/payments/transaction-invoices/:transaction_uuid", auth.AdminAuthorize(), func(c fiber.Ctx) error { return c.SendStatus(200) })
			response, err := app.Test(httptest.NewRequest("GET", "/api/v1/admin/payments/transaction-invoices/00000000-0000-0000-0000-000000000001", nil))
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			if response.StatusCode != tc.want {
				t.Fatalf("status = %d, want %d", response.StatusCode, tc.want)
			}
		})
	}
}
