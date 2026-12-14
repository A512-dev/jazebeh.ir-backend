package handlers

import (
	"context"
	"net/http/httptest"
	"testing"

	businessflow "github.com/amirphl/Yamata-no-Orochi/business_flow"
	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
)

type adminResourceFlow struct {
	businessflow.AdminCampaignFlow
	campaign *businessflow.AdminCampaignReadContext
	err      error
}

func (f *adminResourceFlow) ResolveCampaignForAdminRead(context.Context, uint) (*businessflow.AdminCampaignReadContext, error) {
	return f.campaign, f.err
}

func TestAdminCampaignResourceResolvesTrustedOwnerAndParameters(t *testing.T) {
	bundle := uint(8)
	campaignUUID := uuid.MustParse("4a54766e-4330-4cff-8658-bcd3c742b469")
	flow := &adminResourceFlow{campaign: &businessflow.AdminCampaignReadContext{CampaignUUID: campaignUUID.String(), CustomerID: 19, BundleID: &bundle}}
	h := &CampaignAdminHandler{campaignFlow: flow}
	app := fiber.New()
	called := false
	app.Get("/admin/campaigns/:id/smart-targeting/tags", func(c fiber.Ctx) error {
		return h.ReadCampaignResource(c, "tags", func(c fiber.Ctx) error {
			called = true
			if c.Params("id") != "8" || c.Params("uuid") != campaignUUID.String() || c.Locals("customer_id") != uint(19) {
				t.Errorf("incorrect resolved context: id=%s uuid=%s customer=%v", c.Params("id"), c.Params("uuid"), c.Locals("customer_id"))
			}
			return c.SendStatus(204)
		})
	})
	for _, tc := range []struct {
		path     string
		status   int
		wantCall bool
	}{
		{"/admin/campaigns/4/smart-targeting/tags?selected_campaign_uuid=" + campaignUUID.String(), 204, true},
		{"/admin/campaigns/4/smart-targeting/tags?selected_campaign_uuid=wrong", 400, false},
		{"/admin/campaigns/no/smart-targeting/tags", 400, false},
	} {
		called = false
		resp, err := app.Test(httptest.NewRequest("GET", tc.path, nil))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != tc.status || called != tc.wantCall {
			t.Errorf("%s: status %d called %v", tc.path, resp.StatusCode, called)
		}
	}
}
