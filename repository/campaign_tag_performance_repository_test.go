package repository

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func newCampaignTagPerformanceDryRunDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(postgres.New(postgres.Config{
		DSN: "host=localhost user=test dbname=test sslmode=disable",
	}), &gorm.Config{DryRun: true, DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("open dry-run database: %v", err)
	}
	return db
}

func TestCampaignTagPerformanceOrderAllowlist(t *testing.T) {
	tests := []struct {
		sortBy    string
		direction string
		want      string
	}{
		{"", "", "selected.tag_id ASC"},
		{"tag_id", "asc", "selected.tag_id ASC"},
		{"tag_id", "DESC", "selected.tag_id DESC"},
		{"tag_capacity", "desc", "COALESCE(\n\t\tselected.tag_audience_count_snapshot,\n\t\ttag.audience_count\n\t) DESC NULLS LAST, selected.tag_id ASC"},
		{"bundle_persona_fit_score", "asc", "COALESCE(scores.bundle_fit_score, selected.bundle_persona_fit_score_snapshot) ASC NULLS LAST, selected.tag_id ASC"},
		{"selected_count", "desc", "ctr.selected_count DESC NULLS LAST, selected.tag_id ASC"},
		{"sent_count", "desc", "ctr.sent_count DESC NULLS LAST, selected.tag_id ASC"},
		{"delivered_count", "desc", "ctr.delivered_count DESC NULLS LAST, selected.tag_id ASC"},
		{"click_count", "desc", "ctr.click_count DESC NULLS LAST, selected.tag_id ASC"},
		{"campaign_ctr", "desc", "ctr.test_campaign_ctr DESC NULLS LAST, selected.tag_id ASC"},
		{"action_count", "desc", "atr.action_count DESC NULLS LAST, selected.tag_id ASC"},
		{"eligible_delivered_count", "desc", "atr.eligible_delivered_count DESC NULLS LAST, selected.tag_id ASC"},
		{"campaign_atr", "desc", "atr.campaign_atr DESC NULLS LAST, selected.tag_id ASC"},
	}
	for _, tt := range tests {
		got, err := campaignTagPerformanceOrder(tt.sortBy, tt.direction)
		if err != nil || got != tt.want {
			t.Fatalf("campaignTagPerformanceOrder(%q, %q) = %q, %v; want %q", tt.sortBy, tt.direction, got, err, tt.want)
		}
	}
	for _, bad := range []struct{ sortBy, direction string }{
		{"tags.id; DROP TABLE tags", "asc"},
		{"tag_name", "asc"},
		{"campaign_ctr", "sideways"},
	} {
		if _, err := campaignTagPerformanceOrder(bad.sortBy, bad.direction); !errors.Is(err, ErrInvalidCampaignTagPerformanceSort) {
			t.Fatalf("campaignTagPerformanceOrder(%q, %q) error = %v, want ErrInvalidCampaignTagPerformanceSort", bad.sortBy, bad.direction, err)
		}
	}
}

func TestCampaignTagPerformanceListQueryUsesSelectedTagsAndCampaignPhase(t *testing.T) {
	db := newCampaignTagPerformanceDryRunDB(t)
	repo := &CampaignTagPerformanceRepositoryImpl{db: db}
	query := CampaignTagPerformanceQuery{
		BundleID:   551,
		CampaignID: 1001,
		PhaseType:  models.CampaignPhaseExecution,
		SortBy:     "campaign_ctr",
	}
	order, err := campaignTagPerformanceOrder(query.SortBy, "desc")
	if err != nil {
		t.Fatal(err)
	}

	var rows []*models.CampaignTagPerformanceRow
	statement := repo.listCampaignTagPerformanceRowsQuery(context.Background(), query, order).
		Limit(20).
		Find(&rows).Statement
	if statement.Error != nil {
		t.Fatalf("build report query: %v", statement.Error)
	}
	sql := statement.SQL.String()
	for _, fragment := range []string{
		"FROM campaign_selected_tags AS selected",
		"LEFT JOIN tags AS tag ON tag.id = selected.tag_id",
		"LEFT JOIN campaign_tag_test_performances AS ctr",
		"ctr.campaign_id = selected.campaign_id",
		"ctr.bundle_id = selected.bundle_id",
		"ctr.tag_id = selected.tag_id",
		"ctr.phase_type = $1",
		"LEFT JOIN campaign_tag_action_metrics AS atr",
		"atr.bundle_id = selected.bundle_id",
		"atr.campaign_id = selected.campaign_id",
		"atr.tag_id = selected.tag_id",
		"FROM campaign_audience_tag_attributions",
		"GROUP BY assigned_tag_id",
		"attribution.assigned_tag_id = selected.tag_id",
		"AS attributed_audience_count",
		"AS campaign_ctr",
		"AS ctr_updated_at",
		"atr.campaign_atr",
		"AS atr_updated_at",
		"selected.campaign_id = $4 AND selected.bundle_id = $5",
		"ORDER BY ctr.test_campaign_ctr DESC NULLS LAST, selected.tag_id ASC",
		"LIMIT $6",
	} {
		if !strings.Contains(sql, fragment) {
			t.Fatalf("report query does not contain %q:\n%s", fragment, sql)
		}
	}
	if !strings.Contains(sql, "current_bundle_tag_scores") || strings.Contains(sql, "is_active") {
		t.Fatalf("report query must join current evaluation without filtering tag activation:\n%s", sql)
	}
	// The phase bind must carry the resolved campaign phase, not a literal.
	if got, want := len(statement.Vars), 6; got != want {
		t.Fatalf("report bind count = %d, want %d (%#v)", got, want, statement.Vars)
	}
	if got, want := statement.Vars[0], models.CampaignPhaseExecution; got != want {
		t.Fatalf("phase bind = %#v, want %#v", got, want)
	}
	if got, want := statement.Vars[1], uint(1001); got != want {
		t.Fatalf("attribution campaign bind = %#v, want %d", got, want)
	}
	if got, want := statement.Vars[2], uint(551); got != want {
		t.Fatalf("attribution bundle bind = %#v, want %d", got, want)
	}
	if got, want := statement.Vars[3], uint(1001); got != want {
		t.Fatalf("selected campaign bind = %#v, want %d", got, want)
	}
	if got, want := statement.Vars[4], uint(551); got != want {
		t.Fatalf("selected bundle bind = %#v, want %d", got, want)
	}
	if got, want := statement.Vars[5], 20; got != want {
		t.Fatalf("limit bind = %#v, want %d", got, want)
	}
}

func TestCampaignTagPerformanceCountQueryPrunesUnusedJoins(t *testing.T) {
	db := newCampaignTagPerformanceDryRunDB(t)
	repo := &CampaignTagPerformanceRepositoryImpl{db: db}
	base := CampaignTagPerformanceQuery{BundleID: 551, CampaignID: 1001, PhaseType: models.CampaignPhaseTest}

	cases := []struct {
		name        string
		mutate      func(*CampaignTagPerformanceQuery)
		want        []string
		notContains []string
		wantBinds   int
	}{
		{
			name:        "no filters",
			want:        []string{"FROM campaign_selected_tags AS selected", "WHERE selected.campaign_id = $1 AND selected.bundle_id = $2"},
			notContains: []string{"LEFT JOIN"},
			wantBinds:   2,
		},
		{
			name:        "search only",
			mutate:      func(q *CampaignTagPerformanceQuery) { q.Search = "sport" },
			want:        []string{"LEFT JOIN tags AS tag", "ILIKE", "ESCAPE"},
			notContains: []string{"campaign_tag_test_performances", "campaign_tag_action_metrics"},
			wantBinds:   4,
		},
		{
			name:        "ctr filter",
			mutate:      func(q *CampaignTagPerformanceQuery) { v := 0.05; q.MinCampaignCTR = &v },
			want:        []string{"LEFT JOIN campaign_tag_test_performances AS ctr", "ctr.test_campaign_ctr >= $4"},
			notContains: []string{"campaign_tag_action_metrics", "LEFT JOIN tags AS tag"},
			wantBinds:   4,
		},
		{
			name:        "atr filter",
			mutate:      func(q *CampaignTagPerformanceQuery) { v := 0.01; q.MinCampaignATR = &v },
			want:        []string{"LEFT JOIN campaign_tag_action_metrics AS atr", "atr.campaign_atr >= $3"},
			notContains: []string{"campaign_tag_test_performances", "LEFT JOIN tags AS tag"},
			wantBinds:   3,
		},
		{
			name: "capacity and persona fit",
			mutate: func(q *CampaignTagPerformanceQuery) {
				capacity := int64(1000)
				fit := 80.0
				q.Capacity = &capacity
				q.MinBundlePersonaFitScore = &fit
			},
			want:        []string{"LEFT JOIN tags AS tag", "tag_audience_count_snapshot", "> $3", "bundle_persona_fit_score_snapshot) >= $4"},
			notContains: []string{"campaign_tag_test_performances", "campaign_tag_action_metrics"},
			wantBinds:   4,
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			query := base
			if tt.mutate != nil {
				tt.mutate(&query)
			}
			var total int64
			statement := repo.countCampaignTagPerformanceQuery(context.Background(), query).Count(&total).Statement
			if statement.Error != nil {
				t.Fatalf("build count query: %v", statement.Error)
			}
			sql := statement.SQL.String()
			for _, fragment := range tt.want {
				if !strings.Contains(sql, fragment) {
					t.Fatalf("count query does not contain %q:\n%s", fragment, sql)
				}
			}
			for _, fragment := range tt.notContains {
				if strings.Contains(sql, fragment) {
					t.Fatalf("count query should not contain %q:\n%s", fragment, sql)
				}
			}
			if got := len(statement.Vars); got != tt.wantBinds {
				t.Fatalf("count bind count = %d, want %d (%#v)", got, tt.wantBinds, statement.Vars)
			}
		})
	}
}

func TestCampaignTagPerformanceRejectsInvalidPhaseAndSort(t *testing.T) {
	db := newCampaignTagPerformanceDryRunDB(t)
	repo := &CampaignTagPerformanceRepositoryImpl{db: db}

	if _, _, err := repo.ListCampaignTagPerformance(context.Background(), CampaignTagPerformanceQuery{
		BundleID: 551, CampaignID: 1001, PhaseType: "bogus",
	}); !errors.Is(err, ErrInvalidCampaignTagPerformancePhase) {
		t.Fatalf("invalid phase error = %v, want ErrInvalidCampaignTagPerformancePhase", err)
	}
	if _, _, err := repo.ListCampaignTagPerformance(context.Background(), CampaignTagPerformanceQuery{
		BundleID: 551, CampaignID: 1001, PhaseType: models.CampaignPhaseTest, SortBy: "drop table",
	}); !errors.Is(err, ErrInvalidCampaignTagPerformanceSort) {
		t.Fatalf("invalid sort error = %v, want ErrInvalidCampaignTagPerformanceSort", err)
	}
}

func TestCampaignTagPerformanceFiltersAreParameterized(t *testing.T) {
	db := newCampaignTagPerformanceDryRunDB(t)
	repo := &CampaignTagPerformanceRepositoryImpl{db: db}
	capacity := int64(10000)
	fit := 80.0
	minCTR := 0.05
	minATR := 0.01
	query := CampaignTagPerformanceQuery{
		BundleID:                 551,
		CampaignID:               1001,
		PhaseType:                models.CampaignPhaseTest,
		Search:                   `50%_off\test`,
		Capacity:                 &capacity,
		MinBundlePersonaFitScore: &fit,
		MinCampaignCTR:           &minCTR,
		MinCampaignATR:           &minATR,
	}
	order, err := campaignTagPerformanceOrder(query.SortBy, query.SortDirection)
	if err != nil {
		t.Fatal(err)
	}

	var rows []*models.CampaignTagPerformanceRow
	statement := repo.listCampaignTagPerformanceRowsQuery(context.Background(), query, order).Find(&rows).Statement
	if statement.Error != nil {
		t.Fatalf("build filtered report query: %v", statement.Error)
	}
	sql := statement.SQL.String()
	if strings.Contains(sql, "50%_off") {
		t.Fatalf("search value was interpolated into SQL:\n%s", sql)
	}
	for _, fragment := range []string{
		"ESCAPE '\\'",
		"tag_audience_count_snapshot",
		"> $",
		"bundle_persona_fit_score_snapshot) >= $",
		"ctr.test_campaign_ctr >= $",
		"atr.campaign_atr >= $",
	} {
		if !strings.Contains(sql, fragment) {
			t.Fatalf("filtered query does not contain %q:\n%s", fragment, sql)
		}
	}
	foundEscapedSearch := false
	for _, variable := range statement.Vars {
		if value, ok := variable.(string); ok && value == `%50\%\_off\\test%` {
			foundEscapedSearch = true
		}
	}
	if !foundEscapedSearch {
		t.Fatalf("escaped search bind missing from %#v", statement.Vars)
	}
}

func TestCampaignTagPerformanceSummaryQueryUsesSnapshotFirstCapacity(t *testing.T) {
	db := newCampaignTagPerformanceDryRunDB(t)

	var rows []campaignTagSelectionSummaryItem
	statement := campaignTagSelectionSummaryQuery(db, 551, 1001).Find(&rows).Statement
	if statement.Error != nil {
		t.Fatalf("build selection summary query: %v", statement.Error)
	}
	sql := statement.SQL.String()
	for _, fragment := range []string{
		"FROM campaign_selected_tags AS selected",
		"LEFT JOIN tags AS tag ON tag.id = selected.tag_id",
		"COALESCE(selected.tag_audience_count_snapshot, tag.audience_count, 0) AS tag_capacity",
		"selected.campaign_id = $1 AND selected.bundle_id = $2",
		"ORDER BY selected.selection_order ASC, selected.id ASC",
	} {
		if !strings.Contains(sql, fragment) {
			t.Fatalf("summary query does not contain %q:\n%s", fragment, sql)
		}
	}
	if strings.Contains(sql, "is_active") || strings.Contains(sql, "bundle_tag_scores") {
		t.Fatalf("historical summary must not filter on live activation or scores:\n%s", sql)
	}
	if got, want := statement.Vars, []any{uint(1001), uint(551)}; len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("summary binds = %#v, want %#v", got, want)
	}
}
