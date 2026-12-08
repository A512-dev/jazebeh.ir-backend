package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	businessflow "github.com/amirphl/Yamata-no-Orochi/business_flow"
	"github.com/gofiber/fiber/v3"
)

type customerInvoiceFlowStub struct {
	businessflow.TransactionInvoiceFlow
	response   *dto.TransactionInvoiceResponse
	err        error
	calls      int
	uuid       string
	customerID uint
}

func (s *customerInvoiceFlowStub) GetForCustomerByTransactionUUID(_ context.Context, uuid string, customerID uint) (*dto.TransactionInvoiceResponse, error) {
	s.calls++
	s.uuid, s.customerID = uuid, customerID
	return s.response, s.err
}

func TestGetTransactionInvoiceHandler(t *testing.T) {
	const validUUID = "00000000-0000-0000-0000-000000000001"
	cases := []struct {
		name, path string
		customerID uint
		err        error
		want       int
		call       bool
	}{
		{name: "success", path: validUUID, customerID: 17, want: http.StatusOK, call: true},
		{name: "invalid uuid", path: "bad", customerID: 17, want: http.StatusBadRequest},
		{name: "missing authentication", path: validUUID, want: http.StatusUnauthorized},
		{name: "inactive customer", path: validUUID, customerID: 17, err: businessflow.ErrAccountInactive, want: http.StatusUnauthorized, call: true},
		{name: "missing customer", path: validUUID, customerID: 17, err: businessflow.ErrCustomerNotFound, want: http.StatusUnauthorized, call: true},
		{name: "foreign owner", path: validUUID, customerID: 17, err: businessflow.ErrTransactionInvoiceForbidden, want: http.StatusForbidden, call: true},
		{name: "missing transaction", path: validUUID, customerID: 17, err: businessflow.ErrTransactionNotFound, want: http.StatusNotFound, call: true},
		{name: "missing invoice", path: validUUID, customerID: 17, err: businessflow.ErrTransactionInvoiceNotFound, want: http.StatusNotFound, call: true},
		{name: "internal", path: validUUID, customerID: 17, err: context.DeadlineExceeded, want: http.StatusInternalServerError, call: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			flow := &customerInvoiceFlowStub{response: &dto.TransactionInvoiceResponse{TransactionUUID: validUUID, Items: []dto.TransactionInvoiceItemResponse{}}, err: tc.err}
			h := NewPaymentHandler(nil, flow, false)
			app := fiber.New()
			app.Get("/invoice/:transaction_uuid", func(c fiber.Ctx) error {
				if tc.customerID != 0 {
					c.Locals("customer_id", tc.customerID)
				}
				return h.GetTransactionInvoice(c)
			})
			resp, err := app.Test(httptest.NewRequest(http.MethodGet, "/invoice/"+tc.path, nil))
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != tc.want {
				t.Fatalf("status=%d want=%d", resp.StatusCode, tc.want)
			}
			if (flow.calls > 0) != tc.call {
				t.Fatalf("flow calls=%d, want call=%t", flow.calls, tc.call)
			}
			if resp.Header.Get("Cache-Control") != "no-store" {
				t.Fatalf("cache control=%q", resp.Header.Get("Cache-Control"))
			}
			if tc.call && (flow.uuid != validUUID || flow.customerID != tc.customerID) {
				t.Fatalf("flow args uuid=%q customer=%d", flow.uuid, flow.customerID)
			}
		})
	}
}
