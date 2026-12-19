package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	businessflow "github.com/amirphl/Yamata-no-Orochi/business_flow"
	"github.com/gofiber/fiber/v3"
)

type assignmentHandlerFlowStub struct {
	listFn     func(context.Context, *dto.AdminLineNumberAssignmentsListRequest) (*dto.AdminLineNumberAssignmentsResponse, error)
	assignFn   func(context.Context, *dto.AdminLineNumberAssignmentRequest) (*dto.AdminLineNumberAssignmentBatchResponse, error)
	deassignFn func(context.Context, *dto.AdminLineNumberAssignmentRequest) (*dto.AdminLineNumberAssignmentBatchResponse, error)
	clearFn    func(context.Context, uint) (*dto.AdminClearLineNumberAssignmentsResponse, error)
}

func (s *assignmentHandlerFlowStub) List(
	ctx context.Context,
	req *dto.AdminLineNumberAssignmentsListRequest,
) (*dto.AdminLineNumberAssignmentsResponse, error) {
	return s.listFn(ctx, req)
}

func (s *assignmentHandlerFlowStub) Assign(
	ctx context.Context,
	req *dto.AdminLineNumberAssignmentRequest,
) (*dto.AdminLineNumberAssignmentBatchResponse, error) {
	return s.assignFn(ctx, req)
}

func (s *assignmentHandlerFlowStub) Deassign(
	ctx context.Context,
	req *dto.AdminLineNumberAssignmentRequest,
) (*dto.AdminLineNumberAssignmentBatchResponse, error) {
	return s.deassignFn(ctx, req)
}

func (s *assignmentHandlerFlowStub) ClearForCustomer(
	ctx context.Context,
	customerID uint,
) (*dto.AdminClearLineNumberAssignmentsResponse, error) {
	return s.clearFn(ctx, customerID)
}

func decodeAssignmentAPIResponse(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("decode response %q: %v", body, err)
	}
	return payload
}

func readResponseBody(t *testing.T, resp *http.Response) []byte {
	t.Helper()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func TestAdminLineNumberAssignmentHandlerList(t *testing.T) {
	var captured *dto.AdminLineNumberAssignmentsListRequest
	flow := &assignmentHandlerFlowStub{
		listFn: func(_ context.Context, req *dto.AdminLineNumberAssignmentsListRequest) (*dto.AdminLineNumberAssignmentsResponse, error) {
			copied := *req
			captured = &copied
			return &dto.AdminLineNumberAssignmentsResponse{
				Message:  "assignments loaded",
				Items:    []dto.AdminLineNumberAssignmentDTO{{ID: 1, CustomerID: 7, LineNumberID: 9, LineNumber: "0912"}},
				Page:     2,
				PageSize: 25,
				HasMore:  true,
			}, nil
		},
	}
	app := fiber.New()
	handler := NewAdminLineNumberAssignmentHandler(flow)
	app.Get("/api/v1/admin/line-number-assignments", handler.List)

	req := httptest.NewRequest(
		http.MethodGet,
		"/api/v1/admin/line-number-assignments?customer_id=7&line_number_id=9&is_active=false&page=2&page_size=25",
		nil,
	)
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if captured == nil || captured.CustomerID == nil || *captured.CustomerID != 7 ||
		captured.LineNumberID == nil || *captured.LineNumberID != 9 ||
		captured.IsActive == nil || *captured.IsActive ||
		captured.Page != 2 || captured.PageSize != 25 {
		t.Fatalf("captured request = %+v", captured)
	}
	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body["success"] != true || body["message"] != "assignments loaded" {
		t.Fatalf("response = %#v", body)
	}
	data := body["data"].(map[string]any)
	if data["page"].(float64) != 2 || data["page_size"].(float64) != 25 || data["has_more"] != true {
		t.Fatalf("data = %#v", data)
	}
}

func TestAdminLineNumberAssignmentHandlerListRejectsInvalidQuery(t *testing.T) {
	for _, query := range []string{
		"customer_id=0",
		"customer_id=abc",
		"line_number_id=0",
		"line_number_id=-1",
		"is_active=maybe",
		"page=0",
		"page=abc",
		"page_size=0",
		"page_size=101",
	} {
		t.Run(query, func(t *testing.T) {
			called := false
			flow := &assignmentHandlerFlowStub{
				listFn: func(context.Context, *dto.AdminLineNumberAssignmentsListRequest) (*dto.AdminLineNumberAssignmentsResponse, error) {
					called = true
					return nil, nil
				},
			}
			app := fiber.New()
			handler := NewAdminLineNumberAssignmentHandler(flow)
			app.Get("/api/v1/admin/line-number-assignments", handler.List)
			req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/line-number-assignments?"+query, nil)
			resp, err := app.Test(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", resp.StatusCode)
			}
			if called {
				t.Fatal("flow must not be called for invalid query input")
			}
		})
	}
}

func TestAdminLineNumberAssignmentHandlerListMapsFlowErrors(t *testing.T) {
	for _, tc := range []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{
			name:       "validation",
			err:        businessflow.NewBusinessError("VALIDATION_ERROR", "bad page", nil),
			wantStatus: http.StatusBadRequest,
			wantCode:   "VALIDATION_ERROR",
		},
		{
			name:       "storage failure",
			err:        businessflow.NewBusinessError("LINE_NUMBER_ASSIGNMENT_LIST_FAILED", "list failed", errors.New("db down")),
			wantStatus: http.StatusInternalServerError,
			wantCode:   "LINE_NUMBER_ASSIGNMENT_LIST_FAILED",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flow := &assignmentHandlerFlowStub{
				listFn: func(context.Context, *dto.AdminLineNumberAssignmentsListRequest) (*dto.AdminLineNumberAssignmentsResponse, error) {
					return nil, tc.err
				},
			}
			app := fiber.New()
			handler := NewAdminLineNumberAssignmentHandler(flow)
			app.Get("/api/v1/admin/line-number-assignments", handler.List)
			req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/line-number-assignments", nil)
			resp, err := app.Test(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != tc.wantStatus {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tc.wantStatus)
			}
			var body struct {
				Success bool `json:"success"`
				Error   struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if body.Success || body.Error.Code != tc.wantCode {
				t.Fatalf("body = %+v", body)
			}
		})
	}
}

func TestAdminLineNumberAssignmentHandlerBatchSuccess(t *testing.T) {
	for _, tc := range []struct {
		name     string
		method   string
		register func(*fiber.App, *AdminLineNumberAssignmentHandler)
		hook     func(*assignmentHandlerFlowStub, *dto.AdminLineNumberAssignmentRequest)
	}{
		{
			name:   "assign",
			method: http.MethodPost,
			register: func(app *fiber.App, h *AdminLineNumberAssignmentHandler) {
				app.Post("/api/v1/admin/line-number-assignments", h.Assign)
			},
			hook: func(flow *assignmentHandlerFlowStub, req *dto.AdminLineNumberAssignmentRequest) {
				flow.assignFn = func(_ context.Context, got *dto.AdminLineNumberAssignmentRequest) (*dto.AdminLineNumberAssignmentBatchResponse, error) {
					*req = *got
					return &dto.AdminLineNumberAssignmentBatchResponse{
						Message: "assigned",
						Results: []dto.AdminLineNumberAssignmentResult{
							{CustomerID: 1, LineNumberID: 10, Status: dto.LineNumberAssignmentStatusAssigned},
							{CustomerID: 2, LineNumberID: 11, Status: dto.LineNumberAssignmentStatusCustomerNotFound},
						},
					}, nil
				}
			},
		},
		{
			name:   "deassign",
			method: http.MethodDelete,
			register: func(app *fiber.App, h *AdminLineNumberAssignmentHandler) {
				app.Delete("/api/v1/admin/line-number-assignments", h.Deassign)
			},
			hook: func(flow *assignmentHandlerFlowStub, req *dto.AdminLineNumberAssignmentRequest) {
				flow.deassignFn = func(_ context.Context, got *dto.AdminLineNumberAssignmentRequest) (*dto.AdminLineNumberAssignmentBatchResponse, error) {
					*req = *got
					return &dto.AdminLineNumberAssignmentBatchResponse{
						Message: "deassigned",
						Results: []dto.AdminLineNumberAssignmentResult{
							{CustomerID: 1, LineNumberID: 10, Status: dto.LineNumberAssignmentStatusDeassigned},
							{CustomerID: 1, LineNumberID: 10, Status: dto.LineNumberAssignmentStatusAlreadyDeassigned},
						},
					}, nil
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var captured dto.AdminLineNumberAssignmentRequest
			flow := &assignmentHandlerFlowStub{}
			tc.hook(flow, &captured)
			app := fiber.New()
			handler := NewAdminLineNumberAssignmentHandler(flow).(*AdminLineNumberAssignmentHandler)
			tc.register(app, handler)
			req := httptest.NewRequest(
				tc.method,
				"/api/v1/admin/line-number-assignments",
				strings.NewReader(`{"items":[{"customer_id":1,"line_number_id":10},{"customer_id":2,"line_number_id":11}]}`),
			)
			req.Header.Set("Content-Type", "application/json")
			resp, err := app.Test(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want 200", resp.StatusCode)
			}
			if len(captured.Items) != 2 || captured.Items[0].CustomerID != 1 || captured.Items[1].LineNumberID != 11 {
				t.Fatalf("captured items = %+v", captured.Items)
			}
			var body map[string]any
			if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if body["success"] != true {
				t.Fatalf("body = %#v", body)
			}
			data := body["data"].(map[string]any)
			results := data["results"].([]any)
			if len(results) != 2 {
				t.Fatalf("results = %#v", results)
			}
		})
	}
}

func TestAdminLineNumberAssignmentHandlerBatchRejectsInvalidBody(t *testing.T) {
	for _, body := range []string{
		`{`,
		`{}`,
		`{"items":[]}`,
		`{"items":[{"customer_id":0,"line_number_id":1}]}`,
		`{"items":[{"customer_id":1,"line_number_id":0}]}`,
	} {
		t.Run(body, func(t *testing.T) {
			called := false
			flow := &assignmentHandlerFlowStub{
				assignFn: func(context.Context, *dto.AdminLineNumberAssignmentRequest) (*dto.AdminLineNumberAssignmentBatchResponse, error) {
					called = true
					return nil, nil
				},
				deassignFn: func(context.Context, *dto.AdminLineNumberAssignmentRequest) (*dto.AdminLineNumberAssignmentBatchResponse, error) {
					called = true
					return nil, nil
				},
			}
			app := fiber.New()
			handler := NewAdminLineNumberAssignmentHandler(flow)
			app.Post("/api/v1/admin/line-number-assignments", handler.Assign)
			app.Delete("/api/v1/admin/line-number-assignments", handler.Deassign)
			for _, method := range []string{http.MethodPost, http.MethodDelete} {
				req := httptest.NewRequest(method, "/api/v1/admin/line-number-assignments", strings.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				resp, err := app.Test(req)
				if err != nil {
					t.Fatal(err)
				}
				resp.Body.Close()
				if resp.StatusCode != http.StatusBadRequest {
					t.Fatalf("%s status = %d, want 400", method, resp.StatusCode)
				}
			}
			if called {
				t.Fatal("flow must not be called for invalid batch payload")
			}
		})
	}
}

func TestAdminLineNumberAssignmentHandlerBatchMapsFlowErrors(t *testing.T) {
	for _, tc := range []struct {
		name       string
		method     string
		failAssign bool
		err        error
		wantStatus int
		wantCode   string
	}{
		{
			name:       "validation",
			method:     http.MethodPost,
			failAssign: true,
			err:        businessflow.NewBusinessError("VALIDATION_ERROR", "bad items", nil),
			wantStatus: http.StatusBadRequest,
			wantCode:   "VALIDATION_ERROR",
		},
		{
			name:       "internal",
			method:     http.MethodPost,
			failAssign: true,
			err:        businessflow.NewBusinessError("LINE_NUMBER_ASSIGNMENT_FAILED", "batch failed", errors.New("db down")),
			wantStatus: http.StatusInternalServerError,
			wantCode:   "LINE_NUMBER_ASSIGNMENT_FAILED",
		},
		{
			name:       "deassignment internal",
			method:     http.MethodDelete,
			err:        businessflow.NewBusinessError("LINE_NUMBER_DEASSIGNMENT_FAILED", "batch failed", errors.New("db down")),
			wantStatus: http.StatusInternalServerError,
			wantCode:   "LINE_NUMBER_DEASSIGNMENT_FAILED",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flow := &assignmentHandlerFlowStub{
				assignFn: func(context.Context, *dto.AdminLineNumberAssignmentRequest) (*dto.AdminLineNumberAssignmentBatchResponse, error) {
					if !tc.failAssign {
						return nil, businessflow.NewBusinessError("VALIDATION_ERROR", "wrong flow", nil)
					}
					return nil, tc.err
				},
				deassignFn: func(context.Context, *dto.AdminLineNumberAssignmentRequest) (*dto.AdminLineNumberAssignmentBatchResponse, error) {
					if tc.failAssign {
						return nil, businessflow.NewBusinessError("VALIDATION_ERROR", "wrong flow", nil)
					}
					return nil, tc.err
				},
			}
			app := fiber.New()
			handler := NewAdminLineNumberAssignmentHandler(flow)
			app.Post("/api/v1/admin/line-number-assignments", handler.Assign)
			app.Delete("/api/v1/admin/line-number-assignments", handler.Deassign)
			req := httptest.NewRequest(
				tc.method,
				"/api/v1/admin/line-number-assignments",
				strings.NewReader(`{"items":[{"customer_id":1,"line_number_id":10}]}`),
			)
			req.Header.Set("Content-Type", "application/json")
			resp, err := app.Test(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != tc.wantStatus {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tc.wantStatus)
			}
			body := decodeAssignmentAPIResponse(t, readResponseBody(t, resp))
			errObj := body["error"].(map[string]any)
			if body["success"] != false || errObj["code"] != tc.wantCode {
				t.Fatalf("body = %#v", body)
			}
		})
	}
}

func TestAdminLineNumberAssignmentHandlerBatchInternalErrorIncludesPartialResults(t *testing.T) {
	flow := &assignmentHandlerFlowStub{
		assignFn: func(context.Context, *dto.AdminLineNumberAssignmentRequest) (*dto.AdminLineNumberAssignmentBatchResponse, error) {
			return &dto.AdminLineNumberAssignmentBatchResponse{
					Results: []dto.AdminLineNumberAssignmentResult{
						{CustomerID: 1, LineNumberID: 10, Status: dto.LineNumberAssignmentStatusAssigned},
						{CustomerID: 2, LineNumberID: 11, Status: dto.LineNumberAssignmentStatusInternalError},
					},
				},
				businessflow.NewBusinessError(
					"LINE_NUMBER_ASSIGNMENT_FAILED",
					"batch failed",
					errors.New("insert failed"),
				)
		},
	}
	app := fiber.New()
	handler := NewAdminLineNumberAssignmentHandler(flow)
	app.Post("/api/v1/admin/line-number-assignments", handler.Assign)
	req := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/admin/line-number-assignments",
		strings.NewReader(`{"items":[{"customer_id":1,"line_number_id":10},{"customer_id":2,"line_number_id":11}]}`),
	)
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", resp.StatusCode)
	}
	body := decodeAssignmentAPIResponse(t, readResponseBody(t, resp))
	errObj := body["error"].(map[string]any)
	details := errObj["details"].(map[string]any)
	results := details["results"].([]any)
	if len(results) != 2 {
		t.Fatalf("partial results = %#v", results)
	}
	second := results[1].(map[string]any)
	if second["status"] != dto.LineNumberAssignmentStatusInternalError {
		t.Fatalf("second partial result = %#v", second)
	}
}

func TestAdminLineNumberAssignmentHandlerClearForCustomer(t *testing.T) {
	for _, tc := range []struct {
		name    string
		removed int64
	}{
		{name: "none removed", removed: 0},
		{name: "multiple removed", removed: 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var captured uint
			flow := &assignmentHandlerFlowStub{
				clearFn: func(_ context.Context, customerID uint) (*dto.AdminClearLineNumberAssignmentsResponse, error) {
					captured = customerID
					return &dto.AdminClearLineNumberAssignmentsResponse{
						Message:    "cleared",
						CustomerID: customerID,
						Removed:    tc.removed,
					}, nil
				},
			}
			app := fiber.New()
			handler := NewAdminLineNumberAssignmentHandler(flow)
			app.Delete("/api/v1/admin/line-number-assignments/:customer_id", handler.ClearForCustomer)
			req := httptest.NewRequest(http.MethodDelete, "/api/v1/admin/line-number-assignments/42", nil)
			resp, err := app.Test(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want 200", resp.StatusCode)
			}
			if captured != 42 {
				t.Fatalf("captured customer = %d, want 42", captured)
			}
			body := decodeAssignmentAPIResponse(t, readResponseBody(t, resp))
			data := body["data"].(map[string]any)
			if data["customer_id"].(float64) != 42 || data["removed"].(float64) != float64(tc.removed) {
				t.Fatalf("data = %#v", data)
			}
		})
	}
}

func TestAdminLineNumberAssignmentHandlerClearForCustomerErrors(t *testing.T) {
	for _, tc := range []struct {
		name       string
		path       string
		flowErr    error
		wantStatus int
		wantCode   string
	}{
		{name: "zero id", path: "/api/v1/admin/line-number-assignments/0", wantStatus: http.StatusBadRequest, wantCode: "VALIDATION_ERROR"},
		{name: "invalid id", path: "/api/v1/admin/line-number-assignments/abc", wantStatus: http.StatusBadRequest, wantCode: "VALIDATION_ERROR"},
		{
			name:       "customer missing",
			path:       "/api/v1/admin/line-number-assignments/42",
			flowErr:    businessflow.NewBusinessError("CUSTOMER_NOT_FOUND", "Customer not found", businessflow.ErrCustomerNotFound),
			wantStatus: http.StatusNotFound,
			wantCode:   "CUSTOMER_NOT_FOUND",
		},
		{
			name:       "storage failure",
			path:       "/api/v1/admin/line-number-assignments/42",
			flowErr:    businessflow.NewBusinessError("LINE_NUMBER_ASSIGNMENT_CLEAR_FAILED", "clear failed", errors.New("db down")),
			wantStatus: http.StatusInternalServerError,
			wantCode:   "LINE_NUMBER_ASSIGNMENT_CLEAR_FAILED",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flow := &assignmentHandlerFlowStub{
				clearFn: func(context.Context, uint) (*dto.AdminClearLineNumberAssignmentsResponse, error) {
					if tc.flowErr == nil {
						t.Fatal("flow must not be called")
					}
					return nil, tc.flowErr
				},
			}
			app := fiber.New()
			handler := NewAdminLineNumberAssignmentHandler(flow)
			app.Delete("/api/v1/admin/line-number-assignments/:customer_id", handler.ClearForCustomer)
			req := httptest.NewRequest(http.MethodDelete, tc.path, nil)
			resp, err := app.Test(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != tc.wantStatus {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tc.wantStatus)
			}
			body := decodeAssignmentAPIResponse(t, readResponseBody(t, resp))
			errObj := body["error"].(map[string]any)
			if errObj["code"] != tc.wantCode {
				t.Fatalf("body = %#v", body)
			}
		})
	}
}
