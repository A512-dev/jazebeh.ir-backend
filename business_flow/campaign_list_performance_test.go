package businessflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
)

type listPerformanceCustomerRepo struct{ repository.CustomerRepository }

func (listPerformanceCustomerRepo) ByID(context.Context, uint) (*models.Customer, error) {
	active := true
	return &models.Customer{ID: 1, IsActive: &active}, nil
}

type listPerformanceCampaignRepo struct {
	repository.CampaignRepository
	rows []*models.Campaign
}

func (r *listPerformanceCampaignRepo) Count(context.Context, models.CampaignFilter) (int64, error) {
	return int64(len(r.rows)), nil
}
func (r *listPerformanceCampaignRepo) ByFilterForDisplay(context.Context, models.CampaignFilter, string, int, int) ([]*models.Campaign, error) {
	return r.rows, nil
}

type listPerformanceTransactionRepo struct {
	repository.TransactionRepository
	calls int
	rows  []*models.Transaction
	err   error
}

func (r *listPerformanceTransactionRepo) LatestCampaignFinalizations(_ context.Context, ids []uint) ([]*models.Transaction, error) {
	r.calls++
	return r.rows, r.err
}

type listPerformanceBaseRepo struct {
	repository.PlatformBasePriceRepository
	missing bool
	calls   int
	err     error
}

func (r *listPerformanceBaseRepo) LatestByPlatform(context.Context, string) (*models.PlatformBasePrice, error) {
	r.calls++
	if r.missing {
		return nil, r.err
	}
	return &models.PlatformBasePrice{Price: 200}, r.err
}

type listPerformanceLineRepo struct {
	repository.LineNumberRepository
	calls   int
	missing bool
	err     error
}

func (r *listPerformanceLineRepo) ByValue(context.Context, string) (*models.LineNumber, error) {
	r.calls++
	if r.missing {
		return nil, r.err
	}
	return &models.LineNumber{PriceFactor: 2}, r.err
}

func (r *listPerformanceLineRepo) ByValueForCustomer(ctx context.Context, _ uint, value string) (*models.LineNumber, error) {
	return r.ByValue(ctx, value)
}

type listPerformanceSegmentRepo struct {
	repository.SegmentPriceFactorRepository
	calls int
	keys  [][]string
	err   error
}

func (r *listPerformanceSegmentRepo) LatestByLevel3sForPlatform(_ context.Context, levels []string, _ string) (map[string]float64, error) {
	r.calls++
	r.keys = append(r.keys, append([]string(nil), levels...))
	values := make(map[string]float64)
	for _, level := range levels {
		if level != "missing" {
			values[level] = 3
		}
	}
	return values, r.err
}

type listPerformanceSettingsRepo struct {
	repository.PlatformSettingsRepository
	calls   int
	missing bool
	err     error
}

func (r *listPerformanceSettingsRepo) ByID(context.Context, uint) (*models.PlatformSettings, error) {
	r.calls++
	if r.missing {
		return nil, r.err
	}
	name := "settings"
	return &models.PlatformSettings{Name: &name}, r.err
}

func newListPerformanceFlow(size int) (*CampaignFlowImpl, *listPerformanceTransactionRepo, *listPerformanceBaseRepo, *listPerformanceLineRepo, *listPerformanceSegmentRepo, *listPerformanceSettingsRepo) {
	line := "3000"
	settings := uint(1)
	rows := make([]*models.Campaign, size)
	for i := range rows {
		rows[i] = &models.Campaign{ID: uint(i + 1), CustomerID: 1, ClickCount: 7,
			Spec: models.CampaignSpec{Platform: models.CampaignPlatformSMS, LineNumber: &line, Level3s: []string{"one", "missing"}, PlatformSettingsID: &settings}}
	}
	tx := &listPerformanceTransactionRepo{}
	base := &listPerformanceBaseRepo{}
	lines := &listPerformanceLineRepo{}
	segments := &listPerformanceSegmentRepo{}
	settingsRepo := &listPerformanceSettingsRepo{}
	flow := &CampaignFlowImpl{customerRepo: listPerformanceCustomerRepo{}, campaignRepo: &listPerformanceCampaignRepo{rows: rows},
		transactionRepo: tx, platformBaseRepo: base, lineNumberRepo: lines, segmentPriceRepo: segments, platformSettingsRepo: settingsRepo}
	return flow, tx, base, lines, segments, settingsRepo
}

func TestListCampaignsReusesPageLookupsAndFrozenPrices(t *testing.T) {
	flow, tx, base, lines, segments, settings := newListPerformanceFlow(100)
	tx.rows = []*models.Transaction{{Metadata: json.RawMessage(`{"campaign_id":1,"base_price":100,"line_number_price_factor":1.5,"segment_price_factor":2.5}`)}}
	for request := 1; request <= 2; request++ {
		response, err := flow.ListCampaigns(context.Background(), &dto.ListCampaignsRequest{CustomerID: 1, Limit: 100}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(response.Items) != 100 || response.Pagination.Total != 100 {
			t.Fatalf("unexpected page: %#v", response.Pagination)
		}
		frozen, fallback := response.Items[0], response.Items[1]
		if *frozen.PlatformBasePrice != 100 || *frozen.LinePriceFactor != 1.5 || *frozen.SegmentPriceFactor != 2.5 {
			t.Fatalf("frozen prices changed: %#v", frozen)
		}
		if *fallback.PlatformBasePrice != 200 || *fallback.LinePriceFactor != 2 || *fallback.SegmentPriceFactor != 3 || *fallback.TotalClicks != 7 {
			t.Fatalf("wrong fallback response: %#v", fallback)
		}
		if tx.calls != request || base.calls != request || lines.calls != request || segments.calls != request || settings.calls != request {
			t.Fatalf("request %d calls: metadata=%d base=%d line=%d segment=%d settings=%d; want one each per request", request, tx.calls, base.calls, lines.calls, segments.calls, settings.calls)
		}
	}
}

func TestListCampaignsCachesMissingMetadataAndDisplayRecords(t *testing.T) {
	flow, tx, base, lines, segments, settings := newListPerformanceFlow(10)
	base.missing = true
	lines.missing, settings.missing = true, true
	// Malformed metadata must fall back without another transaction query.
	tx.rows = []*models.Transaction{{Metadata: json.RawMessage(`invalid`)}}
	response, err := flow.ListCampaigns(context.Background(), &dto.ListCampaignsRequest{CustomerID: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range response.Items {
		if item.PlatformBasePrice != nil || item.LinePriceFactor != nil || item.PlatformSettingsName != nil {
			t.Fatalf("missing records became values: %#v", item)
		}
	}
	if tx.calls != 1 || base.calls != 1 || lines.calls != 1 || settings.calls != 1 || segments.calls != 1 {
		t.Fatalf("missing results were not cached")
	}
}

func TestListCampaignsPropagatesEnrichmentErrors(t *testing.T) {
	for _, stage := range []string{"metadata", "base", "line", "segment", "settings"} {
		t.Run(stage, func(t *testing.T) {
			flow, tx, base, lines, segments, settings := newListPerformanceFlow(2)
			failure := fmt.Errorf("%s unavailable", stage)
			switch stage {
			case "metadata":
				tx.err = failure
			case "base":
				base.err = failure
			case "line":
				lines.err = failure
			case "segment":
				segments.err = failure
			case "settings":
				settings.err = failure
			}
			response, err := flow.ListCampaigns(context.Background(), &dto.ListCampaignsRequest{CustomerID: 1}, nil)
			if response != nil || !errors.Is(err, failure) {
				t.Fatalf("response=%v error=%v, want underlying failure", response, err)
			}
		})
	}
}

func TestCampaignDisplaySegmentCacheLoadsOnlyMissingLevelsPerPlatform(t *testing.T) {
	flow, _, _, _, segments, _ := newListPerformanceFlow(0)
	ctx := withCampaignDisplayLookupCache(context.Background())
	for _, input := range []struct {
		platform string
		levels   []string
	}{
		{"sms", []string{"one", "missing", "one"}},
		{"sms", []string{"missing", "one", "two"}},
		{"sms", []string{"two", "one"}},
		{"bale", []string{"one"}},
	} {
		if _, err := flow.campaignDisplaySegmentFactors(ctx, input.levels, input.platform); err != nil {
			t.Fatal(err)
		}
	}
	if segments.calls != 3 || len(segments.keys[0]) != 2 || len(segments.keys[1]) != 1 || segments.keys[1][0] != "two" {
		t.Fatalf("segment lookups = %#v", segments.keys)
	}
}

func TestCampaignFinalizationMetadataOutsidePageUsesSameRepositoryLookup(t *testing.T) {
	flow, tx, _, _, _, _ := newListPerformanceFlow(0)
	tx.rows = []*models.Transaction{{Metadata: json.RawMessage(`{"campaign_id":1,"base_price":100,"line_number_price_factor":1.5,"segment_price_factor":2.5}`)}}
	price, err := flow.readPlatformBasePriceFromMetadata(context.Background(), 1)
	if err != nil || price == nil || *price != 100 {
		t.Fatalf("price=%v err=%v", price, err)
	}
	line, err := flow.readLinePriceFromMetadata(context.Background(), 1)
	if err != nil || line == nil || *line != 1.5 {
		t.Fatalf("line=%v err=%v", line, err)
	}
	segment, err := flow.readSegmentPriceFromMetadata(context.Background(), 1)
	if err != nil || segment == nil || *segment != 2.5 {
		t.Fatalf("segment=%v err=%v", segment, err)
	}
	if tx.calls != 3 {
		t.Fatalf("metadata calls=%d", tx.calls)
	}
}
