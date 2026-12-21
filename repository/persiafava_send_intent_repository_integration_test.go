package repository

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Set PERSIAFAVA_TEST_DATABASE_URL only to an isolated PostgreSQL database.
func TestPersiaFavaIntentAllocationConcurrentAndRollback(t *testing.T) {
	dsn := os.Getenv("PERSIAFAVA_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("isolated PersiaFava test database not configured")
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("persia_test_%d", time.Now().UnixNano())
	if err = admin.Exec(`CREATE SCHEMA "` + schema + `"`).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Exec(`DROP SCHEMA "` + schema + `" CASCADE`) })
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := gorm.Open(postgres.Open(u.String()), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(`CREATE SEQUENCE persiafava_request_id_seq MINVALUE 1 MAXVALUE 2176782335 NO CYCLE`).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(`CREATE TABLE persiafava_send_intents (request_uniqueid varchar(6) PRIMARY KEY, processed_campaign_id bigint, tracking_ids text[] NOT NULL)`).Error; err != nil {
		t.Fatal(err)
	}
	const count = 25
	ids := make(chan string, count)
	errs := make(chan error, count)
	var wg sync.WaitGroup
	for i := 0; i < count; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			id, e := SavePersiaFavaSendIntent(context.Background(), db, nil, []string{fmt.Sprint(i)})
			if e != nil {
				errs <- e
				return
			}
			ids <- id
		}(i)
	}
	wg.Wait()
	close(ids)
	close(errs)
	for e := range errs {
		t.Error(e)
	}
	seen := map[string]bool{}
	for id := range ids {
		if len(id) != 6 || id == "000000" || seen[id] {
			t.Errorf("invalid or duplicate ID %q", id)
		}
		seen[id] = true
	}
	if len(seen) != count {
		t.Fatalf("got %d IDs", len(seen))
	}
	var rolled string
	err = WithTransaction(context.Background(), db, func(ctx context.Context) error {
		var e error
		rolled, e = SavePersiaFavaSendIntent(ctx, db, nil, []string{"rollback"})
		if e != nil {
			return e
		}
		return errors.New("rollback")
	})
	if err == nil {
		t.Fatal("transaction unexpectedly committed")
	}
	next, err := SavePersiaFavaSendIntent(context.Background(), db, nil, []string{"next"})
	if err != nil || rolled == next || seen[next] {
		t.Fatalf("reused ID after rollback: %q %q %v", rolled, next, err)
	}
	if err := db.Exec("SELECT setval('persiafava_request_id_seq', 2176782335, true)").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := SavePersiaFavaSendIntent(context.Background(), db, nil, []string{"exhausted"}); err == nil {
		t.Fatal("exhausted sequence unexpectedly allocated another ID")
	}
}
