package repository

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// campaignTagPerformanceFixtureSQL mirrors the columns used by the report
// query from migrations 0120, 0128, 0132, 0138 and 0156.
const campaignTagPerformanceFixtureSQL = `
CREATE TYPE campaign_phase AS ENUM ('test','execution');

CREATE TABLE bundles (id INTEGER PRIMARY KEY);

CREATE TABLE campaigns (
    id INTEGER PRIMARY KEY,
    bundle_id INTEGER NOT NULL REFERENCES bundles(id),
    phase campaign_phase NOT NULL
);

CREATE TABLE tags (
    id BIGINT PRIMARY KEY,
    name VARCHAR(255) NOT NULL,
    display_title TEXT,
    audience_count BIGINT,
    is_active BOOLEAN NOT NULL DEFAULT TRUE
);

CREATE TABLE current_bundle_tag_scores (
    bundle_id INTEGER NOT NULL,
    tag_id BIGINT NOT NULL,
    bundle_fit_score NUMERIC(5,2),
    PRIMARY KEY (bundle_id, tag_id)
);

CREATE TABLE campaign_selected_tags (
    id BIGSERIAL PRIMARY KEY,
    campaign_id INTEGER NOT NULL,
    bundle_id INTEGER NOT NULL,
    tag_id BIGINT NOT NULL,
    selection_order INTEGER NOT NULL,
    bundle_persona_fit_score_snapshot NUMERIC(5,2),
    tag_display_title_snapshot TEXT,
    tag_audience_count_snapshot BIGINT
);

CREATE TABLE campaign_tag_test_performances (
    id BIGSERIAL PRIMARY KEY,
    campaign_id BIGINT NOT NULL,
    bundle_id BIGINT NOT NULL,
    tag_id BIGINT NOT NULL,
    phase_type campaign_phase NOT NULL,
    selected_count BIGINT NOT NULL,
    sent_count BIGINT NOT NULL,
    delivered_count BIGINT NOT NULL,
    click_count BIGINT NOT NULL,
    test_campaign_ctr NUMERIC GENERATED ALWAYS AS (
        CASE WHEN delivered_count = 0 THEN NULL
             ELSE click_count::NUMERIC / delivered_count::NUMERIC END
    ) STORED,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE campaign_audience_tag_attributions (
    id BIGSERIAL PRIMARY KEY,
    campaign_id INTEGER NOT NULL,
    bundle_id INTEGER NOT NULL,
    assigned_tag_id INTEGER NOT NULL
);
`

// campaignTagPerformanceFixtureData builds:
//
//	campaign 1001 (bundle 551, execution): tags 42, 43 (no snapshot metadata,
//	  forcing live fallback) and 44 (inactive historical tag).
//	campaign 1002 (bundle 551, test): tags 42 and 43 with different rates.
//	campaign 1003 (bundle 552, execution): tag 42 to prove bundle isolation.
const campaignTagPerformanceFixtureData = `
INSERT INTO bundles (id) VALUES (551), (552);

INSERT INTO campaigns (id, bundle_id, phase) VALUES
    (1001, 551, 'execution'),
    (1002, 551, 'test'),
    (1003, 552, 'execution');

INSERT INTO tags (id, name, display_title, audience_count, is_active) VALUES
    (42, 'sports', 'Sports', 50000, TRUE),
    (43, 'technology', 'Technology', 32000, TRUE),
    (44, 'travel', 'Travel', 20000, FALSE);

INSERT INTO current_bundle_tag_scores VALUES (551, 42, 90), (551, 43, 92), (552, 42, 60), (552, 44, 99);

INSERT INTO campaign_selected_tags (
    campaign_id, bundle_id, tag_id, selection_order,
    bundle_persona_fit_score_snapshot, tag_display_title_snapshot, tag_audience_count_snapshot
) VALUES
    (1001, 551, 42, 0, 87.5, 'Sports', 50000),
    (1001, 551, 43, 1, NULL, NULL, NULL),
    (1001, 551, 44, 2, 75, 'Travel', 20000),
    (1002, 551, 42, 0, 80, 'Sports', 50000),
    (1002, 551, 43, 1, 70, 'Technology', 32000),
    (1003, 552, 42, 0, 60, 'Sports', 50000);

INSERT INTO campaign_tag_test_performances (
    campaign_id, bundle_id, tag_id, phase_type,
    selected_count, sent_count, delivered_count, click_count, updated_at
) VALUES
    (1001, 551, 42, 'execution', 1200, 1100, 1000, 100, '2026-12-29T10:30:00Z'),
    (1001, 551, 43, 'execution', 850, 800, 750, 30, '2026-12-29T10:30:00Z'),
    (1002, 551, 42, 'test', 2200, 2100, 2000, 40, '2026-12-29T10:30:00Z'),
    (1002, 551, 43, 'test', 900, 850, 800, 20, '2026-12-29T10:30:00Z'),
    (1003, 552, 42, 'execution', 300, 250, 200, 10, '2026-12-29T10:30:00Z');

INSERT INTO campaign_audience_tag_attributions (campaign_id, bundle_id, assigned_tag_id) VALUES
    (1001, 551, 42), (1001, 551, 42), (1001, 551, 43),
    (1002, 551, 42),
    (1003, 552, 42), (1003, 552, 42), (1003, 552, 42);
`

func newCampaignTagPerformanceTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("YAMATA_CAMPAIGN_TAG_PERFORMANCE_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("YAMATA_CAMPAIGN_TAG_PERFORMANCE_TEST_POSTGRES_DSN is not set")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	connection, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	connection.SetMaxOpenConns(1)
	schema := fmt.Sprintf("campaign_tag_perf_test_%d", time.Now().UnixNano())
	if err := db.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Exec("SET search_path TO public")
		db.Exec("DROP SCHEMA " + schema + " CASCADE")
		connection.Close()
	})
	if err := db.Exec("SET search_path TO " + schema).Error; err != nil {
		t.Fatal(err)
	}
	for _, statement := range splitSQLStatements(campaignTagPerformanceFixtureSQL) {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatalf("fixture ddl %q: %v", statement, err)
		}
	}
	migration, err := os.ReadFile(campaignTagActionMetricsMigrationPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range splitSQLStatements(string(migration)) {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatalf("migration 0198 statement %q: %v", statement, err)
		}
	}
	if err := db.Exec(campaignTagPerformanceFixtureData).Error; err != nil {
		t.Fatal(err)
	}
	// Action metrics reference bundles, campaigns and tags, so they are
	// inserted after the base fixture rows.
	if err := db.Exec(`
INSERT INTO campaign_tag_action_metrics (bundle_id, campaign_id, tag_id, action_count, eligible_delivered_count, updated_at) VALUES
    (551, 1001, 42, 30, 1000, '2026-12-29T10:25:00Z'),
    (551, 1001, 43, 0, 750, '2026-12-29T10:25:00Z'),
    (551, 1002, 42, 10, 2000, '2026-12-29T10:25:00Z'),
    (552, 1003, 42, 5, 200, '2026-12-29T10:25:00Z');
`).Error; err != nil {
		t.Fatal(err)
	}
	return db
}

func campaignTagPerformanceRowByTag(t *testing.T, rows []*models.CampaignTagPerformanceRow, tagID uint) *models.CampaignTagPerformanceRow {
	t.Helper()
	for _, row := range rows {
		if row.TagID == tagID {
			return row
		}
	}
	t.Fatalf("tag %d missing from report rows", tagID)
	return nil
}

func assertNullableFloat(t *testing.T, label string, got *float64, want *float64) {
	t.Helper()
	if want == nil {
		if got != nil {
			t.Fatalf("%s = %v, want null", label, *got)
		}
		return
	}
	if got == nil {
		t.Fatalf("%s = null, want %v", label, *want)
	}
	if diff := *got - *want; diff > 1e-9 || diff < -1e-9 {
		t.Fatalf("%s = %v, want %v", label, *got, *want)
	}
}

func assertNullableInt64(t *testing.T, label string, got, want *int64) {
	t.Helper()
	if want == nil {
		if got != nil {
			t.Fatalf("%s = %v, want null", label, *got)
		}
		return
	}
	if got == nil {
		t.Fatalf("%s = null, want %d", label, *want)
	}
	if *got != *want {
		t.Fatalf("%s = %d, want %d", label, *got, *want)
	}
}

func ptrInt64(v int64) *int64       { return &v }
func ptrFloat64(v float64) *float64 { return &v }

func TestCampaignTagPerformanceReportsCampaignSpecificMetricsIntegration(t *testing.T) {
	db := newCampaignTagPerformanceTestDB(t)
	repo := NewCampaignTagPerformanceRepository(db)
	ctx := context.Background()

	rows, total, err := repo.ListCampaignTagPerformance(ctx, CampaignTagPerformanceQuery{
		BundleID:   551,
		CampaignID: 1001,
		PhaseType:  models.CampaignPhaseExecution,
		Limit:      20,
	})
	if err != nil {
		t.Fatal(err)
	}
	if total != 3 || len(rows) != 3 {
		t.Fatalf("campaign 1001: got total=%d rows=%d, want 3/3", total, len(rows))
	}
	if got := []uint{rows[0].TagID, rows[1].TagID, rows[2].TagID}; got[0] != 42 || got[1] != 43 || got[2] != 44 {
		t.Fatalf("default order = %v, want [42 43 44]", got)
	}

	sports := campaignTagPerformanceRowByTag(t, rows, 42)
	if sports.TagDisplayTitle != "Sports" {
		t.Fatalf("tag 42 title = %q, want Sports", sports.TagDisplayTitle)
	}
	assertNullableInt64(t, "tag 42 capacity", sports.TagCapacity, ptrInt64(50000))
	assertNullableFloat(t, "tag 42 fit", sports.BundlePersonaFitScore, ptrFloat64(90))
	if sports.AttributedAudienceCount != 2 {
		t.Fatalf("tag 42 attributed = %d, want 2", sports.AttributedAudienceCount)
	}
	assertNullableInt64(t, "tag 42 selected", sports.SelectedCount, ptrInt64(1200))
	assertNullableInt64(t, "tag 42 sent", sports.SentCount, ptrInt64(1100))
	assertNullableInt64(t, "tag 42 delivered", sports.DeliveredCount, ptrInt64(1000))
	assertNullableInt64(t, "tag 42 clicks", sports.ClickCount, ptrInt64(100))
	assertNullableFloat(t, "tag 42 campaign_ctr", sports.CampaignCTR, ptrFloat64(0.1))
	if sports.CTRUpdatedAt == nil {
		t.Fatal("tag 42 ctr_updated_at is null, want a timestamp")
	}
	assertNullableInt64(t, "tag 42 actions", sports.ActionCount, ptrInt64(30))
	assertNullableInt64(t, "tag 42 eligible", sports.EligibleDeliveredCount, ptrInt64(1000))
	assertNullableFloat(t, "tag 42 campaign_atr", sports.CampaignATR, ptrFloat64(0.03))
	if sports.ATRUpdatedAt == nil {
		t.Fatal("tag 42 atr_updated_at is null, want a timestamp")
	}

	// Tag 43 has no snapshot metadata, so the report falls back to the live tag.
	technology := campaignTagPerformanceRowByTag(t, rows, 43)
	if technology.TagDisplayTitle != "Technology" {
		t.Fatalf("tag 43 title = %q, want Technology", technology.TagDisplayTitle)
	}
	assertNullableFloat(t, "tag 43 fit fallback", technology.BundlePersonaFitScore, ptrFloat64(92))
	assertNullableInt64(t, "tag 43 capacity", technology.TagCapacity, ptrInt64(32000))
	assertNullableFloat(t, "tag 43 campaign_ctr", technology.CampaignCTR, ptrFloat64(0.04))
	assertNullableFloat(t, "tag 43 campaign_atr", technology.CampaignATR, ptrFloat64(0))
	if technology.ActionCount == nil || *technology.ActionCount != 0 {
		t.Fatalf("tag 43 action_count = %v, want measured zero", technology.ActionCount)
	}

	// Tag 44 is inactive and unscored but still selected historically.
	travel := campaignTagPerformanceRowByTag(t, rows, 44)
	if travel.TagDisplayTitle != "Travel" {
		t.Fatalf("tag 44 title = %q, want Travel", travel.TagDisplayTitle)
	}
	assertNullableFloat(t, "tag 44 historical fit", travel.BundlePersonaFitScore, ptrFloat64(75))
	assertNullableInt64(t, "tag 44 capacity", travel.TagCapacity, ptrInt64(20000))
	assertNullableFloat(t, "tag 44 campaign_ctr", travel.CampaignCTR, nil)
	assertNullableFloat(t, "tag 44 campaign_atr", travel.CampaignATR, nil)
	assertNullableInt64(t, "tag 44 selected", travel.SelectedCount, nil)
	assertNullableInt64(t, "tag 44 actions", travel.ActionCount, nil)
	if travel.CTRUpdatedAt != nil || travel.ATRUpdatedAt != nil {
		t.Fatalf("tag 44 timestamps = %v/%v, want nil", travel.CTRUpdatedAt, travel.ATRUpdatedAt)
	}
	if travel.AttributedAudienceCount != 0 {
		t.Fatalf("tag 44 attributed = %d, want 0", travel.AttributedAudienceCount)
	}
}

func TestCampaignTagPerformanceKeepsCampaignAndPhaseIsolatedIntegration(t *testing.T) {
	db := newCampaignTagPerformanceTestDB(t)
	repo := NewCampaignTagPerformanceRepository(db)
	ctx := context.Background()

	// Campaign 1002 is a test campaign; its CTR differs from campaign 1001.
	rows, total, err := repo.ListCampaignTagPerformance(ctx, CampaignTagPerformanceQuery{
		BundleID: 551, CampaignID: 1002, PhaseType: models.CampaignPhaseTest, Limit: 20,
	})
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 {
		t.Fatalf("campaign 1002 total = %d, want 2", total)
	}
	shared := campaignTagPerformanceRowByTag(t, rows, 42)
	assertNullableFloat(t, "campaign 1002 tag 42 campaign_ctr", shared.CampaignCTR, ptrFloat64(0.02))
	assertNullableFloat(t, "campaign 1002 tag 42 campaign_atr", shared.CampaignATR, ptrFloat64(0.005))
	if shared.AttributedAudienceCount != 1 {
		t.Fatalf("campaign 1002 tag 42 attributed = %d, want 1", shared.AttributedAudienceCount)
	}

	// A phase that does not match the materialized CTR row yields null CTR.
	mismatched, _, err := repo.ListCampaignTagPerformance(ctx, CampaignTagPerformanceQuery{
		BundleID: 551, CampaignID: 1002, PhaseType: models.CampaignPhaseExecution, Limit: 20,
	})
	if err != nil {
		t.Fatal(err)
	}
	assertNullableFloat(t, "phase mismatch campaign_ctr", campaignTagPerformanceRowByTag(t, mismatched, 42).CampaignCTR, nil)
	assertNullableFloat(t, "phase mismatch campaign_atr", campaignTagPerformanceRowByTag(t, mismatched, 42).CampaignATR, ptrFloat64(0.005))

	// Campaign 1003 lives in bundle 552 and must not leak into bundle 551.
	otherBundle, total, err := repo.ListCampaignTagPerformance(ctx, CampaignTagPerformanceQuery{
		BundleID: 552, CampaignID: 1003, PhaseType: models.CampaignPhaseExecution, Limit: 20,
	})
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || otherBundle[0].TagID != 42 {
		t.Fatalf("bundle 552 campaign 1003 = %d rows, want tag 42 only", total)
	}
	assertNullableFloat(t, "campaign 1003 tag 42 campaign_ctr", otherBundle[0].CampaignCTR, ptrFloat64(0.05))
}

func TestCampaignTagPerformanceFiltersSortingAndPaginationIntegration(t *testing.T) {
	db := newCampaignTagPerformanceTestDB(t)
	repo := NewCampaignTagPerformanceRepository(db)
	ctx := context.Background()
	base := CampaignTagPerformanceQuery{
		BundleID: 551, CampaignID: 1001, PhaseType: models.CampaignPhaseExecution, Limit: 20,
	}

	t.Run("minimum CTR excludes null and lower values", func(t *testing.T) {
		q := base
		q.MinCampaignCTR = ptrFloat64(0.05)
		rows, total, err := repo.ListCampaignTagPerformance(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		if total != 1 || len(rows) != 1 || rows[0].TagID != 42 {
			t.Fatalf("min CTR filter returned total=%d rows=%v, want tag 42 only", total, rows)
		}
	})

	t.Run("minimum ATR excludes measured zero and null", func(t *testing.T) {
		q := base
		q.MinCampaignATR = ptrFloat64(0.01)
		rows, total, err := repo.ListCampaignTagPerformance(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		if total != 1 || len(rows) != 1 || rows[0].TagID != 42 {
			t.Fatalf("min ATR filter returned total=%d rows=%v, want tag 42 only", total, rows)
		}
	})

	t.Run("capacity filter is strict greater than", func(t *testing.T) {
		q := base
		q.Capacity = ptrInt64(25000)
		_, total, err := repo.ListCampaignTagPerformance(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		if total != 2 {
			t.Fatalf("capacity filter total = %d, want 2 (50k and 32k)", total)
		}
	})

	t.Run("persona fit filter uses current score with snapshot fallback", func(t *testing.T) {
		q := base
		q.MinBundlePersonaFitScore = ptrFloat64(80)
		_, total, err := repo.ListCampaignTagPerformance(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		if total != 2 {
			t.Fatalf("persona fit filter total = %d, want 2", total)
		}
	})

	t.Run("search matches live title fallback", func(t *testing.T) {
		q := base
		q.Search = "tech"
		rows, total, err := repo.ListCampaignTagPerformance(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		if total != 1 || len(rows) != 1 || rows[0].TagID != 43 {
			t.Fatalf("search returned total=%d rows=%v, want tag 43 only", total, rows)
		}
	})

	t.Run("sort by campaign ATR descending keeps nulls last", func(t *testing.T) {
		q := base
		q.SortBy = "campaign_atr"
		q.SortDirection = "desc"
		rows, _, err := repo.ListCampaignTagPerformance(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 3 || rows[0].TagID != 42 || rows[1].TagID != 43 || rows[2].TagID != 44 {
			t.Fatalf("campaign_atr desc order = %v, want [42 43 44]", []uint{rows[0].TagID, rows[1].TagID, rows[2].TagID})
		}
	})

	t.Run("sort by campaign CTR ascending puts nulls last", func(t *testing.T) {
		q := base
		q.SortBy = "campaign_ctr"
		q.SortDirection = "asc"
		rows, _, err := repo.ListCampaignTagPerformance(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 3 || rows[0].TagID != 43 || rows[1].TagID != 42 || rows[2].TagID != 44 {
			t.Fatalf("campaign_ctr asc order = %v, want [43 42 44]", []uint{rows[0].TagID, rows[1].TagID, rows[2].TagID})
		}
	})

	t.Run("sort by tag capacity descending", func(t *testing.T) {
		q := base
		q.SortBy = "tag_capacity"
		q.SortDirection = "desc"
		rows, _, err := repo.ListCampaignTagPerformance(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 3 || rows[0].TagID != 42 || rows[1].TagID != 43 || rows[2].TagID != 44 {
			t.Fatalf("tag_capacity desc order = %v, want [42 43 44]", []uint{rows[0].TagID, rows[1].TagID, rows[2].TagID})
		}
	})

	t.Run("pagination returns page slice with full total", func(t *testing.T) {
		q := base
		q.Limit = 1
		q.Offset = 1
		rows, total, err := repo.ListCampaignTagPerformance(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		if total != 3 || len(rows) != 1 || rows[0].TagID != 43 {
			t.Fatalf("page 2 = total %d rows %v, want total 3 tag 43", total, rows)
		}
	})
}

func TestCampaignTagPerformanceSummaryUsesSnapshotFirstCapacityIntegration(t *testing.T) {
	db := newCampaignTagPerformanceTestDB(t)
	repo := NewCampaignTagPerformanceRepository(db)

	ids, summary, err := repo.SummarizeCampaignSelection(context.Background(), 551, 1001)
	if err != nil {
		t.Fatal(err)
	}
	wantIDs := []uint{42, 43, 44}
	if len(ids) != len(wantIDs) {
		t.Fatalf("selected ids = %v, want %v", ids, wantIDs)
	}
	for i := range wantIDs {
		if ids[i] != wantIDs[i] {
			t.Fatalf("selected ids = %v, want %v", ids, wantIDs)
		}
	}
	if summary.SelectedTagCount != 3 {
		t.Fatalf("selected_tag_count = %d, want 3", summary.SelectedTagCount)
	}
	// 50000 snapshot + 32000 live fallback + 20000 snapshot for the inactive tag.
	if summary.SelectedRawCapacity != 102000 {
		t.Fatalf("selected_raw_capacity = %d, want 102000", summary.SelectedRawCapacity)
	}
}
