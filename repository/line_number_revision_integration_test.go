package repository

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestLineNumberRevisionPostgres(t *testing.T) {
	dsn := os.Getenv("YAMATA_LINE_REVISION_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("YAMATA_LINE_REVISION_TEST_POSTGRES_DSN is not set")
	}
	root, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("line_revision_it_%d", time.Now().UnixNano())
	if err := root.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Exec("DROP SCHEMA " + schema + " CASCADE") })
	db, err := gorm.Open(postgres.Open(postgresDSNWithSearchPath(dsn, schema)), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sql := `CREATE TABLE line_numbers (id serial primary key, uuid uuid unique not null, name varchar(255), line_number varchar(50) unique not null, provider varchar(32) not null, usage_type varchar(32) not null, smart_targeting_color_selection text not null, price_factor numeric(10,4) not null, priority integer, is_active boolean default true, created_at timestamptz not null default now(), updated_at timestamptz not null default now()); CREATE TABLE customer_line_numbers (id serial primary key, customer_id integer not null, line_number_id integer not null references line_numbers(id));`
	if err := db.Exec(sql).Error; err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile("../migrations/0191_create_line_number_revisions.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(string(migration)).Error; err != nil {
		t.Fatal(err)
	}
	repo := NewLineNumberRepository(db)
	ctx := context.Background()
	active := true
	line := &models.LineNumber{UUID: uuid.New(), LineNumber: "30001", Provider: models.SMSProviderPayamSMS, UsageType: models.LineNumberUsageAdvertising, SmartTargetingColorSelection: models.SmartTargetingColorBlack, PriceFactor: 1, IsActive: &active}
	if err := repo.Save(ctx, line); err != nil {
		t.Fatal(err)
	}
	duplicate := *line
	duplicate.ID = 0
	duplicate.UUID = uuid.New()
	if err := repo.Save(ctx, &duplicate); !errors.Is(err, ErrLineNumberAlreadyExists) {
		t.Fatalf("duplicate create: %v", err)
	}
	if err := db.Exec("INSERT INTO customer_line_numbers(customer_id,line_number_id) VALUES (?,?)", 7, line.ID).Error; err != nil {
		t.Fatal(err)
	}
	check := func(want int) []*models.LineNumberRevision {
		t.Helper()
		rows, err := repo.ListRevisions(ctx, line.UUID.String())
		if err != nil || len(rows) != want {
			t.Fatalf("history length=%d want=%d err=%v", len(rows), want, err)
		}
		return rows
	}
	check(1)
	if err := repo.Update(ctx, &models.LineNumber{ID: line.ID, PriceFactor: 1.23456}); err != nil {
		t.Fatal(err)
	}
	rows := check(2)
	if rows[0].PriceFactor != 1.2346 || rows[1].PriceFactor != 1 {
		t.Fatalf("history: %+v %+v", rows[0], rows[1])
	}
	inactive := false
	if err := repo.Update(ctx, &models.LineNumber{ID: line.ID, IsActive: &inactive}); err != nil {
		t.Fatal(err)
	}
	rows = check(2)
	if *rows[0].IsActive || !*rows[1].IsActive {
		t.Fatal("snapshot status wrong")
	}
	lines, err := repo.ListActiveByCustomerID(ctx, 7)
	if err != nil || len(lines) != 0 {
		t.Fatalf("inactive customer rows=%v err=%v", lines, err)
	}
	if err := repo.UpdateBatch(ctx, []*models.LineNumber{{ID: line.ID, PriceFactor: 2}, {ID: 99999, PriceFactor: 3}}); err == nil {
		t.Fatal("missing batch ID accepted")
	}
	check(2)
	if err := repo.UpdateBatch(ctx, []*models.LineNumber{{ID: line.ID}, {ID: line.ID}}); err == nil {
		t.Fatal("duplicate batch ID accepted")
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	wg.Add(2)
	go func() { defer wg.Done(); errs <- repo.Update(ctx, &models.LineNumber{ID: line.ID, PriceFactor: 2}) }()
	go func() {
		defer wg.Done()
		errs <- repo.Update(ctx, &models.LineNumber{ID: line.ID, Provider: models.SMSProviderCandoo})
	}()
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	rows = check(4)
	if rows[0].PriceFactor != 2 || rows[0].Provider != models.SMSProviderCandoo {
		t.Fatalf("concurrent updates lost: %+v", rows[0])
	}
	if err := repo.Update(ctx, &models.LineNumber{ID: line.ID, PriceFactor: 2.00001}); err != nil {
		t.Fatal(err)
	}
	check(4)
	if err := repo.Update(ctx, &models.LineNumber{ID: line.ID, UsageType: models.LineNumberUsageOwnUsers}); err != nil {
		t.Fatal(err)
	}
	if err := repo.Update(ctx, &models.LineNumber{ID: line.ID, SmartTargetingColorSelection: models.SmartTargetingColorWhiteThenPink}); err != nil {
		t.Fatal(err)
	}
	check(6)
	rollbackLine := &models.LineNumber{UUID: uuid.New(), LineNumber: "30002", Provider: models.SMSProviderPayamSMS, UsageType: models.LineNumberUsageAdvertising, SmartTargetingColorSelection: models.SmartTargetingColorBlack, PriceFactor: 1}
	sentinel := errors.New("rollback")
	err = WithTransaction(ctx, db, func(txCtx context.Context) error {
		if err := repo.SaveBatch(txCtx, []*models.LineNumber{rollbackLine}); err != nil {
			return err
		}
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("transaction: %v", err)
	}
	if got, err := repo.ByValue(ctx, "30002"); err != nil || got != nil {
		t.Fatalf("batch escaped enclosing rollback: %+v %v", got, err)
	}
}
