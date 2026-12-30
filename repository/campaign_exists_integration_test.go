package repository

import (
	"context"
	"errors"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/models"
)

func TestCampaignAndBundleExistsIntegration(t *testing.T) {
	db := newBundleActionRefreshTestDB(t)
	if err := db.Exec(`ALTER TABLE bundles ADD title text;
 UPDATE bundles SET title='Active Bundle' WHERE id=551;
 UPDATE campaigns SET spec='{"title":"June"}' WHERE id IN (1001,1003);`).Error; err != nil {
		t.Fatal(err)
	}
	campaigns := NewCampaignRepository(db)
	bundles := NewBundleRepository(db)
	ctx := context.Background()
	for _, tc := range []struct {
		bundle, exclude uint
		title           string
		want            bool
	}{
		{551, 0, "June", true}, {551, 1001, "June", false}, {551, 0, "june", false}, {552, 1001, "June", true},
	} {
		if got, err := campaigns.TitleExistsInBundle(ctx, tc.bundle, tc.title, tc.exclude); err != nil || got != tc.want {
			t.Fatalf("%+v got=%v err=%v", tc, got, err)
		}
	}
	for _, title := range []string{"active", "absent"} {
		cf := models.CampaignFilter{BundleTitle: &title}
		bf := models.BundleFilter{Title: &title}
		n, err := campaigns.Count(ctx, cf)
		if err != nil || (title == "active" && n != 2) || (title == "absent" && n != 0) {
			t.Fatalf("count=%d err=%v", n, err)
		}
		if got, err := campaigns.Exists(ctx, cf); err != nil || got != (n > 0) {
			t.Fatalf("campaign exists=%v err=%v", got, err)
		}
		if got, err := bundles.Exists(ctx, bf); err != nil || got != (n > 0) {
			t.Fatalf("bundle exists=%v err=%v", got, err)
		}
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	if err := tx.Exec("UPDATE campaigns SET spec='{}'").Error; err != nil {
		t.Fatal(err)
	}
	if got, err := campaigns.TitleExistsInBundle(context.WithValue(ctx, TxContextKey, tx), 551, "June", 0); err != nil || got {
		t.Fatalf("transaction exists=%v err=%v", got, err)
	}
	if err := tx.Rollback().Error; err != nil {
		t.Fatal(err)
	}
	if got, err := campaigns.TitleExistsInBundle(ctx, 551, "June", 0); err != nil || !got {
		t.Fatalf("after rollback exists=%v err=%v", got, err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if got, err := campaigns.Exists(cancelled, models.CampaignFilter{}); got || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled exists=%v err=%v", got, err)
	}
}
