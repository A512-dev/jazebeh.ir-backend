package businessflow

import (
	"context"
	"errors"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
)

type performanceRepoStub struct {
	query repository.CampaignTagPerformanceQuery
}

func (s *performanceRepoStub) ListCampaignTagPerformance(_ context.Context, q repository.CampaignTagPerformanceQuery) ([]*models.CampaignTagPerformanceRow, int64, error) {
	s.query = q
	rate := 0.1
	return []*models.CampaignTagPerformanceRow{{TagID: 42, CampaignCTR: &rate}}, 1, nil
}

func (s *performanceRepoStub) SummarizeCampaignSelection(context.Context, uint, uint) ([]uint, *models.CampaignSelectedTagSummary, error) {
	return []uint{42}, &models.CampaignSelectedTagSummary{SelectedTagCount: 1}, nil
}

func TestCampaignTagPerformanceSmartTargeting(t *testing.T) {
	bundleID := uint(7)
	method := models.CampaignAudienceTargetingSmart
	campaign := &models.Campaign{ID: 77, CustomerID: 5, BundleID: &bundleID, Phase: models.CampaignPhaseExecution}
	campaign.Spec.AudienceTargetingMethod = &method
	repo := &performanceRepoStub{}
	flow := &SmartTargetingFlowImpl{campaignRepo: &smartTargetingCampaignRepoStub{campaign: campaign}, performanceRepo: repo}
	req := &dto.CampaignTagPerformanceRequest{CustomerID: 5, CampaignUUID: smartTargetingTestCampaignUUID, Page: 1, PageSize: 20}
	result, err := flow.ListCampaignTagPerformance(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	if repo.query.PhaseType != models.CampaignPhaseExecution || result.Items[0].CampaignCTR == nil || *result.Items[0].CampaignCTR != 0.1 {
		t.Fatalf("unexpected result: %#v, query: %#v", result, repo.query)
	}
	method = models.CampaignAudienceTargetingStandard
	_, err = flow.ListCampaignTagPerformance(t.Context(), req)
	if !errors.Is(err, ErrCampaignAudienceTargetingMethodInvalid) {
		t.Fatalf("expected targeting error, got %v", err)
	}
}
