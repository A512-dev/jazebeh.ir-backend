package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestCampaignListingMetadataOrderingAndIndexesIntegration(t *testing.T) {
	dsn := os.Getenv("YAMATA_CAMPAIGN_LIST_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("YAMATA_CAMPAIGN_LIST_TEST_POSTGRES_DSN is not set")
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
	schema := fmt.Sprintf("campaign_list_test_%d", time.Now().UnixNano())
	if err := db.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Exec("SET search_path TO public")
		db.Exec("DROP SCHEMA " + schema + " CASCADE")
		connection.Close()
	})
	for _, query := range []string{
		"SET search_path TO " + schema + ", public",
		`CREATE TABLE transactions (id bigint PRIMARY KEY, type text, status text, metadata jsonb, deleted_at timestamptz)`,
		`CREATE TABLE campaigns (id bigint PRIMARY KEY, customer_id bigint, click_rate numeric, updated_at timestamptz, status text DEFAULT 'executed', spec jsonb DEFAULT '{}')`,
		// The schedule parser already exists in production since migration 0152.
		`CREATE FUNCTION yamata_try_timestamptz(value text) RETURNS timestamptz LANGUAGE plpgsql STABLE AS $$ BEGIN RETURN value::timestamptz; EXCEPTION WHEN OTHERS THEN RETURN NULL; END $$`,
		`INSERT INTO campaigns (id,customer_id,click_rate) VALUES (1,1,0.2),(2,1,0.8),(3,1,NULL),(4,1,0.8),(5,2,1.0)`,
		`INSERT INTO transactions (id,type,status,metadata)
   SELECT id,'freeze','completed', jsonb_build_object('campaign_id',1,'source','campaign_update','operation','reserve_budget','base_price',id)
   FROM generate_series(1,100) AS id`,
		`INSERT INTO transactions (id,type,status,metadata,deleted_at) VALUES
   (101,'freeze','failed','{"campaign_id":1,"source":"campaign_update","operation":"reserve_budget","base_price":101}',NULL),
   (102,'debit','completed','{"campaign_id":1,"source":"campaign_update","operation":"reserve_budget","base_price":102}',NULL),
   (103,'freeze','completed','{"campaign_id":1,"source":"campaign_update","operation":"reserve_budget","base_price":103}',now()),
   (104,'freeze','completed','{"campaign_id":1,"source":"other","operation":"reserve_budget","base_price":104}',NULL),
   (105,'freeze','completed','{"campaign_id":"2","source":"campaign_update","operation":"reserve_budget","base_price":200}',NULL),
   (106,'freeze','completed','{"campaign_id":99,"source":"campaign_update","operation":"reserve_budget","base_price":990}',NULL)`,
	} {
		if err := db.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	applyMigration := func(path string) {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		// Migration 0175 contains only independent index statements and line comments.
		for _, statement := range strings.Split(string(data), ";") {
			if strings.TrimSpace(statement) == "" {
				continue
			}
			if err := db.Exec(statement).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	applyMigration("../migrations/0175_optimize_campaign_listing.sql")
	txRepo := NewTransactionRepository(db)
	rows, err := txRepo.LatestCampaignFinalizations(context.Background(), []uint{1, 2, 3})
	if err != nil {
		t.Fatal(err)
	}
	values := make(map[int]int)
	for _, row := range rows {
		var metadata map[string]any
		if err := json.Unmarshal(row.Metadata, &metadata); err != nil {
			t.Fatal(err)
		}
		// IDs may be historical JSON strings or numbers; the SQL supports both.
		values[int(metadata["base_price"].(float64))]++
	}
	if !reflect.DeepEqual(values, map[int]int{100: 1, 200: 1}) {
		t.Fatalf("latest metadata = %v", values)
	}
	var indexCount int64
	if err := db.Raw(`SELECT count(*) FROM pg_indexes WHERE schemaname = ? AND indexname IN ('idx_transactions_campaign_finalization_latest','idx_campaigns_customer_click_rate','idx_campaigns_customer_updated_at')`, schema).Scan(&indexCount).Error; err != nil {
		t.Fatal(err)
	}
	if indexCount != 3 {
		t.Fatalf("created indexes=%d", indexCount)
	}
	repo := NewCampaignRepository(db).(*CampaignRepositoryImpl)
	for _, tc := range []struct {
		order string
		want  []uint
	}{
		{"highest_click_rate", []uint{2, 4, 1, 3}},
		{"lowest_click_rate", []uint{3, 1, 2, 4}},
	} {
		var campaigns []*models.Campaign
		query := db.Model(&models.Campaign{}).Select("campaigns.id").Where("customer_id = ?", 1)
		if err := repo.applyOrder(query, tc.order).Find(&campaigns).Error; err != nil {
			t.Fatal(err)
		}
		var ids []uint
		for _, campaign := range campaigns {
			ids = append(ids, campaign.ID)
		}
		if !reflect.DeepEqual(ids, tc.want) {
			t.Fatalf("%s: ids=%v want=%v", tc.order, ids, tc.want)
		}
	}
	// Verify the exact finalization predicate can use the new partial index.
	if err := db.Exec("SET enable_seqscan = off").Error; err != nil {
		t.Fatal(err)
	}
	var planRows []struct {
		Plan string `gorm:"column:QUERY PLAN"`
	}
	statement := latestCampaignFinalizationsQuery(db, []uint{1, 2}).Statement
	if err := db.Raw("EXPLAIN "+statement.SQL.String(), statement.Vars...).Scan(&planRows).Error; err != nil {
		t.Fatal(err)
	}
	var plan strings.Builder
	for _, row := range planRows {
		plan.WriteString(row.Plan)
		plan.WriteByte('\n')
	}
	if !strings.Contains(plan.String(), "idx_transactions_campaign_finalization_latest") {
		t.Fatalf("metadata index unused:\n%s", plan.String())
	}
	// pg_trgm must already be installed as in migration 0048.
	applyMigration("../migrations/0200_index_campaign_title.sql")
	if err := db.Exec(`UPDATE campaigns SET spec='{"title":"Spring SALE"}' WHERE id=2`).Error; err != nil {
		t.Fatal(err)
	}
	title := "ing sa"
	filter := models.CampaignFilter{CampaignTitle: &title}
	if n, err := repo.Count(context.Background(), filter); err != nil || n != 1 {
		t.Fatalf("substring matches=%d err=%v", n, err)
	}
	stmt := repo.applyFilter(db.Session(&gorm.Session{DryRun: true}).Model(&models.Campaign{}), filter).Select("id").Find(&[]models.Campaign{}).Statement
	planRows = nil
	if err := db.Raw("EXPLAIN "+stmt.SQL.String(), stmt.Vars...).Scan(&planRows).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fmt.Sprint(planRows), "idx_campaigns_title_trgm") {
		t.Fatalf("title index unavailable: %v", planRows)
	}
	applyMigration("../migrations/0200_index_campaign_title_down.sql")
	applyMigration("../migrations/0175_optimize_campaign_listing_down.sql")
	if err := db.Raw(`SELECT count(*) FROM pg_indexes WHERE schemaname = ? AND indexname LIKE 'idx_%'`, schema).Scan(&indexCount).Error; err != nil {
		t.Fatal(err)
	}
	if indexCount != 0 {
		t.Fatalf("indexes remain after rollback=%d", indexCount)
	}
}
