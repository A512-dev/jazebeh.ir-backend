package businessflow

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
)

func TestAggregateBundleStatisticsSumsCampaignClicks(t *testing.T) {
	bundleID := uint(1)
	otherID := uint(2)
	flow := &BundleFlowImpl{}
	got, err := flow.aggregateBundleStatistics(context.Background(), []*models.Campaign{
		{BundleID: &bundleID, ClickCount: 3},
		{BundleID: &bundleID, ClickCount: 5},
		{BundleID: &otherID, ClickCount: 7},
		{ClickCount: 100},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got[bundleID].aggregatedTotalClicks != 8 || got[otherID].aggregatedTotalClicks != 7 {
		t.Fatalf("unexpected bundle click totals: %+v", got)
	}
}

func TestBundleTotalSentSupportsStringsAndLegacyFallback(t *testing.T) {
	for _, tc := range []struct {
		name, raw string
		want      uint64
	}{
		{"number", `{"aggregatedTotalSent":100}`, 100},
		{"numeric string", `{"aggregatedTotalSent":" 100 "}`, 100},
		{"legacy number", `{"totalSent":75}`, 75},
		{"legacy string", `{"totalSent":"75"}`, 75},
		{"current takes precedence", `{"aggregatedTotalSent":"100","totalSent":75}`, 100},
		{"explicit zero", `{"aggregatedTotalSent":0,"totalSent":75}`, 0},
		{"explicit string zero", `{"aggregatedTotalSent":"0","totalSent":75}`, 0},
		{"null current", `{"aggregatedTotalSent":null,"totalSent":75}`, 75},
		{"blank current", `{"aggregatedTotalSent":" ","totalSent":"75"}`, 75},
		{"fractional number unchanged", `{"aggregatedTotalSent":1.9}`, 1},
		{"fractional string", `{"aggregatedTotalSent":"1.9"}`, 1},
		{"missing", `{}`, 0},
		{"unsupported", `{"aggregatedTotalSent":true,"totalSent":75}`, 0},
		{"invalid string", `{"aggregatedTotalSent":"invalid","totalSent":75}`, 0},
		{"negative", `{"aggregatedTotalSent":"-1"}`, 0},
		{"nonfinite", `{"aggregatedTotalSent":"NaN"}`, 0},
		{"infinite", `{"aggregatedTotalSent":"Inf"}`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := bundleTotalSent(unmarshalStatisticsMap(json.RawMessage(tc.raw)))
			if got != tc.want {
				t.Fatalf("sent=%d, want %d", got, tc.want)
			}
		})
	}
}

type bundleReportingCampaignRepo struct {
	repository.CampaignRepository
	rows []*models.Campaign
	err  error
}

func (r bundleReportingCampaignRepo) ByCustomerIDAndBundleIDs(context.Context, uint, []uint) ([]*models.Campaign, error) {
	return r.rows, r.err
}

type bundleReportingRepo struct {
	repository.BundleRepository
	rows []*models.Bundle
}

func (r bundleReportingRepo) Count(context.Context, models.BundleFilter) (int64, error) {
	return int64(len(r.rows)), nil
}
func (r bundleReportingRepo) ByFilter(context.Context, models.BundleFilter, string, int, int) ([]*models.Bundle, error) {
	return r.rows, nil
}

type bundleReportingCustomerRepo struct{ repository.CustomerRepository }

func (bundleReportingCustomerRepo) ByID(context.Context, uint) (*models.Customer, error) {
	active := true
	return &models.Customer{ID: 1, IsActive: &active}, nil
}

func TestListBundlesCalculatesPooledClickRateAcrossTargetingMethods(t *testing.T) {
	bundleID, zeroID, emptyID, noClicksID, highRateID := uint(1), uint(2), uint(3), uint(4), uint(5)
	standard, smart, excel := models.CampaignAudienceTargetingStandard, models.CampaignAudienceTargetingSmart, models.CampaignAudienceTargetingExcel
	bundles := make([]*models.Bundle, 5)
	for i := range bundles {
		bundles[i] = &models.Bundle{ID: uint(i + 1), CustomerID: 1, Statistics: json.RawMessage(`{"click_rate":0.9,"custom":"preserved"}`)}
	}
	flow := &BundleFlowImpl{
		customerRepo: bundleReportingCustomerRepo{},
		bundleRepo:   bundleReportingRepo{rows: bundles},
		campaignRepo: bundleReportingCampaignRepo{rows: []*models.Campaign{
			{BundleID: &bundleID, Spec: models.CampaignSpec{AudienceTargetingMethod: &standard}, ClickCount: 10, Statistics: json.RawMessage(`{"aggregatedTotalSent":100,"totalSent":999}`)},
			{BundleID: &bundleID, Spec: models.CampaignSpec{AudienceTargetingMethod: &smart}, ClickCount: 0, Statistics: json.RawMessage(`{"aggregatedTotalSent":"800"}`)},
			{BundleID: &bundleID, Spec: models.CampaignSpec{AudienceTargetingMethod: &excel}, ClickCount: 5, Statistics: json.RawMessage(`{"totalSent":"100"}`)},
			// Missing deliveries are zero and this campaign's clicks still contribute.
			{BundleID: &bundleID, ClickCount: 5},
			{BundleID: &zeroID, ClickCount: 8, Statistics: json.RawMessage(`{"aggregatedTotalSent":0,"totalSent":999}`)},
			{BundleID: &noClicksID, ClickCount: 0, Statistics: json.RawMessage(`{"totalSent":10}`)},
			{BundleID: &highRateID, ClickCount: 2, Statistics: json.RawMessage(`{"aggregatedTotalSent":1}`)},
		}},
	}
	response, err := flow.ListBundles(context.Background(), &dto.ListBundlesRequest{CustomerID: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(response.Items) != 5 {
		t.Fatalf("items=%d", len(response.Items))
	}
	for _, item := range response.Items {
		rate, present := item.Statistics["click_rate"]
		if !present {
			t.Fatalf("bundle %d has no click_rate", item.ID)
		}
		switch item.ID {
		case bundleID:
			if rate != 0.02 || item.Statistics["aggregatedTotalSent"] != uint64(1000) || item.Statistics["aggregatedTotalClicks"] != int64(20) {
				t.Fatalf("pooled statistics=%v", item.Statistics)
			}
		case zeroID, emptyID:
			if rate != nil {
				t.Fatalf("bundle %d rate=%v, want null", item.ID, rate)
			}
		case noClicksID:
			if rate != float64(0) {
				t.Fatalf("zero-click rate=%v", rate)
			}
		case highRateID:
			if rate != float64(2) {
				t.Fatalf("rate unexpectedly capped: %v", rate)
			}
		}
		if item.Statistics["custom"] != "preserved" {
			t.Fatal("unrelated statistics removed")
		}
	}
	encoded, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(encoded, []byte(`"click_rate":null`)) {
		t.Fatalf("zero-denominator rates must serialize as null: %s", encoded)
	}
	// The read response must not mutate persisted model statistics.
	if string(bundles[0].Statistics) != `{"click_rate":0.9,"custom":"preserved"}` {
		t.Fatal("persisted statistics changed")
	}
}

func TestListBundlesPropagatesCampaignStatisticsError(t *testing.T) {
	failure := errors.New("campaign lookup failed")
	flow := &BundleFlowImpl{
		customerRepo: bundleReportingCustomerRepo{},
		bundleRepo:   bundleReportingRepo{rows: []*models.Bundle{{ID: 1, CustomerID: 1}}},
		campaignRepo: bundleReportingCampaignRepo{err: failure},
	}
	response, err := flow.ListBundles(context.Background(), &dto.ListBundlesRequest{CustomerID: 1}, nil)
	if response != nil || !errors.Is(err, failure) {
		t.Fatalf("response=%v err=%v", response, err)
	}
}
