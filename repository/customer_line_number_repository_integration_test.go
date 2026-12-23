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
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// These tests exercise PostgreSQL joins, unique/FK constraints, pagination, and
// clear-all behavior. They are opt-in because they create and drop an isolated
// schema in the named database.
// Run with:
// YAMATA_CUSTOMER_LINE_NUMBER_TEST_POSTGRES_DSN='postgres://user:pass@127.0.0.1:5432/db?sslmode=disable' go test ./repository -run CustomerLineNumberRepositoryIntegration
func TestCustomerLineNumberRepositoryIntegration(t *testing.T) {
	dsn := os.Getenv("YAMATA_CUSTOMER_LINE_NUMBER_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("YAMATA_CUSTOMER_LINE_NUMBER_TEST_POSTGRES_DSN is not set")
	}

	t.Run("list joins filters and paginates assignments", func(t *testing.T) {
		db := newCustomerLineNumberIntegrationDB(t, dsn)
		repo := NewCustomerLineNumberRepository(db)
		ctx := context.Background()
		seedCustomerLineNumberAssignments(t, repo,
			[2]uint{1, 10},
			[2]uint{2, 10},
			[2]uint{1, 11},
			[2]uint{4, 12},
		)

		all, hasMore, err := repo.List(ctx, models.CustomerLineNumberFilter{}, 0, 0)
		if err != nil {
			t.Fatalf("List() error = %v", err)
		}
		if len(all) != 4 || hasMore {
			t.Fatalf("List() returned %d rows hasMore=%v, want 4 rows hasMore=false", len(all), hasMore)
		}
		wantPairs := [][2]uint{{1, 10}, {2, 10}, {1, 11}, {4, 12}}
		for i, pair := range wantPairs {
			if all[i].CustomerID != pair[0] || all[i].LineNumberID != pair[1] {
				t.Fatalf("List() row %d = customer %d line %d, want customer %d line %d", i, all[i].CustomerID, all[i].LineNumberID, pair[0], pair[1])
			}
		}
		first := all[0]
		if first.LineNumber != "10001" || first.Name == nil || *first.Name != "Primary" ||
			first.Provider != models.SMSProviderPayamSMS || first.UsageType != models.LineNumberUsageAdvertising ||
			first.IsActive == nil || !*first.IsActive || first.CreatedAt.IsZero() {
			t.Fatalf("List() first joined row = %+v, want active Primary PayamSMS advertising line", first)
		}
		if all[2].LineNumber != "10002" || all[2].Name != nil ||
			all[2].Provider != models.SMSProviderCandoo || all[2].UsageType != models.LineNumberUsageOwnUsers ||
			all[2].IsActive == nil || *all[2].IsActive {
			t.Fatalf("List() inactive joined row = %+v, want inactive unnamed Candoo own-users line", all[2])
		}

		page1, hasMore, err := repo.List(ctx, models.CustomerLineNumberFilter{}, 0, 2)
		if err != nil {
			t.Fatalf("List() page 1 error = %v", err)
		}
		if len(page1) != 2 || !hasMore || page1[0].CustomerID != 1 || page1[1].CustomerID != 2 {
			t.Fatalf("List() page 1 = %+v hasMore=%v, want first two rows and hasMore=true", page1, hasMore)
		}
		page2, hasMore, err := repo.List(ctx, models.CustomerLineNumberFilter{}, 2, 2)
		if err != nil {
			t.Fatalf("List() page 2 error = %v", err)
		}
		if len(page2) != 2 || hasMore || page2[0].CustomerID != 1 || page2[0].LineNumberID != 11 ||
			page2[1].CustomerID != 4 || page2[1].LineNumberID != 12 {
			t.Fatalf("List() page 2 = %+v hasMore=%v, want remaining two rows and hasMore=false", page2, hasMore)
		}
		empty, hasMore, err := repo.List(ctx, models.CustomerLineNumberFilter{}, 4, 2)
		if err != nil {
			t.Fatalf("List() empty page error = %v", err)
		}
		if len(empty) != 0 || hasMore {
			t.Fatalf("List() empty page returned %d rows hasMore=%v, want empty page", len(empty), hasMore)
		}

		customerID := uint(1)
		customerRows, hasMore, err := repo.List(ctx, models.CustomerLineNumberFilter{CustomerID: &customerID}, 0, 1)
		if err != nil {
			t.Fatalf("List() customer filter error = %v", err)
		}
		if len(customerRows) != 1 || !hasMore || customerRows[0].LineNumberID != 10 {
			t.Fatalf("List() customer filter page = %+v hasMore=%v, want line 10 page with more", customerRows, hasMore)
		}

		lineNumberID := uint(10)
		lineRows, hasMore, err := repo.List(ctx, models.CustomerLineNumberFilter{LineNumberID: &lineNumberID}, 0, 10)
		if err != nil {
			t.Fatalf("List() line-number filter error = %v", err)
		}
		if len(lineRows) != 2 || hasMore || lineRows[0].CustomerID != 1 || lineRows[1].CustomerID != 2 {
			t.Fatalf("List() line-number filter = %+v hasMore=%v, want both assigned customers", lineRows, hasMore)
		}

		inactive := false
		inactiveRows, hasMore, err := repo.List(ctx, models.CustomerLineNumberFilter{IsActive: &inactive}, 0, 10)
		if err != nil {
			t.Fatalf("List() inactive filter error = %v", err)
		}
		if len(inactiveRows) != 1 || hasMore || inactiveRows[0].CustomerID != 1 || inactiveRows[0].LineNumberID != 11 {
			t.Fatalf("List() inactive filter = %+v hasMore=%v, want only inactive line assignment", inactiveRows, hasMore)
		}

		active := true
		activeRows, hasMore, err := repo.List(ctx, models.CustomerLineNumberFilter{CustomerID: &customerID, IsActive: &active}, 0, 10)
		if err != nil {
			t.Fatalf("List() combined filter error = %v", err)
		}
		if len(activeRows) != 1 || hasMore || activeRows[0].LineNumberID != 10 {
			t.Fatalf("List() combined filter = %+v hasMore=%v, want customer 1 active line 10", activeRows, hasMore)
		}
	})

	t.Run("existence checks distinguish existing and missing records", func(t *testing.T) {
		db := newCustomerLineNumberIntegrationDB(t, dsn)
		repo := NewCustomerLineNumberRepository(db)
		ctx := context.Background()

		for _, testCase := range []struct {
			id   uint
			want bool
		}{{id: 1, want: true}, {id: 999, want: false}} {
			got, err := repo.CustomerExists(ctx, testCase.id)
			if err != nil {
				t.Fatalf("CustomerExists(%d) error = %v", testCase.id, err)
			}
			if got != testCase.want {
				t.Fatalf("CustomerExists(%d) = %v, want %v", testCase.id, got, testCase.want)
			}
		}
		for _, testCase := range []struct {
			id   uint
			want bool
		}{{id: 10, want: true}, {id: 11, want: true}, {id: 999, want: false}} {
			got, err := repo.LineNumberExists(ctx, testCase.id)
			if err != nil {
				t.Fatalf("LineNumberExists(%d) error = %v", testCase.id, err)
			}
			if got != testCase.want {
				t.Fatalf("LineNumberExists(%d) = %v, want %v", testCase.id, got, testCase.want)
			}
		}
	})

	t.Run("create rejects duplicates and missing records", func(t *testing.T) {
		db := newCustomerLineNumberIntegrationDB(t, dsn)
		repo := NewCustomerLineNumberRepository(db)
		ctx := context.Background()

		if err := repo.Create(ctx, 1, 10); err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		err := repo.Create(ctx, 1, 10)
		if !errors.Is(err, ErrCustomerLineNumberAlreadyExists) {
			t.Fatalf("duplicate Create() error = %v, want ErrCustomerLineNumberAlreadyExists", err)
		}
		var count int64
		if err := db.Table("customer_line_numbers").Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Fatalf("assignment row count = %d, want original single row", count)
		}
		if err := repo.Create(ctx, 2, 10); err != nil {
			t.Fatalf("Create() for another customer error = %v", err)
		}
		if err := repo.Create(ctx, 1, 11); err != nil {
			t.Fatalf("Create() for inactive line error = %v", err)
		}

		for _, pair := range [][2]uint{{999, 10}, {1, 999}} {
			err := repo.Create(ctx, pair[0], pair[1])
			if err == nil {
				t.Fatalf("Create(%d, %d) succeeded for missing record", pair[0], pair[1])
			}
			if errors.Is(err, ErrCustomerLineNumberAlreadyExists) {
				t.Fatalf("Create(%d, %d) returned duplicate sentinel for missing record: %v", pair[0], pair[1], err)
			}
		}
	})

	t.Run("concurrent duplicate create keeps one row", func(t *testing.T) {
		db := newCustomerLineNumberIntegrationDB(t, dsn)
		repo := NewCustomerLineNumberRepository(db)
		ctx := context.Background()

		start := make(chan struct{})
		errs := make(chan error, 2)
		var wait sync.WaitGroup
		for i := 0; i < 2; i++ {
			wait.Add(1)
			go func() {
				defer wait.Done()
				<-start
				errs <- repo.Create(ctx, 1, 10)
			}()
		}
		close(start)
		wait.Wait()
		close(errs)
		var successes, duplicates int
		for err := range errs {
			switch {
			case err == nil:
				successes++
			case errors.Is(err, ErrCustomerLineNumberAlreadyExists):
				duplicates++
			default:
				t.Fatalf("concurrent Create() error = %v", err)
			}
		}
		if successes != 1 || duplicates != 1 {
			t.Fatalf("concurrent Create() successes=%d duplicates=%d, want 1 and 1", successes, duplicates)
		}
		var count int64
		if err := db.Table("customer_line_numbers").Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Fatalf("assignment row count = %d, want 1", count)
		}
	})

	t.Run("delete removes one assignment and clear-all removes customer rows", func(t *testing.T) {
		db := newCustomerLineNumberIntegrationDB(t, dsn)
		repo := NewCustomerLineNumberRepository(db)
		ctx := context.Background()
		seedCustomerLineNumberAssignments(t, repo,
			[2]uint{1, 10},
			[2]uint{1, 11},
			[2]uint{2, 10},
		)

		removed, err := repo.Delete(ctx, 1, 10)
		if err != nil || !removed {
			t.Fatalf("Delete() = %v, %v, want removed=true nil error", removed, err)
		}
		removed, err = repo.Delete(ctx, 1, 10)
		if err != nil || removed {
			t.Fatalf("second Delete() = %v, %v, want removed=false nil error", removed, err)
		}
		removed, err = repo.Delete(ctx, 999, 10)
		if err != nil || removed {
			t.Fatalf("Delete() for missing pair = %v, %v, want removed=false nil error", removed, err)
		}

		cleared, err := repo.DeleteAllForCustomer(ctx, 1)
		if err != nil || cleared != 1 {
			t.Fatalf("DeleteAllForCustomer(1) = %d, %v, want 1 nil error", cleared, err)
		}
		cleared, err = repo.DeleteAllForCustomer(ctx, 1)
		if err != nil || cleared != 0 {
			t.Fatalf("second DeleteAllForCustomer(1) = %d, %v, want 0 nil error", cleared, err)
		}
		cleared, err = repo.DeleteAllForCustomer(ctx, 3)
		if err != nil || cleared != 0 {
			t.Fatalf("DeleteAllForCustomer(3) = %d, %v, want 0 nil error for empty customer", cleared, err)
		}

		remaining, _, err := repo.List(ctx, models.CustomerLineNumberFilter{}, 0, 0)
		if err != nil {
			t.Fatalf("List() after clear-all error = %v", err)
		}
		if len(remaining) != 1 || remaining[0].CustomerID != 2 || remaining[0].LineNumberID != 10 {
			t.Fatalf("remaining assignments = %+v, want only customer 2 line 10", remaining)
		}
	})
}

func newCustomerLineNumberIntegrationDB(t *testing.T, dsn string) *gorm.DB {
	t.Helper()
	bootstrap, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open PostgreSQL: %v", err)
	}
	schema := fmt.Sprintf("customer_line_number_it_%d", time.Now().UnixNano())
	if err := bootstrap.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatalf("create integration schema: %v", err)
	}
	t.Cleanup(func() { _ = bootstrap.Exec("DROP SCHEMA IF EXISTS " + schema + " CASCADE").Error })

	db, err := gorm.Open(postgres.Open(postgresDSNWithSearchPath(dsn, schema)), &gorm.Config{})
	if err != nil {
		t.Fatalf("open isolated PostgreSQL schema: %v", err)
	}
	if err := db.Exec(`
CREATE TABLE customers (
    id INTEGER PRIMARY KEY
);
CREATE TABLE line_numbers (
    id INTEGER PRIMARY KEY,
    line_number VARCHAR(20) NOT NULL,
    name VARCHAR(255),
    provider VARCHAR(32) NOT NULL,
    usage_type VARCHAR(32) NOT NULL,
    is_active BOOLEAN NOT NULL DEFAULT TRUE
);`).Error; err != nil {
		t.Fatalf("create assignment integration tables: %v", err)
	}
	migration, err := os.ReadFile("../migrations/0188_create_customer_line_numbers.sql")
	if err != nil {
		t.Fatalf("read customer line-number migration: %v", err)
	}
	if err := db.Exec(string(migration)).Error; err != nil {
		t.Fatalf("run customer line-number migration: %v", err)
	}
	if err := db.Exec(`
INSERT INTO customers (id) VALUES (1), (2), (3), (4);
INSERT INTO line_numbers (id, line_number, name, provider, usage_type, is_active) VALUES
    (10, '10001', 'Primary', 'payamsms', 'advertising', TRUE),
    (11, '10002', NULL, 'candoo', 'own_users', FALSE),
    (12, '10003', 'Backup', 'payamsms', 'advertising', TRUE);`).Error; err != nil {
		t.Fatalf("seed assignment integration fixtures: %v", err)
	}
	return db
}

func seedCustomerLineNumberAssignments(t *testing.T, repo CustomerLineNumberRepository, pairs ...[2]uint) {
	t.Helper()
	for _, pair := range pairs {
		if err := repo.Create(context.Background(), pair[0], pair[1]); err != nil {
			t.Fatalf("Create(%d, %d) error = %v", pair[0], pair[1], err)
		}
	}
}
