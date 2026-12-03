package businessflow

import (
	"encoding/json"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/models"
)

func TestCampaignCreditRefundBalances(t *testing.T) {
	balance := &models.BalanceSnapshot{FreeBalance: 25, CreditBalance: 10, SpentOnCampaign: 100}
	credit, spent, ok := campaignCreditRefundBalances(balance, 80)
	if !ok || credit != 90 || spent != 20 || balance.FreeBalance != 25 {
		t.Fatalf("refund balances: credit=%d spent=%d free=%d ok=%v", credit, spent, balance.FreeBalance, ok)
	}
	if _, _, ok := campaignCreditRefundBalances(balance, 101); ok {
		t.Fatal("refund larger than spent balance accepted")
	}
	balance.CreditBalance = ^uint64(0)
	if _, _, ok := campaignCreditRefundBalances(balance, 1); ok {
		t.Fatal("credit overflow accepted")
	}
}

func TestParseAggregatedTotalSent(t *testing.T) {
	tests := []struct {
		name  string
		stats json.RawMessage
		want  uint64
		ok    bool
	}{
		{name: "empty stats", stats: nil, want: 0, ok: false},
		{name: "missing key", stats: json.RawMessage(`{"aggregatedTotalRecords": 3}`), want: 0, ok: false},
		{name: "malformed json", stats: json.RawMessage(`{"aggregatedTotalSent":`), want: 0, ok: false},
		{name: "integer float", stats: json.RawMessage(`{"aggregatedTotalSent": 10}`), want: 10, ok: true},
		{name: "fractional float", stats: json.RawMessage(`{"aggregatedTotalSent": 10.7}`), want: 0, ok: false},
		{name: "negative", stats: json.RawMessage(`{"aggregatedTotalSent": -1}`), want: 0, ok: false},
		{name: "string value", stats: json.RawMessage(`{"aggregatedTotalSent": "10"}`), want: 0, ok: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := parseAggregatedTotalSent(tt.stats)
			if got != tt.want || ok != tt.ok {
				t.Fatalf("parseAggregatedTotalSent = (%d, %v), want (%d, %v)", got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestResolveCampaignCostPerMessage(t *testing.T) {
	tests := []struct {
		name     string
		meta     map[string]any
		platform string
		want     uint64
		ok       bool
	}{
		{
			name:     "missing base price fails closed",
			meta:     map[string]any{"page_price": uint64(200), "num_pages": uint64(2)},
			platform: models.CampaignPlatformSMS,
			want:     0,
			ok:       false,
		},
		{
			name:     "missing page price fails closed",
			meta:     map[string]any{"base_price": uint64(100), "num_pages": uint64(2)},
			platform: models.CampaignPlatformSMS,
			want:     0,
			ok:       false,
		},
		{
			name:     "missing num pages fails closed",
			meta:     map[string]any{"base_price": uint64(100), "page_price": uint64(200)},
			platform: models.CampaignPlatformSMS,
			want:     0,
			ok:       false,
		},
		{
			name: "complete SMS metadata",
			meta: map[string]any{
				"base_price":               uint64(100),
				"page_price":               uint64(200),
				"num_pages":                uint64(2),
				"line_number_price_factor": float64(1.5),
				"segment_price_factor":     float64(1.0),
			},
			platform: models.CampaignPlatformSMS,
			want:     500,
			ok:       true,
		},
		{
			name: "complete SMS metadata defaults factors",
			meta: map[string]any{
				"base_price": uint64(100),
				"page_price": uint64(200),
				"num_pages":  uint64(2),
			},
			platform: models.CampaignPlatformSMS,
			want:     400,
			ok:       true,
		},
		{
			name: "complete non-SMS metadata",
			meta: map[string]any{
				"base_price":           uint64(100),
				"page_price":           uint64(200),
				"num_pages":            uint64(1),
				"segment_price_factor": float64(1.0),
			},
			platform: models.CampaignPlatformBale,
			want:     300,
			ok:       true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := resolveCampaignCostPerMessage(tt.meta, tt.platform)
			if got != tt.want || ok != tt.ok {
				t.Fatalf("resolveCampaignCostPerMessage = (%d, %v), want (%d, %v)", got, ok, tt.want, tt.ok)
			}
		})
	}
}
