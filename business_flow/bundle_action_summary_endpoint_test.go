package businessflow

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
)

type actionSummaryEndpointRepo struct {
	repository.BundleActionRepository
	summary *models.BundleActionSummary
}

func (r *actionSummaryEndpointRepo) Summary(context.Context, uint) (*models.BundleActionSummary, error) {
	return r.summary, nil
}

type actionSummaryEndpointBundleRepo struct {
	repository.BundleRepository
	customerID uint
}

func (r actionSummaryEndpointBundleRepo) ByID(context.Context, uint) (*models.Bundle, error) {
	return &models.Bundle{CustomerID: r.customerID}, nil
}
func TestActionSummaryIncludesWholeBundleDeliveryCount(t *testing.T) {
	id := uint(7)
	repo := &actionSummaryEndpointRepo{summary: &models.BundleActionSummary{BundleID: 7, ActionCount: 10, EligibleDeliveredCount: 100}}
	campaigns := bundleReportingCampaignRepo{rows: []*models.Campaign{{BundleID: &id, Statistics: json.RawMessage(`{"aggregatedTotalSent":900}`)}, {BundleID: &id, Statistics: json.RawMessage(`{"totalSent":100}`)}}}
	flow := &BundleActionFlowImpl{actionRepository: repo, bundleRepository: actionSummaryEndpointBundleRepo{customerID: 1}, campaignRepository: campaigns}
	got, err := flow.Summary(context.Background(), 1, 7)
	if err != nil {
		t.Fatal(err)
	}
	if got.ActionCount != 10 || got.EligibleDeliveredCount != 100 || got.BundleDeliveredAudienceCount != 1000 {
		t.Fatalf("summary=%+v", got)
	}
	if _, err = flow.Summary(context.Background(), 2, 7); !errors.Is(err, ErrBundleAccessDenied) {
		t.Fatalf("unauthorized err=%v", err)
	}
	failure := errors.New("campaign read failed")
	flow.campaignRepository = bundleReportingCampaignRepo{err: failure}
	if _, err = flow.Summary(context.Background(), 1, 7); !errors.Is(err, failure) {
		t.Fatalf("error=%v", err)
	}
	flow.campaignRepository = bundleReportingCampaignRepo{}
	got, err = flow.Summary(context.Background(), 1, 7)
	if err != nil || got.BundleDeliveredAudienceCount != 0 {
		t.Fatalf("empty=%+v err=%v", got, err)
	}
}
