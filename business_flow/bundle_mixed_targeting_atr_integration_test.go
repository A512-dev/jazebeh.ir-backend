package businessflow

import (
	"context"
	"math"
	"os"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestBundleMixedTargetingATRIntegration(t *testing.T) {
	dsn := os.Getenv("YAMATA_ACTION_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("YAMATA_ACTION_TEST_POSTGRES_DSN is not set")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	for _, q := range []string{
		`CREATE TEMP TABLE campaigns (id BIGINT, bundle_id BIGINT, customer_id BIGINT, phase TEXT, statistics JSONB, click_count BIGINT, targeting_method TEXT) ON COMMIT DROP`,
		`CREATE TEMP TABLE bundle_action_summaries (bundle_id BIGINT PRIMARY KEY, has_active_action_files BOOLEAN, action_count BIGINT, eligible_delivered_count BIGINT, bundle_avg_atr NUMERIC, updated_at TIMESTAMPTZ) ON COMMIT DROP`,
		`INSERT INTO campaigns VALUES (1,7,1,'test','{"aggregatedTotalSent":100}',0,'smart'), (2,7,1,'execution','{"aggregatedTotalSent":900}',0,'standard'), (3,8,1,'execution','{"aggregatedTotalSent":500}',0,'standard'), (4,7,2,'execution','{"aggregatedTotalSent":500}',0,'standard')`,
		`INSERT INTO bundle_action_summaries VALUES (7,true,10,100,0.1,CURRENT_TIMESTAMP)`,
	} {
		if err := tx.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.WithValue(context.Background(), repository.TxContextKey, tx)
	campaignRepo := repository.NewCampaignRepository(db)
	actionRepo := repository.NewBundleActionRepository(db)
	bundle := &models.Bundle{ID: 7, CustomerID: 1}
	bundleRepo := summaryBundleRepo{bundleReportingRepo: bundleReportingRepo{rows: []*models.Bundle{bundle}}, detail: bundle}
	flow := &BundleFlowImpl{customerRepo: bundleReportingCustomerRepo{}, bundleRepo: bundleRepo, campaignRepo: campaignRepo, actionRepo: actionRepo}
	list, err := flow.ListBundles(ctx, &dto.ListBundlesRequest{CustomerID: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	detail, err := flow.GetBundle(ctx, &dto.GetBundleRequest{CustomerID: 1, ID: 7}, nil)
	if err != nil {
		t.Fatal(err)
	}
	actionFlow := &BundleActionFlowImpl{bundleRepository: bundleRepo, campaignRepository: campaignRepo, actionRepository: actionRepo}
	summary, err := actionFlow.Summary(ctx, 1, 7)
	if err != nil {
		t.Fatal(err)
	}
	for name, item := range map[string]dto.BundleListActionSummary{"list": list.Items[0].Statistics["action_summary"].(dto.BundleListActionSummary), "detail": detail.Item.Statistics["action_summary"].(dto.BundleListActionSummary)} {
		if item.ActionCount != 10 || item.BundleDeliveredAudienceCount != 1000 || item.BundleAvgATR == nil || math.Abs(*item.BundleAvgATR-0.1) > 1e-9 {
			t.Fatalf("%s: %+v", name, item)
		}
	}
	if summary.ActionCount != 10 || summary.BundleDeliveredAudienceCount != 1000 || math.Abs(float64(summary.ActionCount)/float64(summary.BundleDeliveredAudienceCount)-0.01) > 1e-9 {
		t.Fatalf("summary: %+v", summary)
	}
	t.Logf("smart delivered=100 standard delivered=900 action count=%d delivered=%d whole-bundle ATR=%.2f%%; original tag-attributed bundle_avg_atr=%.0f%%", summary.ActionCount, summary.BundleDeliveredAudienceCount, 100*float64(summary.ActionCount)/float64(summary.BundleDeliveredAudienceCount), 100**summary.BundleAvgATR)
}
