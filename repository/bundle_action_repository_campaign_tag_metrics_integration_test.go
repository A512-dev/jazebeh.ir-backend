package repository

import (
	"fmt"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// campaignTagActionMetricsMigrationPath points at the real migration so this
// test exercises the shipped schema instead of a copy of it.
const campaignTagActionMetricsMigrationPath = "../migrations/0198_create_campaign_tag_action_metrics.sql"

// bundleActionRefreshFixtureSQL creates only the objects refreshBundleActionMetrics
// touches. It mirrors migration 0156 for the existing action tables and keeps the
// delivery branches to SMS, which is enough to produce eligible recipients.
const bundleActionRefreshFixtureSQL = `
CREATE TYPE campaign_phase AS ENUM ('test','execution');

CREATE TABLE bundles (id INTEGER PRIMARY KEY);

CREATE TABLE campaigns (
    id INTEGER PRIMARY KEY,
    bundle_id INTEGER NOT NULL REFERENCES bundles(id),
    phase campaign_phase NOT NULL,
    spec JSONB NOT NULL DEFAULT '{"audience_targeting_method":"smart_targeting"}'
);

CREATE TABLE tags (id BIGINT PRIMARY KEY);

CREATE TABLE audience_profiles (
    id BIGINT PRIMARY KEY,
    uid VARCHAR(255) NOT NULL,
    phone_number VARCHAR(32) NOT NULL
);

CREATE TABLE bundle_audience_selections (
    id BIGINT PRIMARY KEY,
    bundle_id INTEGER NOT NULL REFERENCES bundles(id),
    campaign_id INTEGER NOT NULL REFERENCES campaigns(id)
);

CREATE TABLE bundle_audience_selection_members (
    selection_id BIGINT NOT NULL REFERENCES bundle_audience_selections(id),
    bundle_id INTEGER NOT NULL REFERENCES bundles(id),
    audience_id BIGINT NOT NULL REFERENCES audience_profiles(id)
);

CREATE TABLE campaign_audience_tag_attributions (
    campaign_id INTEGER NOT NULL REFERENCES campaigns(id),
    bundle_id INTEGER NOT NULL REFERENCES bundles(id),
    audience_id BIGINT NOT NULL REFERENCES audience_profiles(id),
    assigned_tag_id BIGINT NOT NULL REFERENCES tags(id)
);

CREATE TABLE processed_campaigns (
    id BIGINT PRIMARY KEY,
    campaign_id INTEGER NOT NULL REFERENCES campaigns(id),
    bundle_audience_selection_id BIGINT NOT NULL REFERENCES bundle_audience_selections(id),
    is_current BOOLEAN NOT NULL DEFAULT TRUE
);

CREATE TABLE bundle_action_files (
    id BIGINT PRIMARY KEY,
    bundle_id INTEGER NOT NULL REFERENCES bundles(id),
    status VARCHAR(32) NOT NULL
);

CREATE TABLE bundle_action_file_uids (
    id BIGINT PRIMARY KEY,
    bundle_action_file_id BIGINT NOT NULL REFERENCES bundle_action_files(id),
    bundle_id INTEGER NOT NULL REFERENCES bundles(id),
    uid VARCHAR(255) NOT NULL
);

CREATE TABLE sent_sms (
    id BIGINT PRIMARY KEY,
    processed_campaign_id BIGINT NOT NULL REFERENCES processed_campaigns(id),
    phone_number VARCHAR(32) NOT NULL,
    tracking_id VARCHAR(64) NOT NULL
);

CREATE TABLE sms_status_results (
    id BIGINT PRIMARY KEY,
    processed_campaign_id BIGINT NOT NULL REFERENCES processed_campaigns(id),
    tracking_id VARCHAR(64) NOT NULL,
    total_parts INTEGER NOT NULL,
    total_delivered_parts INTEGER NOT NULL
);

CREATE TABLE sent_bale_messages (
    id BIGINT PRIMARY KEY,
    processed_campaign_id BIGINT NOT NULL REFERENCES processed_campaigns(id),
    phone_number VARCHAR(32) NOT NULL,
    tracking_id VARCHAR(64) NOT NULL
);

CREATE TABLE bale_status_results (
    id BIGINT PRIMARY KEY,
    processed_campaign_id BIGINT NOT NULL REFERENCES processed_campaigns(id),
    tracking_id VARCHAR(64) NOT NULL,
    total_parts INTEGER NOT NULL,
    total_delivered_parts INTEGER NOT NULL
);

CREATE TABLE sent_rubika_messages (
    id BIGINT PRIMARY KEY,
    processed_campaign_id BIGINT NOT NULL REFERENCES processed_campaigns(id),
    phone_number VARCHAR(32) NOT NULL,
    tracking_id VARCHAR(64) NOT NULL
);

CREATE TABLE rubika_status_results (
    id BIGINT PRIMARY KEY,
    processed_campaign_id BIGINT NOT NULL REFERENCES processed_campaigns(id),
    tracking_id VARCHAR(64) NOT NULL,
    total_parts INTEGER NOT NULL,
    total_delivered_parts INTEGER NOT NULL
);

CREATE TABLE sent_splus_messages (
    id BIGINT PRIMARY KEY,
    processed_campaign_id BIGINT NOT NULL REFERENCES processed_campaigns(id),
    phone_number VARCHAR(32) NOT NULL,
    tracking_id VARCHAR(64) NOT NULL
);

CREATE TABLE splus_status_results (
    id BIGINT PRIMARY KEY,
    processed_campaign_id BIGINT NOT NULL REFERENCES processed_campaigns(id),
    tracking_id VARCHAR(64) NOT NULL,
    total_parts INTEGER NOT NULL,
    total_delivered_parts INTEGER NOT NULL
);

CREATE TABLE bundle_action_summaries (
    bundle_id INTEGER PRIMARY KEY REFERENCES bundles(id),
    has_active_action_files BOOLEAN NOT NULL,
    action_count BIGINT NOT NULL DEFAULT 0,
    eligible_delivered_count BIGINT NOT NULL DEFAULT 0,
    bundle_avg_atr NUMERIC GENERATED ALWAYS AS (CASE WHEN NOT has_active_action_files OR eligible_delivered_count = 0 THEN NULL ELSE action_count::NUMERIC / eligible_delivered_count::NUMERIC END) STORED,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE bundle_action_campaign_metrics (
    bundle_id INTEGER NOT NULL REFERENCES bundles(id),
    campaign_id INTEGER NOT NULL REFERENCES campaigns(id),
    action_count BIGINT NOT NULL DEFAULT 0,
    eligible_delivered_count BIGINT NOT NULL DEFAULT 0,
    campaign_atr NUMERIC GENERATED ALWAYS AS (CASE WHEN eligible_delivered_count = 0 THEN NULL ELSE action_count::NUMERIC / eligible_delivered_count::NUMERIC END) STORED,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (bundle_id, campaign_id)
);

CREATE TABLE bundle_action_tag_metrics (
    bundle_id INTEGER NOT NULL REFERENCES bundles(id),
    tag_id BIGINT NOT NULL REFERENCES tags(id),
    test_action_count BIGINT NOT NULL DEFAULT 0,
    test_eligible_delivered_count BIGINT NOT NULL DEFAULT 0,
    test_phase_avg_atr NUMERIC GENERATED ALWAYS AS (CASE WHEN test_eligible_delivered_count = 0 THEN NULL ELSE test_action_count::NUMERIC / test_eligible_delivered_count::NUMERIC END) STORED,
    overall_action_count BIGINT NOT NULL DEFAULT 0,
    overall_eligible_delivered_count BIGINT NOT NULL DEFAULT 0,
    overall_avg_atr NUMERIC GENERATED ALWAYS AS (CASE WHEN overall_eligible_delivered_count = 0 THEN NULL ELSE overall_action_count::NUMERIC / overall_eligible_delivered_count::NUMERIC END) STORED,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (bundle_id, tag_id)
);
`

// bundleActionRefreshFixtureData describes two bundles. Campaign 1001 and 1002
// share tag 42 inside bundle 551 but have different populations and actions,
// so any cross-campaign leak changes the expected rates. Campaign 1003 belongs
// to bundle 552 and must never appear in a bundle 551 refresh.
const bundleActionRefreshFixtureData = `
INSERT INTO bundles (id) VALUES (551), (552);

INSERT INTO campaigns (id, bundle_id, phase) VALUES
    (1001, 551, 'execution'),
    (1002, 551, 'test'),
    (1003, 552, 'execution');

INSERT INTO tags (id) VALUES (42), (43);

INSERT INTO audience_profiles (id, uid, phone_number) VALUES
    (1, 'uid-1', '09100000001'),
    (2, 'uid-2', '09100000002'),
    (3, 'uid-3', '09100000003'),
    (4, 'uid-4', '09100000004'),
    (5, 'uid-5', '09100000005'),
    (6, 'uid-6', '09100000006'),
    (7, 'uid-7', '09100000007');

INSERT INTO bundle_audience_selections (id, bundle_id, campaign_id) VALUES
    (1, 551, 1001),
    (2, 551, 1002),
    (3, 552, 1003);

INSERT INTO bundle_audience_selection_members (selection_id, bundle_id, audience_id) VALUES
    (1, 551, 1), (1, 551, 2), (1, 551, 3),
    (2, 551, 4), (2, 551, 5), (2, 551, 6),
    (3, 552, 7);

INSERT INTO campaign_audience_tag_attributions (campaign_id, bundle_id, audience_id, assigned_tag_id) VALUES
    (1001, 551, 1, 42), (1001, 551, 2, 42), (1001, 551, 3, 43),
    (1002, 551, 4, 42), (1002, 551, 5, 42), (1002, 551, 6, 42),
    (1003, 552, 7, 42);

INSERT INTO processed_campaigns (id, campaign_id, bundle_audience_selection_id, is_current) VALUES
    (1, 1001, 1, TRUE),
    (2, 1002, 2, TRUE),
    (3, 1003, 3, TRUE);

INSERT INTO sent_sms (id, processed_campaign_id, phone_number, tracking_id) VALUES
    (1, 1, '09100000001', 't-1'),
    (2, 1, '09100000002', 't-2'),
    (3, 1, '09100000003', 't-3'),
    (4, 2, '09100000004', 't-4'),
    (5, 2, '09100000005', 't-5'),
    (6, 2, '09100000006', 't-6'),
    (7, 3, '09100000007', 't-7');

INSERT INTO sms_status_results (id, processed_campaign_id, tracking_id, total_parts, total_delivered_parts) VALUES
    (1, 1, 't-1', 1, 1),
    (2, 1, 't-2', 1, 1),
    (3, 1, 't-3', 1, 1),
    (4, 2, 't-4', 1, 1),
    (5, 2, 't-5', 1, 1),
    (6, 2, 't-6', 1, 1),
    (7, 3, 't-7', 1, 1);

INSERT INTO bundle_action_files (id, bundle_id, status) VALUES
    (1, 551, 'processed'),
    (2, 552, 'processed');

INSERT INTO bundle_action_file_uids (id, bundle_action_file_id, bundle_id, uid) VALUES
    (1, 1, 551, 'uid-1'),
    (2, 1, 551, 'uid-4');
`

type campaignTagActionMetricRow struct {
	BundleID               uint
	CampaignID             uint
	TagID                  uint
	ActionCount            int64
	EligibleDeliveredCount int64
	CampaignATR            *float64
}

func newBundleActionRefreshTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("YAMATA_BUNDLE_ACTION_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("YAMATA_BUNDLE_ACTION_TEST_POSTGRES_DSN is not set")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	connection, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	// One connection keeps the session search_path and the transaction-local
	// temporary table on the same session.
	connection.SetMaxOpenConns(1)
	schema := fmt.Sprintf("bundle_action_refresh_test_%d", time.Now().UnixNano())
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
	for _, statement := range splitSQLStatements(bundleActionRefreshFixtureSQL) {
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
	if err := db.Exec(bundleActionRefreshFixtureData).Error; err != nil {
		t.Fatal(err)
	}
	return db
}

// splitSQLStatements keeps executable statements and drops comments and
// transaction wrappers so each statement can be sent on its own.
func splitSQLStatements(sql string) []string {
	var statements []string
	for _, raw := range strings.Split(sql, ";") {
		lines := make([]string, 0, 4)
		for _, line := range strings.Split(raw, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "--") {
				continue
			}
			lines = append(lines, line)
		}
		statement := strings.TrimSpace(strings.Join(lines, "\n"))
		if statement == "" || statement == "BEGIN" || statement == "COMMIT" {
			continue
		}
		statements = append(statements, statement)
	}
	return statements
}

func refreshBundleActionMetricsInTransaction(t *testing.T, db *gorm.DB, bundleID uint) error {
	t.Helper()
	return db.Transaction(func(tx *gorm.DB) error {
		return refreshBundleActionMetrics(tx, bundleID, time.Now().UTC())
	})
}

func campaignTagActionMetricRows(t *testing.T, db *gorm.DB, bundleID uint) []campaignTagActionMetricRow {
	t.Helper()
	var rows []campaignTagActionMetricRow
	err := db.Table("campaign_tag_action_metrics").
		Select("bundle_id, campaign_id, tag_id, action_count, eligible_delivered_count, campaign_atr").
		Where("bundle_id = ?", bundleID).
		Order("campaign_id, tag_id").
		Scan(&rows).Error
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func assertCampaignTagRow(
	t *testing.T,
	rows []campaignTagActionMetricRow,
	campaignID, tagID uint,
	actionCount, eligibleDeliveredCount int64,
	expectedATR float64,
) {
	t.Helper()
	for _, row := range rows {
		if row.CampaignID != campaignID || row.TagID != tagID {
			continue
		}
		if row.ActionCount != actionCount || row.EligibleDeliveredCount != eligibleDeliveredCount {
			t.Fatalf("campaign %d tag %d: got actions=%d eligible=%d, want actions=%d eligible=%d",
				campaignID, tagID, row.ActionCount, row.EligibleDeliveredCount, actionCount, eligibleDeliveredCount)
		}
		if row.CampaignATR == nil {
			t.Fatalf("campaign %d tag %d: campaign_atr is null, want %v", campaignID, tagID, expectedATR)
		}
		if math.Abs(*row.CampaignATR-expectedATR) > 1e-9 {
			t.Fatalf("campaign %d tag %d: campaign_atr = %v, want %v", campaignID, tagID, *row.CampaignATR, expectedATR)
		}
		return
	}
	t.Fatalf("campaign %d tag %d: no campaign-tag row", campaignID, tagID)
}

func TestRefreshBundleActionMetricsPublishesCampaignTagMetrics(t *testing.T) {
	db := newBundleActionRefreshTestDB(t)

	if err := refreshBundleActionMetricsInTransaction(t, db, 551); err != nil {
		t.Fatal(err)
	}

	rows := campaignTagActionMetricRows(t, db, 551)
	if len(rows) != 3 {
		t.Fatalf("expected 3 campaign-tag rows for bundle 551, got %d: %+v", len(rows), rows)
	}
	// Tag 42 is shared by an execution and a test campaign and must keep
	// independent counts and rates.
	assertCampaignTagRow(t, rows, 1001, 42, 1, 2, 0.5)
	assertCampaignTagRow(t, rows, 1002, 42, 1, 3, 1.0/3.0)
	// Eligible deliveries without a matching action measure a real zero.
	assertCampaignTagRow(t, rows, 1001, 43, 0, 1, 0)

	// The other bundle is untouched by a bundle 551 refresh.
	if other := campaignTagActionMetricRows(t, db, 552); len(other) != 0 {
		t.Fatalf("bundle 551 refresh wrote %d rows into bundle 552", len(other))
	}

	// Existing aggregations keep their previous shape.
	var campaignMetrics int64
	if err := db.Table("bundle_action_campaign_metrics").Where("bundle_id = ?", 551).Count(&campaignMetrics).Error; err != nil {
		t.Fatal(err)
	}
	if campaignMetrics != 2 {
		t.Fatalf("expected 2 campaign metric rows, got %d", campaignMetrics)
	}
	var tagMetrics int64
	if err := db.Table("bundle_action_tag_metrics").Where("bundle_id = ?", 551).Count(&tagMetrics).Error; err != nil {
		t.Fatal(err)
	}
	if tagMetrics != 2 {
		t.Fatalf("expected 2 tag metric rows, got %d", tagMetrics)
	}
}

func TestRefreshBundleActionMetricsKeepsBundlesIsolated(t *testing.T) {
	db := newBundleActionRefreshTestDB(t)

	if err := refreshBundleActionMetricsInTransaction(t, db, 552); err != nil {
		t.Fatal(err)
	}

	rows := campaignTagActionMetricRows(t, db, 552)
	if len(rows) != 1 {
		t.Fatalf("expected 1 campaign-tag row for bundle 552, got %d: %+v", len(rows), rows)
	}
	assertCampaignTagRow(t, rows, 1003, 42, 0, 1, 0)
	if other := campaignTagActionMetricRows(t, db, 551); len(other) != 0 {
		t.Fatalf("bundle 552 refresh wrote %d rows into bundle 551", len(other))
	}
}

func TestCampaignTagActionMetricsBackfillSmartTargetingOnly(t *testing.T) {
	db := newBundleActionRefreshTestDB(t)
	if err := db.Exec(`UPDATE campaigns SET spec = '{"audience_targeting_method":"standard"}' WHERE id = 1002`).Error; err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile("../migrations/0199_backfill_campaign_tag_action_metrics.sql")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := db.Exec(string(migration)).Error; err != nil {
			t.Fatal(err)
		}
		rows := campaignTagActionMetricRows(t, db, 551)
		if len(rows) != 2 {
			t.Fatalf("expected two smart targeting rows, got %+v", rows)
		}
		assertCampaignTagRow(t, rows, 1001, 42, 1, 2, 0.5)
		assertCampaignTagRow(t, rows, 1001, 43, 0, 1, 0)
	}
}

func TestRefreshBundleActionMetricsClearsCampaignTagMetricsWithoutActiveFiles(t *testing.T) {
	db := newBundleActionRefreshTestDB(t)

	if err := refreshBundleActionMetricsInTransaction(t, db, 551); err != nil {
		t.Fatal(err)
	}
	if rows := campaignTagActionMetricRows(t, db, 551); len(rows) != 3 {
		t.Fatalf("expected 3 campaign-tag rows before deletion, got %d", len(rows))
	}

	// Deleting the last processed file must not leave stale campaign-tag rows.
	if err := db.Exec("UPDATE bundle_action_files SET status = 'deleted' WHERE bundle_id = ?", 551).Error; err != nil {
		t.Fatal(err)
	}
	if err := refreshBundleActionMetricsInTransaction(t, db, 551); err != nil {
		t.Fatal(err)
	}

	if rows := campaignTagActionMetricRows(t, db, 551); len(rows) != 0 {
		t.Fatalf("expected no campaign-tag rows after the last file was deleted, got %d: %+v", len(rows), rows)
	}
	var hasActive bool
	if err := db.Raw("SELECT has_active_action_files FROM bundle_action_summaries WHERE bundle_id = ?", 551).Row().Scan(&hasActive); err != nil {
		t.Fatal(err)
	}
	if hasActive {
		t.Fatal("expected the bundle summary to report no active action files")
	}
}

func TestRefreshBundleActionMetricsRollsBackWhenCampaignTagInsertFails(t *testing.T) {
	db := newBundleActionRefreshTestDB(t)

	if err := refreshBundleActionMetricsInTransaction(t, db, 551); err != nil {
		t.Fatal(err)
	}
	before := campaignTagActionMetricRows(t, db, 551)
	if len(before) != 3 {
		t.Fatalf("expected 3 campaign-tag rows before the failing refresh, got %d", len(before))
	}

	// Removing the new table inside the transaction makes the campaign-tag
	// cleanup fail. The whole refresh must roll back, including the existing
	// campaign and tag deletes, so no partial snapshot is published.
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("DROP TABLE campaign_tag_action_metrics").Error; err != nil {
			return err
		}
		return refreshBundleActionMetrics(tx, 551, time.Now().UTC())
	})
	if err == nil {
		t.Fatal("expected the refresh to fail when the campaign-tag table is missing")
	}

	after := campaignTagActionMetricRows(t, db, 551)
	if len(after) != len(before) {
		t.Fatalf("expected the previous campaign-tag snapshot to survive, got %d rows", len(after))
	}
	var campaignMetrics int64
	if err := db.Table("bundle_action_campaign_metrics").Where("bundle_id = ?", 551).Count(&campaignMetrics).Error; err != nil {
		t.Fatal(err)
	}
	if campaignMetrics != 2 {
		t.Fatalf("expected the previous campaign metric snapshot to survive, got %d rows", campaignMetrics)
	}
	var tagMetrics int64
	if err := db.Table("bundle_action_tag_metrics").Where("bundle_id = ?", 551).Count(&tagMetrics).Error; err != nil {
		t.Fatal(err)
	}
	if tagMetrics != 2 {
		t.Fatalf("expected the previous tag metric snapshot to survive, got %d rows", tagMetrics)
	}
}

func TestRefreshBundleActionMetricsPreservesEmptyAndExecutionOnlyRates(t *testing.T) {
	db := newBundleActionRefreshTestDB(t)
	if err := refreshBundleActionMetricsInTransaction(t, db, 551); err != nil {
		t.Fatal(err)
	}
	var testActions, testDeliveries, overallActions, overallDeliveries int64
	var testATR *float64
	if err := db.Raw(`SELECT test_action_count, test_eligible_delivered_count,
		overall_action_count, overall_eligible_delivered_count, test_phase_avg_atr
		FROM bundle_action_tag_metrics WHERE bundle_id = 551 AND tag_id = 43`).Row().Scan(
		&testActions, &testDeliveries, &overallActions, &overallDeliveries, &testATR); err != nil {
		t.Fatal(err)
	}
	if testActions != 0 || testDeliveries != 0 || overallActions != 0 || overallDeliveries != 1 || testATR != nil {
		t.Fatal("execution-only tag must have zero test counts, null test ATR and one overall delivery")
	}
	if err := db.Exec(`UPDATE sms_status_results SET total_delivered_parts = 0`).Error; err != nil {
		t.Fatal(err)
	}
	if err := refreshBundleActionMetricsInTransaction(t, db, 551); err != nil {
		t.Fatal(err)
	}
	var active bool
	var actions, deliveries int64
	var atr *float64
	if err := db.Raw(`SELECT has_active_action_files, action_count, eligible_delivered_count, bundle_avg_atr
		FROM bundle_action_summaries WHERE bundle_id = 551`).Row().Scan(&active, &actions, &deliveries, &atr); err != nil {
		t.Fatal(err)
	}
	if !active || actions != 0 || deliveries != 0 || atr != nil {
		t.Fatal("active files with no eligible deliveries must have zero counts and null ATR")
	}
	for _, table := range []string{"bundle_action_campaign_metrics", "bundle_action_tag_metrics", "campaign_tag_action_metrics"} {
		var count int64
		if err := db.Table(table).Where("bundle_id = ?", 551).Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Fatalf("%s contains %d stale rows", table, count)
		}
	}
}
