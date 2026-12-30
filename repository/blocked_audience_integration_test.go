package repository

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/lib/pq"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestBlockedAudienceExclusionIntegration(t *testing.T) {
	dsn := os.Getenv("YAMATA_BLOCKED_AUDIENCE_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("YAMATA_BLOCKED_AUDIENCE_TEST_POSTGRES_DSN is not set")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open PostgreSQL: %v", err)
	}
	connection, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	connection.SetMaxOpenConns(1)
	schema := fmt.Sprintf("blocked_audience_test_%d", time.Now().UnixNano())
	if err := db.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		connection.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Exec("SET search_path TO public")
		db.Exec("DROP SCHEMA " + schema + " CASCADE")
		connection.Close()
	})

	queries := []string{
		"SET search_path TO " + schema,
		`CREATE TABLE audience_profiles (
			id BIGSERIAL PRIMARY KEY,
			uid VARCHAR(255) NOT NULL UNIQUE,
			phone_number VARCHAR(20) UNIQUE,
			tags INTEGER[] NOT NULL DEFAULT '{}',
			color VARCHAR(20) NOT NULL,
			normalized_score DOUBLE PRECISION,
			created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE bundle_audience_selection_members (bundle_id BIGINT, audience_id BIGINT)`,
		`CREATE TABLE campaign_targeting_test_sample_reservations (
			bundle_id BIGINT, audience_id BIGINT, campaign_id BIGINT, state TEXT
		)`,
		`CREATE TABLE campaign_targeting_execution_reservations (
			bundle_id BIGINT, audience_id BIGINT, campaign_id BIGINT, state TEXT
		)`,
		`CREATE TABLE campaign_targeting_execution_calculations (
			id BIGINT PRIMARY KEY, bundle_id BIGINT, campaign_id BIGINT, status TEXT
		)`,
		`CREATE TABLE campaign_targeting_execution_calculation_members (
			calculation_id BIGINT, audience_id BIGINT
		)`,
		`CREATE TABLE bundle_audience_exclusions (bundle_id BIGINT, audience_id BIGINT)`,
		`CREATE TABLE src_layer_all_stats (layer1_category TEXT, layer2_category TEXT, layer3_category TEXT, p33 DOUBLE PRECISION, p66 DOUBLE PRECISION)`,
	}
	for _, query := range queries {
		if err := db.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	upMigration, err := os.ReadFile("../migrations/0182_create_blocked_audiences.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(string(upMigration)).Error; err != nil {
		t.Fatalf("apply blocked-audience migration: %v", err)
	}
	var indexCount int
	if err := db.Raw(`SELECT COUNT(*) FROM pg_indexes
		WHERE schemaname = current_schema()
		  AND tablename = 'blocked_audiences'
		  AND indexname = 'blocked_audiences_pkey'`).Scan(&indexCount).Error; err != nil {
		t.Fatal(err)
	}
	if indexCount != 1 {
		t.Fatalf("blocked-audience primary-key index count = %d, want 1", indexCount)
	}

	if err := db.Exec(`INSERT INTO audience_profiles (id, uid, phone_number, tags, color, normalized_score)
		VALUES (1, 'uid-1', '+989000000001', '{7}', 'white', 10),
		       (2, 'uid-2', '+989000000002', '{7}', 'white', 20),
		       (3, 'uid-3', '+989000000003', '{7}', 'white', 30)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO blocked_audiences (audience_id) VALUES (2)").Error; err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	audienceRepo := NewAudienceProfileRepository(db)
	standardRows, err := audienceRepo.SelectCampaignCandidates(ctx, models.AudienceProfileFilter{}, nil, 10)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := blockedAudienceTestIDs(standardRows), []int64{3, 1}; !reflect.DeepEqual(got, want) {
		t.Fatalf("standard candidate IDs = %v, want %v", got, want)
	}
	excelRows, err := audienceRepo.ByUIDs(ctx, []string{"uid-1", "uid-2", "uid-3"})
	if err != nil {
		t.Fatal(err)
	}
	sort.Slice(excelRows, func(i, j int) bool { return excelRows[i].ID < excelRows[j].ID })
	if got, want := blockedAudienceTestIDs(excelRows), []int64{1, 3}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Excel candidate IDs = %v, want %v", got, want)
	}
	persistedRows, err := audienceRepo.ByIDs(ctx, []int64{1, 2, 3})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := blockedAudienceTestIDs(persistedRows), []int64{1, 2, 3}; !reflect.DeepEqual(got, want) {
		t.Fatalf("persisted allocation IDs = %v, want unchanged IDs %v", got, want)
	}

	deliverable, err := audienceRepo.DeliverableByIDs(ctx, []int64{3, 2, 1})
	if err != nil || !reflect.DeepEqual(blockedAudienceTestIDs(deliverable), []int64{3, 1}) {
		t.Fatalf("reserved delivery IDs = %v, error %v", blockedAudienceTestIDs(deliverable), err)
	}

	smartRepo := NewSmartTargetingAudienceRepository(db)
	smartQuery := SmartTargetingAudienceQuery{
		BundleID: 99, Phase: SmartTargetingSelectionPhaseExecution,
		TagIDs: []int64{7}, ScoreClasses: []string{"A", "B", "C"},
	}
	capacity, err := smartRepo.CalculateCapacity(ctx, smartQuery)
	if err != nil {
		t.Fatal(err)
	}
	if capacity.RawUniqueCount != 2 || capacity.EligibleUniqueCount != 2 {
		t.Fatalf("Smart Targeting capacity = %#v, want raw and eligible counts of 2", capacity)
	}
	smartRows, err := smartRepo.SelectCandidates(ctx, smartQuery, 10)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := blockedAudienceTestIDs(smartRows), []int64{3, 1}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Smart Targeting candidate IDs = %v, want %v", got, want)
	}
	restrictedQuery := smartQuery
	restrictedQuery.ScoreClasses = []string{"C"}
	bounds, err := smartRepo.CalculateScoreBounds(ctx, restrictedQuery)
	if err != nil {
		t.Fatal(err)
	}
	if bounds.P33 == nil || bounds.P66 == nil {
		t.Fatalf("Smart Targeting bounds = %#v, want non-nil bounds", bounds)
	}
	perTagRows, err := smartRepo.SelectForTag(ctx, restrictedQuery, bounds, 7, nil, 10)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := blockedAudienceTestIDs(perTagRows), []int64{1}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Smart Targeting per-tag IDs = %v, want %v", got, want)
	}
	if err := db.Exec(`INSERT INTO audience_profiles (id, uid, phone_number, tags, color, normalized_score)
		VALUES (4, 'uid-4', '+989000000004', '{7}', 'white', 40),
		       (5, 'uid-5', '+989000000005', '{7}', 'white', NULL)`).Error; err != nil {
		t.Fatal(err)
	}
	allRows, err := smartRepo.SelectCandidates(ctx, smartQuery, 10)
	if err != nil || !reflect.DeepEqual(blockedAudienceTestIDs(allRows), []int64{4, 3, 1, 5}) {
		t.Fatalf("all-grade candidates = %v, error %v", blockedAudienceTestIDs(allRows), err)
	}

	if err := db.Exec(`INSERT INTO src_layer_all_stats VALUES ('all', 'all', 'all', 10, 30)`).Error; err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		classes []string
		want    []int64
	}{
		{[]string{"A"}, []int64{4}},
		{[]string{"B"}, []int64{3}},
		{[]string{"C"}, []int64{1}},
		{[]string{"A", "B"}, []int64{4, 3}},
		{[]string{"A", "C"}, []int64{4, 1}},
		{[]string{"B", "C"}, []int64{3, 1}},
	} {
		restrictedQuery.ScoreClasses = tc.classes
		bounds, err := smartRepo.CalculateScoreBounds(ctx, restrictedQuery)
		if err != nil || bounds.P33 == nil || bounds.P66 == nil || *bounds.P33 != 10 || *bounds.P66 != 30 {
			t.Fatalf("configured bounds = %#v, error %v", bounds, err)
		}
		rows, err := smartRepo.SelectCandidates(ctx, restrictedQuery, 10)
		if err != nil || !reflect.DeepEqual(blockedAudienceTestIDs(rows), tc.want) {
			t.Fatalf("classes %v candidates = %v, error %v, want %v", tc.classes, blockedAudienceTestIDs(rows), err, tc.want)
		}
		capacity, err := smartRepo.CalculateCapacity(ctx, restrictedQuery)
		if err != nil || capacity.EligibleUniqueCount != int64(len(tc.want)) {
			t.Fatalf("classes %v capacity = %#v, error %v", tc.classes, capacity, err)
		}
		rows, err = smartRepo.SelectForTag(ctx, restrictedQuery, bounds, 7, nil, 10)
		sort.Slice(rows, func(i, j int) bool { return rows[i].ID > rows[j].ID })
		if err != nil || !reflect.DeepEqual(blockedAudienceTestIDs(rows), tc.want) {
			t.Fatalf("classes %v per-tag = %v, error %v, want %v", tc.classes, blockedAudienceTestIDs(rows), err, tc.want)
		}
	}
	for _, update := range []string{
		`UPDATE src_layer_all_stats SET p33 = NULL`,
		`UPDATE src_layer_all_stats SET p33 = 40, p66 = 30`,
	} {
		if err := db.Exec(update).Error; err != nil {
			t.Fatal(err)
		}
		bounds, err := smartRepo.CalculateScoreBounds(ctx, restrictedQuery)
		if err != nil || bounds.P33 == nil || bounds.P66 == nil || *bounds.P33 != 10 || *bounds.P66 != 30 {
			t.Fatalf("fallback bounds = %#v, error %v", bounds, err)
		}
	}
	if err := db.Exec(`INSERT INTO src_layer_all_stats VALUES ('all', 'all', 'all', 1, 2)`).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := smartRepo.CalculateScoreBounds(ctx, restrictedQuery); err == nil {
		t.Fatal("duplicate global score thresholds must fail")
	}
	if _, err := smartRepo.CalculateCapacity(ctx, restrictedQuery); err == nil {
		t.Fatal("duplicate global score thresholds must fail capacity")
	}
	if _, err := smartRepo.SelectCandidates(ctx, restrictedQuery, 10); err == nil {
		t.Fatal("duplicate global score thresholds must fail selection")
	}

	for _, testCase := range []struct {
		audienceID int64
		want       int64
	}{{audienceID: 1, want: 0}, {audienceID: 2, want: 1}} {
		var conflicts int64
		if err := db.Raw(executionReservationAvailabilityQuery,
			pq.Int64Array{testCase.audienceID}, pq.Int64Array{7}, pq.Int64Array{7},
			true, pq.StringArray{}, int64(99), int64(99), int64(99), int64(99),
		).Scan(&conflicts).Error; err != nil {
			t.Fatal(err)
		}
		if conflicts != testCase.want {
			t.Fatalf("execution reservation conflicts for audience %d = %d, want %d", testCase.audienceID, conflicts, testCase.want)
		}
	}

	t.Run("Test reservation uses preview attributes and current exclusions", func(t *testing.T) {
		if err := db.Exec(`CREATE TABLE campaign_targeting_test_sample_selections
			(id bigint PRIMARY KEY, campaign_id bigint, bundle_id bigint, generation bigint, effective_audience_count bigint);
			CREATE TABLE campaign_targeting_test_sample_selection_members
			(id bigint PRIMARY KEY, selection_id bigint, audience_id bigint, selection_order bigint, assigned_tag_id bigint);
			ALTER TABLE campaign_targeting_test_sample_reservations
				ADD id bigserial PRIMARY KEY, ADD selection_id bigint, ADD created_at timestamptz,
				ADD released_at timestamptz, ADD materialized_at timestamptz;
			INSERT INTO campaign_targeting_test_sample_selections VALUES (11, 12, 99, 1, 2);
			INSERT INTO campaign_targeting_test_sample_selection_members VALUES (1, 11, 1, 0, 7), (2, 11, 2, 1, 7);`).Error; err != nil {
			t.Fatal(err)
		}
		bundleID, selectionID := uint(99), int64(11)
		campaign := &models.Campaign{ID: 12, BundleID: &bundleID, SmartTargetingTestSamplingGeneration: 1, ActiveSmartTargetingTestSelectionID: &selectionID}
		repo := NewCampaignTargetingTestSampleSelectionRepository(db)
		reserve := func() error {
			return WithTransaction(ctx, db, func(txCtx context.Context) error { return repo.ReserveForCampaign(txCtx, campaign) })
		}
		check := func(wantErr error, wantRows int64) {
			t.Helper()
			if err := reserve(); !errors.Is(err, wantErr) {
				t.Fatalf("reserve error = %v, want %v", err, wantErr)
			}
			var count int64
			if err := db.Table("campaign_targeting_test_sample_reservations").Where("selection_id = ?", selectionID).Count(&count).Error; err != nil || count != wantRows {
				t.Fatalf("reservation count=%d, error=%v, want %d", count, err, wantRows)
			}
		}
		check(ErrSmartTargetingTestSelectionConflict, 0)
		if err := db.Exec("DELETE FROM blocked_audiences WHERE audience_id=2; INSERT INTO bundle_audience_exclusions VALUES (99,1)").Error; err != nil {
			t.Fatal(err)
		}
		check(ErrSmartTargetingTestSelectionConflict, 0)
		if err := db.Exec("UPDATE bundle_audience_exclusions SET bundle_id=101; UPDATE audience_profiles SET tags='{}' WHERE id=2").Error; err != nil {
			t.Fatal(err)
		}
		check(nil, 2)
		check(nil, 2)
	})

	downMigration, err := os.ReadFile("../migrations/0182_create_blocked_audiences_down.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(string(downMigration)).Error; err != nil {
		t.Fatalf("roll back blocked-audience migration: %v", err)
	}
	var tableCount int
	if err := db.Raw(`SELECT COUNT(*) FROM information_schema.tables
		WHERE table_schema = current_schema() AND table_name = 'blocked_audiences'`).Scan(&tableCount).Error; err != nil {
		t.Fatal(err)
	}
	if tableCount != 0 {
		t.Fatal("blocked_audiences still exists after rollback")
	}
}

func blockedAudienceTestIDs(rows []*models.AudienceProfile) []int64 {
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	return ids
}
