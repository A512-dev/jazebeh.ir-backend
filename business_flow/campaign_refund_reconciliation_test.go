package businessflow

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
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
			name: "recorded unit price takes precedence and retains integer precision",
			meta: map[string]any{"price_per_message": json.Number("9007199254740993"), "base_price": uint64(20)},
			want: 9007199254740993, ok: true,
		},
		{
			name: "invalid recorded price", meta: map[string]any{"price_per_message": json.Number("0.5")},
		},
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

type refundPriceTransactions struct {
	repository.TransactionRepository
	metadata json.RawMessage
	err      error
}

func (r refundPriceTransactions) ByFilter(context.Context, models.TransactionFilter, string, int, int) ([]*models.Transaction, error) {
	return []*models.Transaction{{Metadata: r.metadata}}, r.err
}

func TestRefundReadsFrozenUnitPrice(t *testing.T) {
	campaign := &models.Campaign{Spec: models.CampaignSpec{Platform: models.CampaignPlatformSMS}}
	for _, tc := range []struct {
		metadata string
		want     uint64
	}{
		{`{"base_price":100,"page_price":200,"num_pages":2,"line_number_price_factor":1.5}`, 500},
		{`{"base_price":100,"price_per_message":9007199254740993}`, 9007199254740993},
	} {
		flow := CampaignFlowImpl{transactionRepo: refundPriceTransactions{metadata: json.RawMessage(tc.metadata)}}
		price, valid, err := flow.resolveCampaignCostPerMessageFromMetadata(t.Context(), campaign)
		if err != nil || !valid || price != tc.want {
			t.Fatalf("metadata %s: got %d, valid %t, error %v", tc.metadata, price, valid, err)
		}
	}
	readErr := errors.New("read failure")
	flow := CampaignFlowImpl{transactionRepo: refundPriceTransactions{err: readErr}}
	if _, _, err := flow.resolveCampaignCostPerMessageFromMetadata(t.Context(), campaign); !errors.Is(err, readErr) {
		t.Fatalf("read failure returned %v", err)
	}
}

func TestVerifiedUndeliveredRefund(t *testing.T) {
	if got, err := verifiedUndeliveredRefund(5000, 10, 2, 500); err != nil || got != 1000 {
		t.Fatalf("refund = %d, error = %v", got, err)
	}
	for _, tc := range []struct{ debit, audience, missing, price uint64 }{
		{5000, 10, 2, 100}, {5001, 10, 2, 500}, {5000, 10, 11, 500},
		{5000, 0, 1, 500}, {5000, 10, 2, ^uint64(0)},
	} {
		if _, err := verifiedUndeliveredRefund(tc.debit, tc.audience, tc.missing, tc.price); err == nil {
			t.Fatalf("accepted inconsistent refund %+v", tc)
		}
	}
}
