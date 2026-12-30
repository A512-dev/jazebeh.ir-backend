package businessflow

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
	"github.com/amirphl/Yamata-no-Orochi/utils"
)

type readyBatchCampaignRepo struct {
	repository.CampaignRepository
	rows []*models.Campaign
}

func (r readyBatchCampaignRepo) ByFilter(_ context.Context, f models.CampaignFilter, order string, limit, offset int) ([]*models.Campaign, error) {
	if f.Status == nil || *f.Status != models.CampaignStatusApproved || f.ScheduleAfter == nil || f.ScheduleBefore == nil || order != "created_at DESC" || limit != 0 || offset != 0 {
		return nil, fmt.Errorf("readiness filter changed")
	}
	return r.rows, nil
}

type readyBatchTagRepo struct {
	repository.CampaignSelectedTagRepository
	calls int
	rows  map[uint][]repository.SelectedTagAvailability
}

func (r *readyBatchTagRepo) ListSelectedWithAvailability(_ context.Context, ids []uint) (map[uint][]repository.SelectedTagAvailability, error) {
	r.calls++
	if len(ids) != 100 {
		return nil, fmt.Errorf("requested %d smart campaigns", len(ids))
	}
	return r.rows, nil
}

type readyBatchPriceRepo struct {
	repository.TransactionRepository
	calls int
	rows  map[uint]json.RawMessage
}

func (r *readyBatchPriceRepo) LatestCampaignReservationMetadata(_ context.Context, ids []uint) (map[uint]json.RawMessage, error) {
	r.calls++
	if len(ids) != 100 {
		return nil, fmt.Errorf("requested %d metadata records", len(ids))
	}
	return r.rows, nil
}

type readyBatchFallbackRepo struct {
	repository.PlatformBasePriceRepository
	calls int
}

func (r *readyBatchFallbackRepo) LatestByPlatform(context.Context, string) (*models.PlatformBasePrice, error) {
	r.calls++
	return &models.PlatformBasePrice{Price: 99}, nil
}

func TestBotReadyCampaignsBatchEnrichment(t *testing.T) {
	tags := &readyBatchTagRepo{rows: make(map[uint][]repository.SelectedTagAvailability)}
	prices := &readyBatchPriceRepo{rows: make(map[uint]json.RawMessage)}
	fallback := &readyBatchFallbackRepo{}
	rows := make([]*models.Campaign, 0, 100)
	for i := uint(100); i > 0; i-- {
		rows = append(rows, &models.Campaign{ID: i, BundleID: utils.ToPtr(uint(8)), Phase: models.CampaignPhaseExecution, Status: models.CampaignStatusApproved, Spec: models.CampaignSpec{AudienceTargetingMethod: utils.ToPtr(models.CampaignAudienceTargetingSmart)}})
		tags.rows[i] = []repository.SelectedTagAvailability{{CampaignSelectedTag: models.CampaignSelectedTag{CampaignID: i, BundleID: 8, TagID: 2, SelectionOrder: 0}, Available: true}, {CampaignSelectedTag: models.CampaignSelectedTag{CampaignID: i, BundleID: 8, TagID: 1, SelectionOrder: 1}, Available: true}}
		if i%2 == 0 {
			prices.rows[i] = json.RawMessage(`{"base_price":0}`)
		}
	}
	flow := &BotCampaignFlowImpl{campaignRepo: readyBatchCampaignRepo{rows: rows}, selectedTagRepo: tags, transactionRepo: prices, platformBaseRepo: fallback}
	resp, err := flow.ListReadyCampaigns(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Items) != 100 || tags.calls != 1 || prices.calls != 1 || fallback.calls != 1 {
		t.Fatalf("items=%d tag=%d price=%d fallback=%d", len(resp.Items), tags.calls, prices.calls, fallback.calls)
	}
	for i, item := range resp.Items {
		id := uint(100 - i)
		want := uint64(99)
		if id%2 == 0 {
			want = 0
		}
		if item.ID != id || len(item.SelectedTags) != 2 || item.SelectedTags[0] != "2" || item.SelectedTags[1] != "1" || item.PlatformBasePrice == nil || *item.PlatformBasePrice != want {
			t.Fatalf("unexpected item %d: %+v", i, item)
		}
	}
	tags.rows[100][0].Available = false
	if _, err := flow.ListReadyCampaigns(context.Background(), nil); err == nil {
		t.Fatal("unavailable tag accepted")
	}
}
