package businessflow

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
)

type summaryReadStub struct {
	repository.BundleActionRepository
	rows  []*models.BundleActionSummary
	err   error
	calls int
	ids   []uint
}

func (r *summaryReadStub) SummariesByBundleIDs(_ context.Context, ids []uint) ([]*models.BundleActionSummary, error) {
	r.calls++
	r.ids = ids
	return r.rows, r.err
}

type summaryBundleRepo struct {
	bundleReportingRepo
	detail *models.Bundle
}

func (r summaryBundleRepo) ByID(context.Context, uint) (*models.Bundle, error) { return r.detail, nil }

func TestBundleActionSummaryListAndDetail(t *testing.T) {
	zero := float64(0)
	now := time.Now().UTC()
	id1, id2 := uint(1), uint(2)
	action := &summaryReadStub{rows: []*models.BundleActionSummary{{BundleID: 2, HasActiveActionFiles: true, BundleAvgATR: &zero, EligibleDeliveredCount: 10, UpdatedAt: now}}}
	bundles := []*models.Bundle{{ID: 1, CustomerID: 1, Statistics: json.RawMessage(`{"action_summary":"stale","custom":true}`)}, {ID: 2, CustomerID: 1}}
	flow := &BundleFlowImpl{customerRepo: bundleReportingCustomerRepo{}, bundleRepo: summaryBundleRepo{bundleReportingRepo: bundleReportingRepo{rows: bundles}, detail: bundles[1]}, campaignRepo: bundleReportingCampaignRepo{rows: []*models.Campaign{{BundleID: &id1, Statistics: json.RawMessage(`{"aggregatedTotalSent":20}`)}, {BundleID: &id2, Statistics: json.RawMessage(`{"totalSent":100}`)}}}, actionRepo: action}
	res, err := flow.ListBundles(context.Background(), &dto.ListBundlesRequest{CustomerID: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if action.calls != 1 || len(action.ids) != 2 {
		t.Fatalf("calls=%d ids=%v", action.calls, action.ids)
	}
	missing := res.Items[0].Statistics["action_summary"].(dto.BundleListActionSummary)
	if missing.BundleDeliveredAudienceCount != 20 || missing.BundleID != 1 || missing.BundleAvgATR != nil || missing.UpdatedAt != nil || res.Items[0].Statistics["custom"] != true {
		t.Fatalf("missing summary: %+v", missing)
	}
	found := res.Items[1].Statistics["action_summary"].(dto.BundleListActionSummary)
	if found.BundleDeliveredAudienceCount != 100 || found.BundleAvgATR == nil || *found.BundleAvgATR != 0 || found.UpdatedAt == nil || found.EligibleDeliveredCount != 10 {
		t.Fatalf("found summary: %+v", found)
	}
	detail, err := flow.GetBundle(context.Background(), &dto.GetBundleRequest{CustomerID: 1, ID: 2}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Item.Statistics["action_summary"].(dto.BundleListActionSummary).BundleID != 2 || action.calls != 2 {
		t.Fatal("detail summary missing")
	}
	bundles[1].CustomerID = 2
	if _, err = flow.GetBundle(context.Background(), &dto.GetBundleRequest{CustomerID: 1, ID: 2}, nil); err == nil || action.calls != 2 {
		t.Fatal("unauthorized detail must not read summary")
	}
	if _, err := flow.GetBundleForAdmin(context.Background(), &dto.GetBundleRequest{CustomerID: 1, ID: 2}); !errors.Is(err, ErrBundleAccessDenied) {
		t.Fatalf("admin bundle ownership: %v", err)
	}
	flow.customerRepo = nil // Historical reads require only the trusted owner identity.
	if _, err := flow.GetBundleForAdmin(context.Background(), &dto.GetBundleRequest{CustomerID: 2, ID: 2}); err != nil {
		t.Fatal(err)
	}

}
func TestBundleActionSummaryEmptyAndFailure(t *testing.T) {
	failure := errors.New("summary read failed")
	action := &summaryReadStub{err: failure}
	flow := &BundleFlowImpl{customerRepo: bundleReportingCustomerRepo{}, bundleRepo: bundleReportingRepo{}, campaignRepo: bundleReportingCampaignRepo{}, actionRepo: action}
	if _, err := flow.ListBundles(context.Background(), &dto.ListBundlesRequest{CustomerID: 1}, nil); err != nil || action.calls != 0 {
		t.Fatalf("empty: %v calls=%d", err, action.calls)
	}
	flow.bundleRepo = bundleReportingRepo{rows: []*models.Bundle{{ID: 1, CustomerID: 1}}}
	if _, err := flow.ListBundles(context.Background(), &dto.ListBundlesRequest{CustomerID: 1}, nil); !errors.Is(err, failure) {
		t.Fatalf("error: %v", err)
	}
}
