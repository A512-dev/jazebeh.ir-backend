package handlers

import (
	"bytes"
	"context"
	"io"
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

type customerInvoicePDFRendererStub struct {
	pdf     []byte
	err     error
	calls   int
	invoice *dto.TransactionInvoiceResponse
}

func (s *customerInvoicePDFRendererStub) Render(_ context.Context, invoice *dto.TransactionInvoiceResponse, _ uint) ([]byte, error) {
	s.calls++
	s.invoice = invoice
	return s.pdf, s.err
}

func TestGetTransactionInvoiceHandler(t *testing.T) {
	const validUUID = "00000000-0000-0000-0000-000000000001"
	cases := []struct {
		name, path  string
		customerID  uint
		err         error
		rendererErr error
		want        int
		call        bool
		wantRender  bool
	}{
		{name: "success", path: validUUID, customerID: 17, want: http.StatusOK, call: true, wantRender: true},
		{name: "invalid uuid", path: "bad", customerID: 17, want: http.StatusBadRequest},
		{name: "missing authentication", path: validUUID, want: http.StatusUnauthorized},
		{name: "inactive customer", path: validUUID, customerID: 17, err: businessflow.ErrAccountInactive, want: http.StatusUnauthorized, call: true},
		{name: "missing customer", path: validUUID, customerID: 17, err: businessflow.ErrCustomerNotFound, want: http.StatusUnauthorized, call: true},
		{name: "foreign owner", path: validUUID, customerID: 17, err: businessflow.ErrTransactionInvoiceForbidden, want: http.StatusForbidden, call: true},
		{name: "missing transaction", path: validUUID, customerID: 17, err: businessflow.ErrTransactionNotFound, want: http.StatusNotFound, call: true},
		{name: "missing invoice", path: validUUID, customerID: 17, err: businessflow.ErrTransactionInvoiceNotFound, want: http.StatusNotFound, call: true},
		{name: "internal", path: validUUID, customerID: 17, err: context.DeadlineExceeded, want: http.StatusInternalServerError, call: true},
		{name: "renderer error", path: validUUID, customerID: 17, rendererErr: context.DeadlineExceeded, want: http.StatusInternalServerError, call: true, wantRender: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			flow := &customerInvoiceFlowStub{response: &dto.TransactionInvoiceResponse{TransactionUUID: validUUID, Items: []dto.TransactionInvoiceItemResponse{}}, err: tc.err}
			pdf := []byte("%PDF-1.7\nfixture\n%%EOF\n")
			renderer := &customerInvoicePDFRendererStub{pdf: pdf, err: tc.rendererErr}
			h := NewPaymentHandler(nil, flow, renderer, false)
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
			if (renderer.calls > 0) != tc.wantRender {
				t.Fatalf("renderer calls=%d, want render=%t", renderer.calls, tc.wantRender)
			}
			if resp.Header.Get("Cache-Control") != "no-store" {
				t.Fatalf("cache control=%q", resp.Header.Get("Cache-Control"))
			}
			if tc.call && (flow.uuid != validUUID || flow.customerID != tc.customerID) {
				t.Fatalf("flow args uuid=%q customer=%d", flow.uuid, flow.customerID)
			}
			if tc.want == http.StatusOK {
				body, readErr := io.ReadAll(resp.Body)
				if readErr != nil {
					t.Fatal(readErr)
				}
				if !bytes.Equal(body, pdf) {
					t.Fatalf("response body does not contain the rendered PDF")
				}
				if got := resp.Header.Get("Content-Type"); got != "application/pdf" {
					t.Fatalf("content type=%q", got)
				}
				if got, want := resp.Header.Get("Content-Disposition"), `attachment; filename="invoice-`+validUUID+`.pdf"`; got != want {
					t.Fatalf("content disposition=%q want=%q", got, want)
				}
				if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
					t.Fatalf("nosniff=%q", resp.Header.Get("X-Content-Type-Options"))
				}
				if bytes.Contains(body, []byte(`"success"`)) || bytes.Contains(body, []byte("<html")) {
					t.Fatalf("customer success response is not a PDF")
				}
			} else if resp.Header.Get("Content-Type") == "application/pdf" || resp.Header.Get("Content-Disposition") != "" {
				t.Fatalf("PDF headers set on unsuccessful response: %v", resp.Header)
			} else if tc.rendererErr != nil {
				body, readErr := io.ReadAll(resp.Body)
				if readErr != nil {
					t.Fatal(readErr)
				}
				if !bytes.Contains(body, []byte("INTERNAL_SERVER_ERROR")) || bytes.Contains(body, []byte(tc.rendererErr.Error())) {
					t.Fatalf("renderer error envelope exposed internals or omitted error code: %s", body)
				}
			}
		})
	}
}
