package repository

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestPaymentTransactionLocks(t *testing.T) {
	dsn := os.Getenv("YAMATA_PAYMENT_LOCK_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("YAMATA_PAYMENT_LOCK_TEST_POSTGRES_DSN is not set")
	}
	open := func(dsn string) *gorm.DB {
		t.Helper()
		db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
		if err != nil {
			t.Fatal(err)
		}
		pool, err := db.DB()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { pool.Close() })
		return db
	}
	admin := open(dsn)
	schema := fmt.Sprintf("payment_lock_it_%d", time.Now().UnixNano())
	if err := admin.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Exec("DROP SCHEMA " + schema + " CASCADE") })
	db := open(postgresDSNWithSearchPath(dsn, schema))
	if err := db.Exec(`CREATE TABLE wallets(id bigint PRIMARY KEY);
 INSERT INTO wallets VALUES (1),(2);
 CREATE TABLE payment_requests(id bigint PRIMARY KEY,invoice_number text,status text,deleted_at timestamptz);
 INSERT INTO payment_requests VALUES(1,'invoice','pending',NULL)`).Error; err != nil {
		t.Fatal(err)
	}
	t.Run("later wallet write in an older transaction remains current", func(t *testing.T) {
		if err := db.Exec(`CREATE TABLE balance_snapshots(id bigserial PRIMARY KEY, wallet_id bigint,
			uuid uuid, metadata jsonb, updated_at timestamptz,
			free_balance bigint, created_at timestamptz DEFAULT CURRENT_TIMESTAMP, deleted_at timestamptz)`).Error; err != nil {
			t.Fatal(err)
		}
		wallets := NewWalletRepository(db)
		err := WithTransaction(t.Context(), db, func(ctx context.Context) error {
			// A second connection commits after the first transaction starts.
			if err := db.Exec("INSERT INTO balance_snapshots(wallet_id,free_balance,created_at) VALUES(1,100,clock_timestamp())").Error; err != nil {
				return err
			}
			if err := LockWalletForUpdate(ctx, 1); err != nil {
				return err
			}
			tx, err := transactionForLock(ctx)
			if err != nil {
				return err
			}
			row := &models.BalanceSnapshot{WalletID: 1, FreeBalance: 80}
			return tx.Select("WalletID", "FreeBalance", "CreatedAt").Create(row).Error
		})
		if err != nil {
			t.Fatal(err)
		}
		current, err := wallets.GetCurrentBalance(t.Context(), 1)
		if err != nil || current == nil || current.FreeBalance != 80 {
			t.Fatalf("latest snapshot = %+v, error = %v", current, err)
		}
	})
	repo := NewPaymentRequestRepository(db)
	for _, tc := range []struct {
		name          string
		hold, contend func(context.Context) error
	}{
		{"wallets", func(c context.Context) error { return LockPaymentWallets(c, 2, 1, 1) }, func(c context.Context) error { return LockWalletForUpdate(c, 1) }},
		{"admin key", func(c context.Context) error { return repo.LockAdminChargeKey(c, schema) }, func(c context.Context) error { return repo.LockAdminChargeKey(c, schema) }},
		{"callback", func(c context.Context) error {
			r, err := repo.ByInvoiceNumberForUpdate(c, "invoice")
			if err != nil {
				return err
			}
			if r == nil || r.Status != "pending" {
				return fmt.Errorf("unexpected pending request %v", r)
			}
			return nil
		}, func(c context.Context) error { _, err := repo.ByInvoiceNumberForUpdate(c, "invoice"); return err }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := WithTransaction(t.Context(), db, func(owner context.Context) error {
				if err := tc.hold(owner); err != nil {
					return err
				}
				err := WithTransaction(t.Context(), db, func(other context.Context) error {
					tx, err := transactionForLock(other)
					if err != nil {
						return err
					}
					if err = tx.Exec("SET LOCAL lock_timeout='150ms'").Error; err != nil {
						return err
					}
					return tc.contend(other)
				})
				var pgErr *pgconn.PgError
				if !errors.As(err, &pgErr) || pgErr.Code != "55P03" {
					return fmt.Errorf("expected a competing transaction to time out on its lock, got %v", err)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := WithTransaction(t.Context(), db, tc.contend); err != nil {
				t.Fatal(err)
			}
		})
	}
}
