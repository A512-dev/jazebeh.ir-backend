package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/app/handlers"
	businessflow "github.com/amirphl/Yamata-no-Orochi/business_flow"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/gofiber/fiber/v3"
)

type receiptNoteFlow struct {
	businessflow.PaymentFlow
	called         bool
	request        dto.SubmitDepositReceiptRequest
	page, pageSize int
	customerID     uint
	lang           string
}

func (s *receiptNoteFlow) SubmitDepositReceipt(_ context.Context, req *dto.SubmitDepositReceiptRequest, _ *businessflow.ClientMetadata) (*dto.SubmitDepositReceiptResponse, error) {
	s.called = true
	s.request = *req
	return &dto.SubmitDepositReceiptResponse{Success: true}, nil
}

func (s *receiptNoteFlow) ListDepositReceipts(_ context.Context, customerID uint, lang string, page, pageSize int) (*dto.ListDepositReceiptsResponse, error) {
	s.called, s.customerID, s.lang, s.page, s.pageSize = true, customerID, lang, page, pageSize
	return receiptNoteItems(), nil
}

type adminReceiptNoteFlow struct{ businessflow.PaymentAdminFlow }

func (s *adminReceiptNoteFlow) AdminListDepositReceipts(_ context.Context, _ models.DepositReceiptFilter, _, _ int, _ string) (*dto.ListDepositReceiptsResponse, error) {
	return receiptNoteItems(), nil
}

func receiptNoteItems() *dto.ListDepositReceiptsResponse {
	return &dto.ListDepositReceiptsResponse{Items: []dto.DepositReceiptItem{{Note: "  یادداشت\nدوم "}, {Note: ""}}}
}

func TestSubmitDepositReceiptNote(t *testing.T) {
	cases := []struct {
		name    string
		note    any
		include bool
		status  int
		code    string
	}{
		{"omitted", nil, false, 201, ""},
		{"empty", "", true, 201, ""},
		{"ordinary", "receipt note", true, 201, ""},
		{"whitespace", " \t\n ", true, 201, ""},
		{"Persian multiline", "  پرداخت\nدوم  ", true, 201, ""},
		{"2000 ASCII", strings.Repeat("a", 2000), true, 201, ""},
		{"2001 ASCII", strings.Repeat("a", 2001), true, 400, "VALIDATION_ERROR"},
		{"2000 Persian", strings.Repeat("پ", 2000), true, 201, ""},
		{"2001 Persian", strings.Repeat("پ", 2001), true, 400, "VALIDATION_ERROR"},
		{"number", 7, true, 400, "INVALID_REQUEST"},
		{"object", map[string]any{"text": "note"}, true, 400, "INVALID_REQUEST"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			flow := &receiptNoteFlow{}
			handler := handlers.NewPaymentHandler(flow, nil, nil, false)
			app := fiber.New()
			app.Post("/", func(c fiber.Ctx) error { c.Locals("customer_id", uint(42)); return handler.SubmitDepositReceipt(c) })
			payload := map[string]any{"amount": 1000, "file_name": "receipt.pdf", "content_type": "application/pdf", "file_size": 1, "file_base64": "YQ=="}
			if tc.include {
				payload["note"] = tc.note
			}
			body, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			resp, err := app.Test(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != tc.status {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tc.status)
			}
			if tc.status == http.StatusCreated {
				want, _ := tc.note.(string)
				if !flow.called || flow.request.Note != want || flow.request.CustomerID != 42 {
					t.Fatalf("flow called=%v request=%+v", flow.called, flow.request)
				}
				return
			}
			if flow.called {
				t.Fatal("flow called for invalid request")
			}
			var result struct {
				Error struct {
					Code    string          `json:"code"`
					Details json.RawMessage `json:"details"`
				} `json:"error"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
				t.Fatal(err)
			}
			if result.Error.Code != tc.code {
				t.Fatalf("error code = %q, want %q", result.Error.Code, tc.code)
			}
			if tc.code == "VALIDATION_ERROR" && !strings.Contains(string(result.Error.Details), "Note must be at most 2000 characters") {
				t.Fatalf("unexpected validation details: %s", result.Error.Details)
			}
		})
	}
}

func TestListDepositReceiptsIncludesNote(t *testing.T) {
	app := fiber.New()
	handler := handlers.NewPaymentHandler(&receiptNoteFlow{}, nil, nil, false)
	app.Get("/", func(c fiber.Ctx) error { c.Locals("customer_id", uint(42)); return handler.ListDepositReceipts(c) })
	assertReceiptNotes(t, app)
}

func TestAdminListDepositReceiptsIncludesNote(t *testing.T) {
	app := fiber.New()
	handler := handlers.NewPaymentAdminHandler(&adminReceiptNoteFlow{}, nil)
	app.Get("/", handler.ListDepositReceipts)
	assertReceiptNotes(t, app)
}

func assertReceiptNotes(t *testing.T, app *fiber.App) {
	t.Helper()
	resp, err := app.Test(httptest.NewRequest(http.MethodGet, "/", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var result struct {
		Data struct {
			Items []map[string]json.RawMessage `json:"items"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	wants := []string{"  یادداشت\nدوم ", ""}
	if len(result.Data.Items) != len(wants) {
		t.Fatalf("items = %d", len(result.Data.Items))
	}
	for i, item := range result.Data.Items {
		raw, ok := item["note"]
		if !ok {
			t.Fatalf("item %d missing note", i)
		}
		var got string
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		if got != wants[i] {
			t.Errorf("item %d note = %q, want %q", i, got, wants[i])
		}
	}
}

func TestCustomerReceiptPagination(t *testing.T) {
	for _, tc := range []struct {
		query              string
		status, page, size int
	}{
		{"?lang=FA", 200, 1, 50},
		{"?lang=FA&page=1&page_size=3", 200, 1, 3},
		{"?lang=FA&page=3&page_size=7", 200, 3, 7},
		{"?page=0", 400, 0, 0},
		{"?page=abc", 400, 0, 0},
		{"?page_size=0", 400, 0, 0},
		{"?page_size=-1", 400, 0, 0},
		{"?page=9223372036854775807&page_size=2", 400, 0, 0},
	} {
		t.Run(tc.query, func(t *testing.T) {
			flow := &receiptNoteFlow{}
			handler := handlers.NewPaymentHandler(flow, nil, nil, false)
			app := fiber.New()
			app.Get("/", func(c fiber.Ctx) error { c.Locals("customer_id", uint(42)); return handler.ListDepositReceipts(c) })
			resp, err := app.Test(httptest.NewRequest(http.MethodGet, "/"+tc.query, nil))
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != tc.status {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tc.status)
			}
			if tc.status == 200 {
				if !flow.called || flow.customerID != 42 || flow.lang != "FA" || flow.page != tc.page || flow.pageSize != tc.size {
					t.Fatalf("flow = %+v", flow)
				}
			} else if flow.called {
				t.Fatal("flow called for invalid pagination")
			}
		})
	}
}
