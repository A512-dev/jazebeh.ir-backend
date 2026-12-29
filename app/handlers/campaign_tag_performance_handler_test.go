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

type campaignTagPerformanceHandlerFlow struct {
	businessflow.SmartTargetingFlow
	request *dto.CampaignTagPerformanceRequest
}

func (f *campaignTagPerformanceHandlerFlow) ListCampaignTagPerformance(_ context.Context, req *dto.CampaignTagPerformanceRequest) (*dto.CampaignTagPerformanceResponse, error) {
	f.request = req
	return &dto.CampaignTagPerformanceResponse{Items: []dto.CampaignTagPerformanceItem{}}, nil
}

func TestCampaignTagPerformanceHandler(t *testing.T) {
	flow := &campaignTagPerformanceHandlerFlow{}
	handler := &CampaignHandler{smartTargetingFlow: flow}
	app := fiber.New()
	app.Get("/campaigns/:uuid/smart-targeting/tag-performance", func(c fiber.Ctx) error {
		c.Locals("customer_id", uint(5))
		return handler.GetCampaignTagPerformance(c)
	})
	response, err := app.Test(httptest.NewRequest(http.MethodGet, "/campaigns/test/smart-targeting/tag-performance?page=2&page_size=5&min_campaign_ctr=0.1&sort_by=campaign_ctr", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != 200 || flow.request == nil || flow.request.Page != 2 || flow.request.PageSize != 5 || flow.request.MinCampaignCTR == nil || *flow.request.MinCampaignCTR != 0.1 {
		t.Fatalf("status %d, request %#v", response.StatusCode, flow.request)
	}
	response, err = app.Test(httptest.NewRequest(http.MethodGet, "/campaigns/test/smart-targeting/tag-performance?page_size=101", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != 400 {
		t.Fatalf("invalid page size returned %d", response.StatusCode)
	}
}
