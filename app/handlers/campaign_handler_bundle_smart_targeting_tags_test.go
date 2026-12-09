package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	businessflow "github.com/amirphl/Yamata-no-Orochi/business_flow"
	"github.com/gofiber/fiber/v3"
)

const bundleTagsTestCampaignUUID = "4a54766e-4330-4cff-8658-bcd3c742b469"

type bundleTagsHandlerFlow struct {
	businessflow.SmartTargetingFlow
	called bool
	req    *dto.ListSmartTargetingTagsRequest
	res    *dto.ListSmartTargetingTagsResponse
	err    error
}

func (f *bundleTagsHandlerFlow) ListBundleTags(
	_ context.Context,
	req *dto.ListSmartTargetingTagsRequest,
) (*dto.ListSmartTargetingTagsResponse, error) {
	f.called, f.req = true, req
	if f.err != nil {
		return nil, f.err
	}
	if f.res != nil {
		return f.res, nil
	}
	return &dto.ListSmartTargetingTagsResponse{SelectedTagIDs: []uint{}}, nil
}

func newBundleTagsTestApp(flow businessflow.SmartTargetingFlow, customerID uint) *fiber.App {
	handler := &CampaignHandler{smartTargetingFlow: flow}
	app := fiber.New()
	app.Get("/bundles/:id/smart-targeting/tags", func(c fiber.Ctx) error {
		if customerID != 0 {
			c.Locals("customer_id", customerID)
		}
		return handler.ListBundleSmartTargetingTags(c)
	})
	return app
}

func serveBundleTags(t *testing.T, app *fiber.App, target string) (int, map[string]any) {
	t.Helper()
	response, err := app.Test(httptest.NewRequest(http.MethodGet, target, nil))
	if err != nil {
		t.Fatalf("request %s: %v", target, err)
	}
	defer func() { _ = response.Body.Close() }()
	var body map[string]any
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		t.Fatalf("decode %s response: %v", target, err)
	}
	return response.StatusCode, body
}

func TestListBundleSmartTargetingTagsForwardsCampaignSelectionQuery(t *testing.T) {
	flow := &bundleTagsHandlerFlow{res: &dto.ListSmartTargetingTagsResponse{
		Items:          []dto.SmartTargetingTagItem{},
		SelectedTagIDs: []uint{9, 2},
	}}
	app := newBundleTagsTestApp(flow, 44)

	status, body := serveBundleTags(
		t,
		app,
		"/bundles/7/smart-targeting/tags?selected_campaign_uuid="+bundleTagsTestCampaignUUID+
			"&used_in_campaign=true&search=promo&capacity=10&sort_by=tag_capacity&sort_direction=desc&page=2&page_size=5",
	)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want %d (body %v)", status, http.StatusOK, body)
	}
	if !flow.called || flow.req == nil {
		t.Fatal("tag list flow was not called")
	}
	req := flow.req
	if req.CustomerID != 44 || req.BundleID != 7 {
		t.Fatalf("request scope = (customer %d, bundle %d), want (44, 7)", req.CustomerID, req.BundleID)
	}
	if req.SelectedCampaignUUID != bundleTagsTestCampaignUUID || !req.UsedInCampaignOnly {
		t.Fatalf("campaign context = (%q, %t), want (%q, true)",
			req.SelectedCampaignUUID, req.UsedInCampaignOnly, bundleTagsTestCampaignUUID)
	}
	if req.Capacity == nil || *req.Capacity != 10 {
		t.Fatalf("capacity = %v, want 10", req.Capacity)
	}
	if req.Search != "promo" || req.SortBy != "tag_capacity" || req.SortDirection != "desc" ||
		req.Page != 2 || req.PageSize != 5 {
		t.Fatalf("remaining filters were not forwarded: %#v", req)
	}
}

func TestListBundleSmartTargetingTagsDefaultsWithoutCampaignQuery(t *testing.T) {
	flow := &bundleTagsHandlerFlow{}
	app := newBundleTagsTestApp(flow, 44)

	status, body := serveBundleTags(t, app, "/bundles/7/smart-targeting/tags")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want %d (body %v)", status, http.StatusOK, body)
	}
	if flow.req == nil {
		t.Fatal("tag list flow was not called")
	}
	if flow.req.SelectedCampaignUUID != "" || flow.req.UsedInCampaignOnly {
		t.Fatalf("campaign context = (%q, %t), want empty and false",
			flow.req.SelectedCampaignUUID, flow.req.UsedInCampaignOnly)
	}
	if flow.req.Page != 1 || flow.req.PageSize != 20 {
		t.Fatalf("pagination = (%d, %d), want (1, 20)", flow.req.Page, flow.req.PageSize)
	}
}

func TestListBundleSmartTargetingTagsRejectsInvalidQuery(t *testing.T) {
	tests := []struct {
		name, target string
		status       int
		code         string
	}{
		{name: "non boolean used_in_campaign", target: "/bundles/7/smart-targeting/tags?used_in_campaign=maybe", status: http.StatusBadRequest, code: "INVALID_USED_IN_CAMPAIGN"},
		{name: "numeric used_in_campaign", target: "/bundles/7/smart-targeting/tags?used_in_campaign=1", status: http.StatusBadRequest, code: "INVALID_USED_IN_CAMPAIGN"},
		{name: "invalid bundle ID", target: "/bundles/zero/smart-targeting/tags", status: http.StatusBadRequest, code: "INVALID_BUNDLE_ID"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			flow := &bundleTagsHandlerFlow{}
			app := newBundleTagsTestApp(flow, 44)
			status, body := serveBundleTags(t, app, tt.target)
			if status != tt.status {
				t.Fatalf("status = %d, want %d (body %v)", status, tt.status, body)
			}
			errorDetail, ok := body["error"].(map[string]any)
			if !ok || errorDetail["code"] != tt.code {
				t.Fatalf("error = %v, want code %q", body["error"], tt.code)
			}
			if flow.called {
				t.Fatal("tag list flow ran for a rejected request")
			}
		})
	}
}

func TestListBundleSmartTargetingTagsMapsFlowErrors(t *testing.T) {
	tests := []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{
			name: "campaign context missing",
			err: businessflow.NewBusinessError(
				"MISSING_SELECTED_CAMPAIGN_UUID",
				"selected_campaign_uuid is required when used_in_campaign is true",
				businessflow.ErrSelectedCampaignUUIDRequired,
			),
			status: http.StatusBadRequest,
			code:   "MISSING_SELECTED_CAMPAIGN_UUID",
		},
		{
			name: "campaign from another bundle",
			err: businessflow.NewBusinessError(
				"CAMPAIGN_BUNDLE_MISMATCH",
				"Campaign does not belong to the requested bundle",
				businessflow.ErrCampaignBundleMismatch,
			),
			status: http.StatusBadRequest,
			code:   "CAMPAIGN_BUNDLE_MISMATCH",
		},
		{
			name:   "malformed campaign UUID",
			err:    businessflow.ErrCampaignUUIDInvalid,
			status: http.StatusBadRequest,
			code:   "INVALID_CAMPAIGN_UUID",
		},
		{
			name:   "campaign from another customer",
			err:    businessflow.NewBusinessError("CAMPAIGN_ACCESS_DENIED", "denied", businessflow.ErrCampaignAccessDenied),
			status: http.StatusForbidden,
			code:   "CAMPAIGN_ACCESS_DENIED",
		},
		{
			name:   "unknown campaign",
			err:    businessflow.NewBusinessError("CAMPAIGN_NOT_FOUND", "missing", businessflow.ErrCampaignNotFound),
			status: http.StatusNotFound,
			code:   "CAMPAIGN_NOT_FOUND",
		},
		{
			name:   "unknown bundle",
			err:    businessflow.ErrBundleNotFound,
			status: http.StatusNotFound,
			code:   "BUNDLE_NOT_FOUND",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			flow := &bundleTagsHandlerFlow{err: tt.err}
			app := newBundleTagsTestApp(flow, 44)
			status, body := serveBundleTags(
				t,
				app,
				"/bundles/7/smart-targeting/tags?selected_campaign_uuid="+bundleTagsTestCampaignUUID+"&used_in_campaign=true",
			)
			if status != tt.status {
				t.Fatalf("status = %d, want %d (body %v)", status, tt.status, body)
			}
			if !flow.called {
				t.Fatal("tag list flow was not called")
			}
			errorDetail, ok := body["error"].(map[string]any)
			if !ok || errorDetail["code"] != tt.code {
				t.Fatalf("error = %v, want code %q", body["error"], tt.code)
			}
		})
	}
}

func TestListBundleSmartTargetingTagsRequiresCustomer(t *testing.T) {
	flow := &bundleTagsHandlerFlow{}
	app := newBundleTagsTestApp(flow, 0)

	status, body := serveBundleTags(t, app, "/bundles/7/smart-targeting/tags")
	if status != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d (body %v)", status, http.StatusUnauthorized, body)
	}
	if errorDetail, ok := body["error"].(map[string]any); !ok || errorDetail["code"] != "MISSING_CUSTOMER_ID" {
		t.Fatalf("error = %v, want MISSING_CUSTOMER_ID", body["error"])
	}
	if flow.called {
		t.Fatal("tag list flow ran without an authenticated customer")
	}
}
