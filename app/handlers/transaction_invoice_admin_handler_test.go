package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	businessflow "github.com/amirphl/Yamata-no-Orochi/business_flow"
	"github.com/gofiber/fiber/v3"
)

type invoiceHandlerTestFlow struct {
	businessflow.TransactionInvoiceFlow
	err error
}

func (f invoiceHandlerTestFlow) Create(context.Context, *dto.CreateTransactionInvoiceRequest) (*dto.TransactionInvoiceResponse, error) {
	return &dto.TransactionInvoiceResponse{}, f.err
}
func (f invoiceHandlerTestFlow) GetByTransactionUUID(context.Context, string) (*dto.TransactionInvoiceResponse, error) {
	return &dto.TransactionInvoiceResponse{}, f.err
}
func (f invoiceHandlerTestFlow) Update(context.Context, string, *dto.UpdateTransactionInvoiceRequest) (*dto.TransactionInvoiceResponse, error) {
	return &dto.TransactionInvoiceResponse{}, f.err
}
func (f invoiceHandlerTestFlow) SoftDelete(context.Context, string) error { return f.err }

func TestTransactionInvoiceHandlers(t *testing.T) {
	const id = "00000000-0000-0000-0000-000000000001"
	tests := []struct {
		name, method, path, body string
		err                      error
		want                     int
	}{
		{name: "create", method: http.MethodPost, path: "/api/v1/admin/payments/transaction-invoices", body: `{"transaction_uuid":"` + id + `"}`, want: http.StatusCreated},
		{name: "get", method: http.MethodGet, path: "/api/v1/admin/payments/transaction-invoices/" + id, want: http.StatusOK},
		{name: "update", method: http.MethodPut, path: "/api/v1/admin/payments/transaction-invoices/" + id, body: `{}`, want: http.StatusOK},
		{name: "update invoice number", method: http.MethodPut, path: "/api/v1/admin/payments/transaction-invoices/" + id, body: `{"invoice_number":1234}`, want: http.StatusOK},
		{name: "invalid invoice number", method: http.MethodPut, path: "/api/v1/admin/payments/transaction-invoices/" + id, body: `{"invoice_number":0}`, want: http.StatusBadRequest},
		{name: "immutable transaction id", method: http.MethodPut, path: "/api/v1/admin/payments/transaction-invoices/" + id, body: `{"transaction_id":null}`, want: http.StatusBadRequest},
		{name: "immutable transaction uuid", method: http.MethodPut, path: "/api/v1/admin/payments/transaction-invoices/" + id, body: `{"TRANSACTION_UUID":"` + id + `"}`, want: http.StatusBadRequest},
		{name: "delete", method: http.MethodDelete, path: "/api/v1/admin/payments/transaction-invoices/" + id, want: http.StatusOK},
		{name: "invalid uuid", method: http.MethodGet, path: "/api/v1/admin/payments/transaction-invoices/invalid", want: http.StatusBadRequest},
		{name: "calculated line total accepted on create", method: http.MethodPost, path: "/api/v1/admin/payments/transaction-invoices", body: `{"transaction_uuid":"` + id + `","items":[{"line_total":3}]}`, want: http.StatusCreated},
		{name: "calculated line total accepted on update", method: http.MethodPut, path: "/api/v1/admin/payments/transaction-invoices/" + id, body: `{"items":[{"line_total":null}]}`, want: http.StatusOK},
		{name: "invalid quantity", method: http.MethodPut, path: "/api/v1/admin/payments/transaction-invoices/" + id, body: `{"items":[{"quantity":"bad"}]}`, want: http.StatusBadRequest},
		{name: "invalid date format", method: http.MethodPut, path: "/api/v1/admin/payments/transaction-invoices/" + id, body: `{"invoice_date":"today"}`, want: http.StatusBadRequest},
		{name: "amount overflow", method: http.MethodPut, path: "/api/v1/admin/payments/transaction-invoices/" + id, body: `{}`, err: businessflow.ErrTransactionInvoiceAmountOverflow, want: http.StatusBadRequest},
		{name: "missing transaction", method: http.MethodGet, path: "/api/v1/admin/payments/transaction-invoices/" + id, err: businessflow.ErrTransactionNotFound, want: http.StatusNotFound},
		{name: "not found", method: http.MethodGet, path: "/api/v1/admin/payments/transaction-invoices/" + id, err: businessflow.ErrTransactionInvoiceNotFound, want: http.StatusNotFound},
		{name: "conflict", method: http.MethodPost, path: "/api/v1/admin/payments/transaction-invoices", body: `{"transaction_uuid":"` + id + `"}`, err: businessflow.ErrTransactionExternalInvoiceExists, want: http.StatusConflict},
		{name: "invoice number conflict", method: http.MethodPut, path: "/api/v1/admin/payments/transaction-invoices/" + id, body: `{"invoice_number":1234}`, err: businessflow.ErrTransactionInvoiceNumberConflict, want: http.StatusConflict},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			app := fiber.New()
			h := NewPaymentAdminHandler(nil, invoiceHandlerTestFlow{err: tc.err})
			app.Post("/api/v1/admin/payments/transaction-invoices", h.CreateTransactionInvoice)
			app.Get("/api/v1/admin/payments/transaction-invoices/:transaction_uuid", h.GetTransactionInvoice)
			app.Put("/api/v1/admin/payments/transaction-invoices/:transaction_uuid", h.UpdateTransactionInvoice)
			app.Delete("/api/v1/admin/payments/transaction-invoices/:transaction_uuid", h.DeleteTransactionInvoice)
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			resp, err := app.Test(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != tc.want {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tc.want)
			}
		})
	}
}
