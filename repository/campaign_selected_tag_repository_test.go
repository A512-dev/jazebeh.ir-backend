package repository

import (
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestSmartTagOrderAllowlist(t *testing.T) {
	tests := []struct {
		sortBy    string
		direction string
		want      string
	}{
		{"database_order", "asc", "available_tags.tag_id ASC"},
		{"tag_capacity", "desc", "available_tags.tag_audience_count DESC NULLS LAST, available_tags.bundle_persona_fit_score DESC NULLS LAST, available_tags.tag_id ASC"},
		{"tag_capacity", "asc", "available_tags.tag_audience_count ASC NULLS LAST, available_tags.bundle_persona_fit_score DESC NULLS LAST, available_tags.tag_id ASC"},
		{"bundle_persona_fit_score", "asc", "available_tags.bundle_persona_fit_score ASC NULLS LAST, available_tags.tag_id ASC"},
		{"test_phase_avg_ctr", "desc", "tag_test_summary.test_phase_avg_ctr DESC NULLS LAST, available_tags.bundle_persona_fit_score DESC NULLS LAST, available_tags.tag_id ASC"},
		{"test_phase_avg_ctr", "asc", "tag_test_summary.test_phase_avg_ctr ASC NULLS LAST, available_tags.bundle_persona_fit_score DESC NULLS LAST, available_tags.tag_id ASC"},
		{"overall_avg_ctr", "desc", "tag_overall_summary.overall_avg_ctr DESC NULLS LAST, available_tags.bundle_persona_fit_score DESC NULLS LAST, available_tags.tag_id ASC"},
		{
			"execution_default",
			"desc",
			"tag_test_summary.test_phase_avg_ctr DESC NULLS LAST,\navailable_tags.bundle_persona_fit_score DESC NULLS LAST,\navailable_tags.tag_id ASC",
		},
	}
	for _, tt := range tests {
		got, err := smartTagOrder(tt.sortBy, tt.direction)
		if err != nil || got != tt.want {
			t.Fatalf("smartTagOrder(%q, %q) = %q, %v; want %q", tt.sortBy, tt.direction, got, err, tt.want)
		}
	}
	if _, err := smartTagOrder("tags.id; DROP TABLE tags", "asc"); err == nil {
		t.Fatal("expected arbitrary sort expression to be rejected")
	}
	if _, err := smartTagOrder("tag_capacity", "sideways"); err == nil {
		t.Fatal("expected invalid direction to be rejected")
	}
}

func TestEscapeLike(t *testing.T) {
	if got, want := escapeLike(`50%_off\today`), `50\%\_off\\today`; got != want {
		t.Fatalf("escapeLike() = %q, want %q", got, want)
	}
}

func TestAvailableSmartTagsQueryPrefersScoreSnapshotWithCatalogFallback(t *testing.T) {
	db, err := gorm.Open(postgres.New(postgres.Config{
		DSN: "host=localhost user=test dbname=test sslmode=disable",
	}), &gorm.Config{DryRun: true, DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("open dry-run database: %v", err)
	}

	var rows []uint
	statement := availableSmartTagsQuery(db, 42).
		Select("available_tags.tag_id").
		Find(&rows).Statement
	if statement.Error != nil {
		t.Fatalf("build available-tag query: %v", statement.Error)
	}
	sql := statement.SQL.String()
	for _, fragment := range []string{
		"FROM current_bundle_tag_scores AS scores",
		"JOIN tags AS scored_tags",
		"scored_tags.is_active = TRUE",
		"COALESCE(scored_tags.name, '') AS tag_name",
		"scored_tags.display_title AS tag_display_title",
		"scored_tags.audience_persona AS tag_audience_persona",
		"scored_tags.audience_count AS tag_audience_count",
		"scores.bundle_fit_score AS bundle_persona_fit_score",
		"scores.evaluation_run_id",
		"UNION ALL",
		"FROM tags",
		"NOT EXISTS",
		"FROM current_bundle_tag_scores AS existing_scores",
		"existing_tags.is_active = TRUE",
	} {
		if !strings.Contains(sql, fragment) {
			t.Fatalf("available-tag query does not contain %q:\n%s", fragment, sql)
		}
	}
	for _, staleSnapshotColumn := range []string{
		"tag_name_snapshot",
		"tag_display_title_snapshot",
		"tag_persona_snapshot",
		"tag_audience_count_snapshot",
	} {
		if strings.Contains(sql, staleSnapshotColumn) {
			t.Fatalf("available-tag query still projects snapshot metadata %q:\n%s", staleSnapshotColumn, sql)
		}
	}
	if got, want := len(statement.Vars), 2; got != want {
		t.Fatalf("bundle bind count = %d, want %d", got, want)
	}
	for i, variable := range statement.Vars {
		if variable != uint(42) {
			t.Fatalf("bundle bind %d = %#v, want 42", i, variable)
		}
	}
}

func TestBaseAvailableSmartTagsQueryReadsMaterializedTestPerformance(t *testing.T) {
	db, err := gorm.Open(postgres.New(postgres.Config{
		DSN: "host=localhost user=test dbname=test sslmode=disable",
	}), &gorm.Config{DryRun: true, DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("open dry-run database: %v", err)
	}
	repo := &CampaignSelectedTagRepositoryImpl{db: db}

	var rows []uint
	statement := repo.baseAvailableQuery(t.Context(), 42, "", nil, nil, nil, nil).
		Select("available_tags.tag_id").
		Order("tag_test_summary.test_phase_avg_ctr DESC NULLS LAST").
		Find(&rows).Statement
	if statement.Error != nil {
		t.Fatalf("build materialized tag-performance query: %v", statement.Error)
	}
	sql := statement.SQL.String()
	for _, fragment := range []string{
		"LEFT JOIN tag_test_phase_performance_summaries AS tag_test_summary",
		"LEFT JOIN tag_overall_performance_summaries AS tag_overall_summary",
		"tag_test_summary.bundle_id = $3",
		"tag_overall_summary.bundle_id = $4",
		"tag_overall_summary.tag_id = available_tags.tag_id",
		"ORDER BY tag_test_summary.test_phase_avg_ctr DESC NULLS LAST",
	} {
		if !strings.Contains(sql, fragment) {
			t.Fatalf("materialized tag-performance query does not contain %q:\n%s", fragment, sql)
		}
	}
}

func TestBaseAvailableSmartTagsQueryFiltersCapacityStrictly(t *testing.T) {
	db, err := gorm.Open(postgres.New(postgres.Config{
		DSN: "host=localhost user=test dbname=test sslmode=disable",
	}), &gorm.Config{DryRun: true, DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("open dry-run database: %v", err)
	}
	repo := &CampaignSelectedTagRepositoryImpl{db: db}
	capacity := int64(100)
	var rows []uint
	statement := repo.baseAvailableQuery(t.Context(), 42, "", &capacity, nil, nil, nil).
		Select("available_tags.tag_id").
		Find(&rows).Statement
	if statement.Error != nil {
		t.Fatalf("build capacity-filtered tag query: %v", statement.Error)
	}
	if !strings.Contains(statement.SQL.String(), "available_tags.tag_audience_count > $5") {
		t.Fatalf("capacity query is not strict-greater-than:\n%s", statement.SQL.String())
	}
	if got, want := statement.Vars[len(statement.Vars)-1], capacity; got != want {
		t.Fatalf("capacity bind = %#v, want %d", got, want)
	}
}

func TestCampaignSelectedTagSummaryUsesLiveTagCapacity(t *testing.T) {
	db, err := gorm.Open(postgres.New(postgres.Config{
		DSN: "host=localhost user=test dbname=test sslmode=disable",
	}), &gorm.Config{DryRun: true, DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("open dry-run database: %v", err)
	}

	var rows []struct {
		SelectedTagCount    int64
		SelectedRawCapacity int64
	}
	statement := campaignSelectedTagSummaryQuery(db, 77).Find(&rows).Statement
	if statement.Error != nil {
		t.Fatalf("build selected-tag summary query: %v", statement.Error)
	}
	sql := statement.SQL.String()
	for _, fragment := range []string{
		"FROM campaign_selected_tags AS selected",
		"LEFT JOIN tags AS live_tags ON live_tags.id = selected.tag_id",
		"live_tags.is_active = TRUE",
		"scores.bundle_id = selected.bundle_id AND scores.tag_id = selected.tag_id",
		"scored_tags.is_active = TRUE",
		"COALESCE(SUM(live_tags.audience_count), 0) AS selected_raw_capacity",
		"selected.campaign_id = $1",
	} {
		if !strings.Contains(sql, fragment) {
			t.Fatalf("selected-tag summary query does not contain %q:\n%s", fragment, sql)
		}
	}
	if strings.Contains(sql, "tag_audience_count_snapshot") {
		t.Fatalf("selected-tag summary query still sums the selection snapshot:\n%s", sql)
	}
	if got, want := len(statement.Vars), 1; got != want {
		t.Fatalf("summary bind count = %d, want %d", got, want)
	}
	if got, want := statement.Vars[0], uint(77); got != want {
		t.Fatalf("summary campaign bind = %#v, want %d", got, want)
	}
}

func TestCampaignTestPerformanceJoinIsBundleScoped(t *testing.T) {
	db, err := gorm.Open(postgres.New(postgres.Config{
		DSN: "host=localhost user=test dbname=test sslmode=disable",
	}), &gorm.Config{DryRun: true, DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("open dry-run database: %v", err)
	}
	repo := &CampaignSelectedTagRepositoryImpl{db: db}

	var rows []uint
	statement := applyCampaignTestPerformance(repo.baseAvailableQuery(t.Context(), 42, "", nil, nil, nil, nil), 77, 42).
		Select("available_tags.tag_id").
		Find(&rows).Statement
	if statement.Error != nil {
		t.Fatalf("build Campaign tag-performance query: %v", statement.Error)
	}
	sql := statement.SQL.String()
	for _, fragment := range []string{
		"campaign_test_performance.campaign_id = $5",
		"campaign_test_performance.bundle_id = $6",
		"campaign_test_performance.tag_id = available_tags.tag_id",
		"campaign_test_performance.phase_type = 'test'",
	} {
		if !strings.Contains(sql, fragment) {
			t.Fatalf("Campaign tag-performance query does not contain %q:\n%s", fragment, sql)
		}
	}
}

func TestListAvailableProjectsSchedulerRuntimeUsedInBundleFlag(t *testing.T) {
	db, err := gorm.Open(postgres.New(postgres.Config{
		DSN: "host=localhost user=test dbname=test sslmode=disable",
	}), &gorm.Config{DryRun: true, DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("open dry-run database: %v", err)
	}
	repo := &CampaignSelectedTagRepositoryImpl{db: db}

	var rows []*models.SmartTargetingTagRow
	statement := repo.listAvailableRowsQuery(t.Context(), 42, 77, "", nil, nil, nil, nil, "available_tags.tag_id ASC", false).
		Limit(20).
		Find(&rows).Statement
	if statement.Error != nil {
		t.Fatalf("build available-tag query: %v", statement.Error)
	}
	sql := statement.SQL.String()
	for _, fragment := range []string{
		"campaign_audience_tag_attributions AS attribution",
		"JOIN campaigns AS attributed_campaign",
		"attributed_campaign.bundle_id = attribution.bundle_id",
		"attribution.assigned_tag_id = available_tags.tag_id",
		"attributed_campaign.status IN ('running', 'interrupted', 'executed', 'expired')",
		"AS used_in_bundle",
	} {
		if !strings.Contains(sql, fragment) {
			t.Fatalf("used-in-bundle projection does not contain %q:\n%s", fragment, sql)
		}
	}
	if strings.Contains(sql, "attribution.phase_type") {
		t.Fatalf("used-in-bundle projection must count both phases:\n%s", sql)
	}
}

func TestBuildCampaignSelectedTagRowsPreservesRequestOrder(t *testing.T) {
	now := time.Date(2026, time.August, 9, 12, 0, 0, 0, time.UTC)
	measuredCTR := 0.08
	overallCTR := 0.11
	snapshots := []campaignSelectedTagSnapshot{
		{TagID: 2},
		{TagID: 5, TestPhaseAvgCTR: &measuredCTR, OverallAvgCTR: &overallCTR},
		{TagID: 9},
	}

	rows, err := buildCampaignSelectedTagRows(17, 3, 7, []uint{9, 2, 5}, snapshots, now)
	if err != nil {
		t.Fatalf("build selected-tag rows: %v", err)
	}
	gotIDs := make([]uint, 0, len(rows))
	gotPositions := make([]int, 0, len(rows))
	for _, row := range rows {
		gotIDs = append(gotIDs, row.TagID)
		gotPositions = append(gotPositions, row.SelectionOrder)
	}
	if want := []uint{9, 2, 5}; !reflect.DeepEqual(gotIDs, want) {
		t.Fatalf("persisted tag IDs = %v, want %v", gotIDs, want)
	}
	if want := []int{0, 1, 2}; !reflect.DeepEqual(gotPositions, want) {
		t.Fatalf("selection positions = %v, want %v", gotPositions, want)
	}
	if rows[2].TestPhaseAvgCTRSnapshot == nil || *rows[2].TestPhaseAvgCTRSnapshot != measuredCTR {
		t.Fatalf("tag 5 Test CTR snapshot = %v, want %v", rows[2].TestPhaseAvgCTRSnapshot, measuredCTR)
	}
	if rows[2].OverallAvgCTRSnapshot == nil || *rows[2].OverallAvgCTRSnapshot != overallCTR {
		t.Fatalf("tag 5 overall CTR snapshot = %v, want %v", rows[2].OverallAvgCTRSnapshot, overallCTR)
	}

	if _, err := buildCampaignSelectedTagRows(17, 3, 7, []uint{9, 4}, snapshots, now); !errors.Is(err, ErrInvalidCampaignSelectedTags) {
		t.Fatalf("missing snapshot error = %v, want ErrInvalidCampaignSelectedTags", err)
	}
}

func TestOrderedCampaignSelectedTagsQueryUsesPersistedOrder(t *testing.T) {
	db, err := gorm.Open(postgres.New(postgres.Config{
		DSN: "host=localhost user=test dbname=test sslmode=disable",
	}), &gorm.Config{DryRun: true, DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("open dry-run database: %v", err)
	}

	var rows []*models.CampaignSelectedTag
	statement := orderedCampaignSelectedTagsQuery(db, 17).Find(&rows).Statement
	if statement.Error != nil {
		t.Fatalf("build ordered selected-tag query: %v", statement.Error)
	}
	if sql := statement.SQL.String(); !strings.Contains(sql, "ORDER BY selection_order ASC, id ASC") {
		t.Fatalf("selected-tag query does not preserve persisted order:\n%s", sql)
	}
}

func TestSameOrderedCampaignSelectedTags(t *testing.T) {
	current := []*models.CampaignSelectedTag{
		{TagID: 9, SelectionOrder: 0},
		{TagID: 2, SelectionOrder: 1},
		{TagID: 5, SelectionOrder: 2},
	}
	if !sameOrderedCampaignSelectedTags(current, []uint{9, 2, 5}) {
		t.Fatal("identical ordered selection must be treated as unchanged")
	}
	if sameOrderedCampaignSelectedTags(current, []uint{2, 9, 5}) {
		t.Fatal("reordered selection must be treated as changed")
	}
	if sameOrderedCampaignSelectedTags(current, []uint{9, 2}) {
		t.Fatal("shorter selection must be treated as changed")
	}
	current[1].SelectionOrder = 7
	if sameOrderedCampaignSelectedTags(current, []uint{9, 2, 5}) {
		t.Fatal("invalid persisted positions must not bypass replacement")
	}
}

func TestListAvailableRowsQueryProjectsCampaignSelectionState(t *testing.T) {
	db, err := gorm.Open(postgres.New(postgres.Config{
		DSN: "host=localhost user=test dbname=test sslmode=disable",
	}), &gorm.Config{DryRun: true, DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("open dry-run database: %v", err)
	}
	repo := &CampaignSelectedTagRepositoryImpl{db: db}

	var rows []*models.SmartTargetingTagRow
	statement := repo.listAvailableRowsQuery(t.Context(), 42, 77, "", nil, nil, nil, nil, "available_tags.tag_id ASC", false).
		Find(&rows).Statement
	if statement.Error != nil {
		t.Fatalf("build campaign-aware available-tag query: %v", statement.Error)
	}
	sql := statement.SQL.String()
	for _, fragment := range []string{
		"FROM campaign_selected_tags AS campaign_selection",
		"campaign_selection.campaign_id = $2",
		"campaign_selection.bundle_id = $3",
		") AS selected,",
		") AS used_in_campaign,",
		"campaign_attribution.campaign_id = $6",
		"campaign_attribution.bundle_id = $7",
		"campaign_attribution.assigned_tag_id = available_tags.tag_id",
		") AS attributed_audience_count",
	} {
		if !strings.Contains(sql, fragment) {
			t.Fatalf("campaign-aware projection does not contain %q:\n%s", fragment, sql)
		}
	}
	if strings.Contains(sql, "campaign_attribution.phase_type") {
		t.Fatalf("attribution count must include both Test and Execution phases:\n%s", sql)
	}
	if strings.Contains(sql, "WHERE EXISTS") {
		t.Fatalf("selection filter was applied without used_in_campaign:\n%s", sql)
	}
}

func TestListAvailableRowsQueryFiltersSelectionBeforePagination(t *testing.T) {
	db, err := gorm.Open(postgres.New(postgres.Config{
		DSN: "host=localhost user=test dbname=test sslmode=disable",
	}), &gorm.Config{DryRun: true, DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("open dry-run database: %v", err)
	}
	repo := &CampaignSelectedTagRepositoryImpl{db: db}

	var rows []*models.SmartTargetingTagRow
	statement := repo.listAvailableRowsQuery(t.Context(), 42, 77, "", nil, nil, nil, nil, "available_tags.tag_id ASC", true).
		Limit(20).
		Offset(40).
		Find(&rows).Statement
	if statement.Error != nil {
		t.Fatalf("build campaign-filtered available-tag query: %v", statement.Error)
	}
	sql := statement.SQL.String()
	for _, fragment := range []string{
		"WHERE EXISTS (",
		"campaign_selection.campaign_id = $15",
		"campaign_selection.bundle_id = $16",
	} {
		if !strings.Contains(sql, fragment) {
			t.Fatalf("campaign-filtered query does not contain %q:\n%s", fragment, sql)
		}
	}
	filterIndex := strings.Index(sql, "WHERE EXISTS")
	if orderIndex := strings.Index(sql, "ORDER BY"); orderIndex < filterIndex {
		t.Fatalf("selection filter must apply before ordering and pagination:\n%s", sql)
	}
	if limitIndex := strings.Index(sql, "LIMIT $17"); limitIndex < filterIndex {
		t.Fatalf("selection filter must apply before LIMIT:\n%s", sql)
	}
	wantVars := []any{
		uint(42), uint(77),
		uint(42), uint(77),
		uint(42), uint(77),
		uint(42), uint(42), uint(42), uint(42), uint(42),
		uint(77), uint(42),
		uint(42),
		uint(77), uint(42),
		20, 40,
	}
	if !reflect.DeepEqual(statement.Vars, wantVars) {
		t.Fatalf("campaign-filtered binds = %#v, want %#v", statement.Vars, wantVars)
	}
}

func TestApplyCampaignSelectionFilterSkipsCountQueryWithoutFlag(t *testing.T) {
	db, err := gorm.Open(postgres.New(postgres.Config{
		DSN: "host=localhost user=test dbname=test sslmode=disable",
	}), &gorm.Config{DryRun: true, DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("open dry-run database: %v", err)
	}
	repo := &CampaignSelectedTagRepositoryImpl{db: db}

	var total int64
	unfiltered := applyCampaignSelectionFilter(repo.baseAvailableQuery(t.Context(), 42, "", nil, nil, nil, nil), 77, 42, false).
		Count(&total).Statement
	if unfiltered.Error != nil {
		t.Fatalf("build unfiltered count query: %v", unfiltered.Error)
	}
	if strings.Contains(unfiltered.SQL.String(), "campaign_selected_tags") {
		t.Fatalf("count query applied the selection filter without used_in_campaign:\n%s", unfiltered.SQL.String())
	}
	if want := []any{uint(42), uint(42), uint(42), uint(42)}; !reflect.DeepEqual(unfiltered.Vars, want) {
		t.Fatalf("unfiltered count binds = %#v, want %#v", unfiltered.Vars, want)
	}

	filtered := applyCampaignSelectionFilter(repo.baseAvailableQuery(t.Context(), 42, "", nil, nil, nil, nil), 77, 42, true).
		Count(&total).Statement
	if filtered.Error != nil {
		t.Fatalf("build filtered count query: %v", filtered.Error)
	}
	sql := filtered.SQL.String()
	for _, fragment := range []string{
		"FROM campaign_selected_tags AS campaign_selection",
		"campaign_selection.campaign_id = $5",
		"campaign_selection.bundle_id = $6",
		"campaign_selection.tag_id = available_tags.tag_id",
	} {
		if !strings.Contains(sql, fragment) {
			t.Fatalf("filtered count query does not contain %q:\n%s", fragment, sql)
		}
	}
	if want := []any{uint(42), uint(42), uint(42), uint(42), uint(77), uint(42)}; !reflect.DeepEqual(filtered.Vars, want) {
		t.Fatalf("filtered count binds = %#v, want %#v", filtered.Vars, want)
	}
}

func TestAutoSelectEligibleTagsPostgres(t *testing.T) {
	dsn := os.Getenv("YAMATA_TAG_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("YAMATA_TAG_TEST_POSTGRES_DSN is not set")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	// Temporary relations are local to the transaction's connection.
	if err := tx.Exec(`
CREATE TEMP TABLE tags(id int,name text,display_title text,audience_persona text,audience_count bigint,is_active bool);
CREATE TEMP TABLE current_bundle_tag_scores(tag_id int,bundle_id int,bundle_fit_score numeric,evaluation_run_id bigint,fit_level text,relation_type text,reason text);
CREATE TEMP TABLE tag_test_phase_performance_summaries(bundle_id int,tag_id int,test_phase_avg_ctr numeric);
CREATE TEMP TABLE tag_overall_performance_summaries(bundle_id int,tag_id int,overall_avg_ctr numeric);
CREATE TEMP TABLE campaign_selected_tags(bundle_id int,campaign_id int,tag_id int);
CREATE TEMP TABLE bundle_action_tag_metrics(bundle_id int,tag_id int);
INSERT INTO tags SELECT id,'example',NULL,NULL,CASE WHEN id=6 THEN 100 ELSE 6717 END,true FROM generate_series(1,7) id;
INSERT INTO current_bundle_tag_scores(tag_id,bundle_id,bundle_fit_score)
 VALUES(1,1,6),(2,1,92),(3,1,96),(4,1,94),(5,1,99),(6,1,100),(7,1,5);
INSERT INTO tag_test_phase_performance_summaries SELECT 1,id,CASE WHEN id=3 THEN 0.1 ELSE 0.2 END FROM generate_series(1,7) id;
INSERT INTO tag_overall_performance_summaries SELECT 1,id,CASE WHEN id=4 THEN 0.1 ELSE 0.2 END FROM generate_series(1,7) id;
INSERT INTO campaign_selected_tags SELECT 1,42,id FROM generate_series(1,7) id WHERE id<>5;
`).Error; err != nil {
		t.Fatal(err)
	}
	repo := &CampaignSelectedTagRepositoryImpl{db: tx}
	capacity, fit, ctr := int64(100), 6.0, 0.2
	ids, err := repo.ListAvailableTagIDs(t.Context(), 1, 42, "", "tag_capacity", "asc", &capacity, &fit, &ctr, &ctr, true, 2)
	if err != nil || !reflect.DeepEqual(ids, []uint{2, 1}) {
		t.Fatalf("auto-selected %v, want [2 1]: %v", ids, err)
	}
}
