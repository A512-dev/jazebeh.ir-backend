package repository

import (
	"context"
	"strings"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/lib/pq"
	"gorm.io/gorm"
)

func TestLatestCampaignFinalizationsQueryIsBoundedAndUsesCompletedFreezes(t *testing.T) {
	db := newAudienceProfileDryRunDB(t)
	statement := latestCampaignFinalizationsQuery(db, []uint{10, 20}).Statement
	if statement.Error != nil {
		t.Fatal(statement.Error)
	}
	sql := statement.SQL.String()
	for _, fragment := range []string{
		"SELECT finalization.metadata",
		"FROM unnest($1::text[]) AS requested(campaign_id)",
		"CROSS JOIN LATERAL",
		"metadata->>'campaign_id' = requested.campaign_id",
		"metadata->>'source' = 'campaign_update'",
		"metadata->>'operation' = 'reserve_budget'",
		"type = 'freeze' AND status = 'completed'",
		"deleted_at IS NULL",
		"ORDER BY id DESC",
		"LIMIT 1",
	} {
		if !strings.Contains(sql, fragment) {
			t.Fatalf("missing %q: %s", fragment, sql)
		}
	}
	if len(statement.Vars) != 1 {
		t.Fatalf("campaign parameters: %#v", statement.Vars)
	}
	ids, ok := statement.Vars[0].(pq.StringArray)
	if !ok || len(ids) != 2 || ids[0] != "10" || ids[1] != "20" {
		t.Fatalf("campaign parameters: %#v", statement.Vars)
	}
}

func TestLatestCampaignFinalizationsEmptyPageDoesNotQuery(t *testing.T) {
	// A nil DB deliberately proves the empty-page fast path is database-free.
	repo := &TransactionRepositoryImpl{}
	rows, err := repo.LatestCampaignFinalizations(context.Background(), nil)
	if err != nil || len(rows) != 0 {
		t.Fatalf("rows=%v err=%v", rows, err)
	}
}

func TestCampaignApprovalDebitQueryIncludesBothSources(t *testing.T) {
	db := newAudienceProfileDryRunDB(t)
	filter := models.CampaignApprovalDebitFilter(17, 23)
	query := (&TransactionRepositoryImpl{}).applyFilter(db.Model(&models.Transaction{}), filter)
	sql := db.ToSQL(func(*gorm.DB) *gorm.DB { return query.Find(&[]models.Transaction{}) })
	for _, predicate := range []string{
		"customer_id = 17", "(metadata->>'campaign_id')::bigint = 23",
		"metadata->>'source' IN ('admin_campaign_approve','campaign_review_auto_approve')",
		"metadata->>'operation' = 'approve_campaign_budget_consume'", "type = 'fee'", "status = 'completed'",
	} {
		if !strings.Contains(sql, predicate) {
			t.Errorf("missing %q in %s", predicate, sql)
		}
	}
}
