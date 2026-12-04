package businessflow

import (
	"context"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/models"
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
