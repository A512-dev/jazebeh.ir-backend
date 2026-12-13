package repository

import (
	"context"
	"os"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestCampaignMonitorCandidatesIntegration(t *testing.T) {
	dsn := os.Getenv("YAMATA_CLICK_RATE_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("YAMATA_CLICK_RATE_TEST_POSTGRES_DSN is not set")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	connection, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { connection.Close() })
	if err := db.Connection(func(db *gorm.DB) error {
		for _, query := range []string{
			`CREATE TEMP TABLE processed_campaigns (id bigint, campaign_id bigint, campaign_json jsonb, created_at timestamptz, statistics jsonb, audience_ids bigint[], is_current boolean)`,
			`CREATE TEMP TABLE short_link_clicks (campaign_id bigint, is_test boolean)`,
			`CREATE TEMP TABLE campaign_monitor_evaluations (processed_campaign_id bigint, monitor_type text, status text, updated_at timestamptz)`,
			`INSERT INTO processed_campaigns VALUES (1, 11, '{"platform":" Bale "}', '2026-12-07 00:00+00', '{}', ARRAY[1,2], true), (2, 12, '{}', '2026-12-07 00:00+00', '{}', ARRAY[1], true), (3, 13, '{"platform":"other"}', '2026-12-07 00:00+00', '{}', ARRAY[1], true), (4, 14, '{"platform":"sms"}', '2026-12-07 00:00+00', '{}', ARRAY[1], false)`,
			`INSERT INTO short_link_clicks VALUES (11, false), (11, true)`,
		} {
			if err := db.Exec(query).Error; err != nil {
				return err
			}
		}
		from := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
		rows, err := NewCampaignMonitorRepository(db).ListNewCandidates(context.Background(), "delivery_rate", from, from.Add(24*time.Hour), from)
		if err != nil {
			return err
		}
		if len(rows) != 2 || rows[0].Platform != "bale" || rows[0].AudienceCount != 2 || rows[0].TotalClicks != 1 || rows[1].Platform != "sms" {
			t.Fatalf("unexpected candidates: %+v", rows)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
