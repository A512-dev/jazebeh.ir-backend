package businessflow

import (
	"context"
	"strings"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
	"github.com/amirphl/Yamata-no-Orochi/utils"
)

type fractionalPricingBaseRepo struct {
	repository.PlatformBasePriceRepository
}

func (fractionalPricingBaseRepo) LatestByPlatform(context.Context, string) (*models.PlatformBasePrice, error) {
	return &models.PlatformBasePrice{Price: 200}, nil
}

type fractionalPricingPageRepo struct{ repository.PagePriceRepository }

func (fractionalPricingPageRepo) LatestByPlatform(context.Context, string) (*models.PagePrice, error) {
	return &models.PagePrice{Price: 200}, nil
}

type fractionalPricingLineRepo struct {
	repository.LineNumberRepository
	factor float64
}

func (r fractionalPricingLineRepo) ByValue(context.Context, string) (*models.LineNumber, error) {
	return &models.LineNumber{PriceFactor: r.factor, IsActive: utils.ToPtr(true)}, nil
}

func (r fractionalPricingLineRepo) ByValueForCustomer(context.Context, uint, string) (*models.LineNumber, error) {
	return r.ByValue(context.Background(), "")
}

func TestCampaignPricingPreservesFractionalLineFactor(t *testing.T) {
	for _, tt := range []struct {
		name          string
		platform      string
		factor        float64
		contentLength int
		parts         uint64
		want          uint64
	}{
		{"single part factor 1.5", models.CampaignPlatformSMS, 1.5, 58, 1, 500},
		{"three parts factor 1.5", models.CampaignPlatformSMS, 1.5, 130, 3, 1100},
		{"single part factor below one", models.CampaignPlatformSMS, 0.5, 58, 1, 300},
		{"single part integer factor", models.CampaignPlatformSMS, 2, 58, 1, 600},
		{"non SMS ignores line factor", models.CampaignPlatformBale, 1.5, 58, 1, 400},
	} {
		t.Run(tt.name, func(t *testing.T) {
			flow := &CampaignFlowImpl{
				platformBaseRepo: fractionalPricingBaseRepo{},
				pagePriceRepo:    fractionalPricingPageRepo{},
				lineNumberRepo:   fractionalPricingLineRepo{factor: tt.factor},
			}
			campaign := models.Campaign{Spec: models.CampaignSpec{
				Platform:                tt.platform,
				AudienceTargetingMethod: utils.ToPtr(models.CampaignAudienceTargetingSmart),
				LineNumber:              utils.ToPtr("989998883767"),
				Content:                 utils.ToPtr(strings.Repeat("a", tt.contentLength)),
			}}
			price, err := flow.computePricePerMessage(t.Context(), campaign)
			if err != nil {
				t.Fatal(err)
			}
			if price.PricePerMessage != tt.want || price.NumParts != tt.parts {
				t.Fatalf("price=%d parts=%d, want price=%d parts=%d", price.PricePerMessage, price.NumParts, tt.want, tt.parts)
			}
			frozenPrice, ok := resolveCampaignCostPerMessage(map[string]any{
				"base_price": uint64(200), "page_price": uint64(200), "num_pages": tt.parts,
				"line_number_price_factor": tt.factor, "segment_price_factor": float64(1),
			}, tt.platform)
			if !ok || frozenPrice != tt.want {
				t.Fatalf("metadata price=(%d, %v), want (%d, true)", frozenPrice, ok, tt.want)
			}
		})
	}
}
