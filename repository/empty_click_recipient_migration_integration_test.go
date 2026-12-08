package repository

import (
	"os"
	"reflect"
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestEmptyClickRecipientRepairIntegration(t *testing.T) {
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
	connection.SetMaxOpenConns(1)
	t.Cleanup(func() { connection.Close() })
	// Pin one connection so an aborted explicit migration transaction cannot
	// cause database/sql to replace the session holding the temporary tables.
	if err := db.Connection(func(db *gorm.DB) error {
		db = db.Session(&gorm.Session{NewDB: true})
		for _, query := range []string{
			`CREATE TEMP TABLE campaigns (id bigint PRIMARY KEY, click_count bigint NOT NULL, click_rate numeric GENERATED ALWAYS AS (click_count::numeric / 10) STORED)`,
			`CREATE TEMP TABLE campaign_click_rate_recipients (campaign_id bigint NOT NULL, uid text NOT NULL, PRIMARY KEY(campaign_id,uid))`,
			`CREATE TEMP TABLE short_link_clicks (id bigint PRIMARY KEY, uid text)`,
			`CREATE TEMP TABLE click_rate_scheduler_state (last_click_id bigint)`,
			`INSERT INTO campaigns (id,click_count) VALUES (1,4),(2,0),(3,2),(4,1)`,
			`INSERT INTO campaign_click_rate_recipients VALUES (1,''),(1,'a'),(1,'b'),(1,'c'),(2,''),(3,'a'),(3,'b'),(4,'')`,
			`INSERT INTO short_link_clicks VALUES (1,''),(2,NULL)`,
			`INSERT INTO click_rate_scheduler_state VALUES (42)`,
			`CREATE FUNCTION pg_temp.fail_empty_uid_repair() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected correction failure'; END $$`,
			`CREATE TRIGGER fail_repair BEFORE UPDATE ON campaigns FOR EACH ROW EXECUTE FUNCTION pg_temp.fail_empty_uid_repair()`,
		} {
			if err := db.Exec(query).Error; err != nil {
				t.Fatal(err)
			}
		}
		migration, err := os.ReadFile("../migrations/0176_exclude_empty_click_recipients.sql")
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(string(migration)).Error; err == nil {
			t.Fatal("expected injected failure")
		}
		// An error in the explicit migration transaction must retain the old pairs
		// and counts together. Roll back the aborted transaction before inspecting.
		if err := db.Exec("ROLLBACK").Error; err != nil {
			t.Fatal(err)
		}
		var count int64
		if err := db.Raw(`SELECT count(*) FROM campaign_click_rate_recipients WHERE uid = ''`).Scan(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count != 3 {
			t.Fatalf("rollback lost empty pairs: %d", count)
		}
		var counts []int64
		if err := db.Raw(`SELECT click_count FROM campaigns ORDER BY id`).Scan(&counts).Error; err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(counts, []int64{4, 0, 2, 1}) {
			t.Fatalf("rollback changed counts: %v", counts)
		}
		if err := db.Exec(`DROP TRIGGER fail_repair ON campaigns`).Error; err != nil {
			t.Fatal(err)
		}
		for attempt := 0; attempt < 2; attempt++ {
			if err := db.Exec(string(migration)).Error; err != nil {
				t.Fatal(err)
			}
			var rows []struct {
				ClickCount int64
				ClickRate  float64
			}
			if err := db.Raw(`SELECT click_count, click_rate FROM campaigns ORDER BY id`).Scan(&rows).Error; err != nil {
				t.Fatal(err)
			}
			if len(rows) != 4 {
				t.Fatalf("campaign rows=%d", len(rows))
			}
			for i, want := range []int64{3, 0, 2, 0} {
				if rows[i].ClickCount != want || rows[i].ClickRate != float64(want)/10 {
					t.Fatalf("attempt %d campaign %d: %#v", attempt, i+1, rows[i])
				}
			}
		}
		if err := db.Raw(`SELECT count(*) FROM campaign_click_rate_recipients WHERE uid = ''`).Scan(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Fatalf("empty pairs remain=%d", count)
		}
		if err := db.Raw(`SELECT count(*) FROM short_link_clicks`).Scan(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count != 2 {
			t.Fatalf("raw history changed=%d", count)
		}
		if err := db.Raw(`SELECT last_click_id FROM click_rate_scheduler_state`).Scan(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count != 42 {
			t.Fatalf("cursor changed=%d", count)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

}
