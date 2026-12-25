package handlers

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	businessflow "github.com/amirphl/Yamata-no-Orochi/business_flow"
	"github.com/gofiber/fiber/v3"
)

type revisionHandlerFlowStub struct {
	businessflow.AdminLineNumberFlow
	missing bool
}

func (s *revisionHandlerFlowStub) ListRevisions(context.Context, string, *businessflow.ClientMetadata) ([]*dto.AdminLineNumberRevisionDTO, error) {
	if s.missing {
		return nil, businessflow.NewBusinessError("LINE_NUMBER_NOT_FOUND", "not found", businessflow.ErrLineNumberNotFound)
	}
	return []*dto.AdminLineNumberRevisionDTO{{Revision: 2}, {Revision: 1}}, nil
}

func TestLineNumberRevisionHandler(t *testing.T) {
	flow := &revisionHandlerFlowStub{}
	app := fiber.New()
	handler := NewLineNumberAdminHandler(flow)
	app.Get("/:uuid/revisions", handler.ListLineNumberRevisions)
	for _, tc := range []struct {
		path    string
		missing bool
		status  int
	}{
		{"/invalid/revisions", false, 400},
		{"/11111111-1111-1111-1111-111111111111/revisions", true, 404},
		{"/11111111-1111-1111-1111-111111111111/revisions", false, 200},
	} {
		flow.missing = tc.missing
		resp, err := app.Test(httptest.NewRequest("GET", tc.path, nil))
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != tc.status {
			t.Fatalf("%s: status=%d want=%d", tc.path, resp.StatusCode, tc.status)
		}
		if tc.status == 200 {
			var body struct {
				Data []dto.AdminLineNumberRevisionDTO `json:"data"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if len(body.Data) != 2 || body.Data[0].Revision != 2 || body.Data[1].Revision != 1 {
				t.Fatalf("order: %+v", body.Data)
			}
		}
		resp.Body.Close()
	}
}
