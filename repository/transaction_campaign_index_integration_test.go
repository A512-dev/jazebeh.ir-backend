package repository

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestTransactionCampaignIndexIntegration(t *testing.T) {
	dsn := os.Getenv("YAMATA_CAMPAIGN_LIST_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("YAMATA_CAMPAIGN_LIST_TEST_POSTGRES_DSN is not set")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	pool.SetMaxOpenConns(1)
	schema := fmt.Sprintf("transaction_index_test_%d", time.Now().UnixNano())
	exec := func(q string) {
		t.Helper()
		if err := db.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec("CREATE SCHEMA " + schema)
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	exec("SET search_path TO " + schema + ",public")
	exec(`CREATE TABLE transactions(id bigint PRIMARY KEY,metadata jsonb,deleted_at timestamptz);
 INSERT INTO transactions SELECT i,jsonb_build_object('campaign_id',i,'source','campaign_update','operation','reserve_budget'),NULL FROM generate_series(1,100000)i`)
	data, err := os.ReadFile("../migrations/0203_index_transaction_campaign_id.sql")
	if err != nil {
		t.Fatal(err)
	}
	function, index, ok := strings.Cut(string(data), "$$;")
	if !ok {
		t.Fatal("missing function terminator")
	}
	exec(function + "$$;")
	exec(index)
	exec(`INSERT INTO transactions VALUES
 (100001,'{"campaign_id":"bad","source":"other"}',NULL),
 (100002,'{"campaign_id":" 00123 ","source":"campaign_update","operation":"reserve_budget"}',NULL),
 (100003,'{"campaign_id":"9999999999999999999999999","source":"other"}',NULL),
 (100004,'{}',NULL),
 (100005,'{"campaign_id":123,"source":"campaign_update","operation":"reserve_budget"}',now())`)
	exec("ANALYZE transactions")
	id := uint(123)
	source, op := "campaign_update", "reserve_budget"
	filter := models.TransactionFilter{CampaignID: &id, Source: &source, Operation: &op}
	repo := NewTransactionRepository(db).(*TransactionRepositoryImpl)
	rows, err := repo.ByFilter(context.Background(), filter, "id DESC", 1, 0)
	if err != nil || len(rows) != 1 || rows[0].ID != 100002 {
		t.Fatalf("numeric result=%+v err=%v", rows, err)
	}
	q := repo.applyFilter(db.Model(&models.Transaction{}), filter).Order("id DESC").Limit(1)
	sql := db.ToSQL(func(_ *gorm.DB) *gorm.DB { return q.Session(&gorm.Session{DryRun: true}).Find(&[]models.Transaction{}) })
	var plan []struct {
		Line string `gorm:"column:QUERY PLAN"`
	}
	if err := db.Raw("EXPLAIN " + sql).Scan(&plan).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fmt.Sprint(plan), "idx_transactions_campaign_numeric_latest") {
		t.Fatalf("index unused: %+v", plan)
	}
	// The numeric key accepts malformed writes. A direct numeric filter that
	// encounters such metadata still reports the cast error.
	exec(`INSERT INTO transactions VALUES (100006,'{"campaign_id":"bad","source":"campaign_update","operation":"reserve_budget"}',NULL)`)
	if _, err := repo.Count(context.Background(), filter); err == nil {
		t.Fatal("malformed numeric campaign ID was silently ignored")
	}
}
