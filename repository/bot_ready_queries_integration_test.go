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

func TestBotReadyBatchQueriesIntegration(t *testing.T) {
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
	schema := fmt.Sprintf("bot_ready_test_%d", time.Now().UnixNano())
	exec := func(q string) {
		t.Helper()
		if err := db.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec("CREATE SCHEMA " + schema)
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	exec("SET search_path TO " + schema + ",public")
	exec(`CREATE TABLE transactions(id bigint PRIMARY KEY,metadata jsonb,deleted_at timestamptz,type text,status text);
 CREATE TABLE tags(id bigint PRIMARY KEY,is_active boolean,name text,display_title text,audience_persona text,audience_count bigint);
 CREATE TABLE current_bundle_tag_scores(bundle_id bigint,tag_id bigint,bundle_fit_score numeric,evaluation_run_id bigint,fit_level text,relation_type text,reason text);
 CREATE TABLE campaign_selected_tags(id bigint PRIMARY KEY,campaign_id bigint,bundle_id bigint,tag_id bigint,selection_order int);
 INSERT INTO tags VALUES(1,true,'one',NULL,NULL,1),(2,true,'two',NULL,NULL,1),(3,false,'three',NULL,NULL,1);
 INSERT INTO current_bundle_tag_scores(bundle_id,tag_id) VALUES(1,2),(2,3);
 INSERT INTO campaign_selected_tags VALUES(1,1,1,2,0),(2,1,1,1,1),(3,2,2,1,1),(4,2,2,2,0),(5,3,2,3,0),(6,4,1,2,0);
 INSERT INTO transactions VALUES
 (1,'{"campaign_id":1,"source":"campaign_update","operation":"reserve_budget","base_price":1}',NULL,'freeze','completed'),
 (2,'{"campaign_id":" 001 ","source":"campaign_update","operation":"reserve_budget","base_price":2}',NULL,'debit','failed'),
 (3,'{"campaign_id":1,"source":"campaign_update","operation":"reserve_budget","base_price":3}',now(),'freeze','completed'),
 (4,'{"campaign_id":2,"source":"campaign_update","operation":"reserve_budget","base_price":4}',NULL,'freeze','completed'),
 (5,'{"campaign_id":2,"source":"other","operation":"reserve_budget","base_price":9}',NULL,'freeze','completed')`)
	// Run the actual migration in the fixture schema as independent commands.
	migration, err := os.ReadFile("../migrations/0201_index_transaction_campaign_id.sql")
	if err != nil {
		t.Fatal(err)
	}
	function, index, ok := strings.Cut(string(migration), "$$;")
	if !ok {
		t.Fatal("missing function terminator")
	}
	exec(function + "$$;")
	exec(index)
	// Index maintenance accepts numeric spelling variants, missing keys and
	// malformed metadata from unrelated transaction types.
	exec(`INSERT INTO transactions VALUES
	(6,'{"campaign_id":"bad","source":"other"}',NULL,'debit','failed'),
	(7,'{"campaign_id":"999999999999999999999999","source":"other"}',NULL,'debit','failed'),
	(8,'{}',NULL,'debit','failed')`)
	exec("UPDATE transactions SET deleted_at=now() WHERE id IN (6,7)")
	ctx := context.Background()
	tr := NewTransactionRepository(db)
	result, err := tr.LatestCampaignReservationMetadata(ctx, []uint{1, 2, 3})
	if err != nil {
		t.Fatal(err)
	}
	source, op := "campaign_update", "reserve_budget"
	for _, id := range []uint{1, 2, 3} {
		rows, err := tr.ByFilter(ctx, models.TransactionFilter{CampaignID: &id, Source: &source, Operation: &op}, "id DESC", 1, 0)
		if err != nil {
			t.Fatal(err)
		}
		var want, got any
		if len(rows) > 0 {
			if err := json.Unmarshal(rows[0].Metadata, &want); err != nil {
				t.Fatal(err)
			}
		}
		if len(result[id]) > 0 {
			if err := json.Unmarshal(result[id], &got); err != nil {
				t.Fatal(err)
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("campaign %d got %v want %v", id, got, want)
		}
	}
	repo := NewCampaignSelectedTagRepository(db)
	batched, err := repo.ListSelectedWithAvailability(ctx, []uint{1, 2, 3, 4, 5})
	if err != nil {
		t.Fatal(err)
	}
	for i, b := range []uint{1, 2, 2, 1, 1} {
		id := uint(i + 1)
		rows, err := repo.ListSelected(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		actual := batched[id]
		if len(actual) != len(rows) {
			t.Fatalf("campaign %d wrong length", id)
		}
		valid := true
		for j, row := range actual {
			if row.TagID != rows[j].TagID || row.SelectionOrder != rows[j].SelectionOrder {
				t.Fatalf("campaign %d order mismatch", id)
			}
			valid = valid && row.Available && row.BundleID == b
		}
		if old := repo.Validate(ctx, id, b); (old == nil) != valid {
			t.Fatalf("campaign %d availability differs old=%v new=%v", id, old, valid)
		}
	}
}
