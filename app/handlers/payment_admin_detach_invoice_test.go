package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	businessflow "github.com/amirphl/Yamata-no-Orochi/business_flow"
	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
)

type detachHandlerFlow struct {
	businessflow.PaymentAdminFlow
	called   bool
	detached bool
	err      error
}

func (f *detachHandlerFlow) DetachInvoiceFromTransaction(_ context.Context, trx uuid.UUID, admin uint, _ *businessflow.ClientMetadata) (*dto.AdminDetachInvoiceResponse, error) {
	f.called = true
	return &dto.AdminDetachInvoiceResponse{TransactionUUID: trx.String(), Detached: f.detached, InvoiceType: "none"}, f.err
}
func TestDetachInvoiceHandler(t *testing.T) {
	const id = "00000000-0000-0000-0000-000000000001"
	const zero = "00000000-0000-0000-0000-000000000000"
	tests := []struct {
		name, trx     string
		detached      bool
		err           error
		status        int
		code, message string
		called        bool
	}{
		{"detached", id, true, nil, 200, "", "Invoice detached from transaction", true},
		{"empty", id, false, nil, 200, "", "Transaction has no attached invoice", true},
		{"bad transaction", "invalid", false, nil, 400, "TRANSACTION_UUID_INVALID", "", false},
		{"zero transaction", zero, false, nil, 400, "TRANSACTION_UUID_INVALID", "", false},
		{"missing", id, false, businessflow.ErrTransactionNotFound, 404, "TRANSACTION_NOT_FOUND", "", true},
		{"structured", id, false, businessflow.ErrTransactionInvoiceAlreadyExists, 409, "TRANSACTION_INVOICE_ALREADY_EXISTS", "", true},
		{"invalid association", id, false, businessflow.ErrTransactionInvoiceAssociationInvalid, 409, "TRANSACTION_INVOICE_ASSOCIATION_INVALID", "", true},
		{"failure", id, false, errors.New("failure"), 500, "ADMIN_DETACH_INVOICE_FAILED", "", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			flow := &detachHandlerFlow{detached: tc.detached, err: tc.err}
			h := NewPaymentAdminHandler(flow, nil)
			app := fiber.New()
			app.Delete("/transactions/:transaction_uuid/invoice", func(c fiber.Ctx) error { c.Locals("admin_id", uint(7)); return h.DetachInvoiceFromTransaction(c) })
			resp, err := app.Test(httptest.NewRequest("DELETE", "/transactions/"+tc.trx+"/invoice", nil))
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			var body map[string]any
			if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != tc.status || flow.called != tc.called {
				t.Fatalf("status=%d called=%v body=%v", resp.StatusCode, flow.called, body)
			}
			if tc.code != "" {
				if body["error"].(map[string]any)["code"] != tc.code {
					t.Fatal(body)
				}
				return
			}
			data := body["data"].(map[string]any)
			value, ok := data["customer_invoice_uuid"]
			if !ok || value != nil || data["transaction_uuid"] != id || data["invoice_type"] != "none" || data["detached"] != tc.detached || body["message"] != tc.message {
				t.Fatal(body)
			}
		})
	}
}
