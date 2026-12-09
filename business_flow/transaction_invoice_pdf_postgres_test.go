package businessflow

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/app/services"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestTransactionInvoicePDFMigrationAndCleanupPostgres(t *testing.T) {
	dsn := os.Getenv("YAMATA_TRANSACTION_INVOICE_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("YAMATA_TRANSACTION_INVOICE_TEST_POSTGRES_DSN is not set")
	}
	if strings.Contains(dsn, "://") {
		t.Fatal("test DSN must use keyword format")
	}
	admin, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	adminSQL, err := admin.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer adminSQL.Close()
	schema := "invoice_pdf_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if err := admin.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	defer admin.Exec("DROP SCHEMA " + schema + " CASCADE")
	db, err := gorm.Open(postgres.Open(dsn+" search_path="+schema), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	up, err := os.ReadFile("../migrations/0181_create_transaction_invoice_pdfs.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(string(up)).Error; err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "pdf")
	store, err := services.NewTransactionInvoicePDFStore(root)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	repo := repository.NewTransactionInvoicePDFRepository(db)
	id := uuid.New()
	path, checksum, err := store.Write(1, id, strings.NewReader("%PDF-1.7\nfixture"))
	if err != nil {
		t.Fatal(err)
	}
	revision := strings.Repeat("a", 64)
	row := &models.TransactionInvoicePDF{ID: id, InvoiceID: 1, RevisionDigest: revision, RelativePath: path, Status: models.TransactionInvoicePDFStaging}
	if err := repo.CreateStaging(ctx, row); err != nil {
		t.Fatal(err)
	}
	duplicate := &models.TransactionInvoicePDF{ID: uuid.New(), InvoiceID: 1, RevisionDigest: revision, RelativePath: "duplicate.pdf", Status: models.TransactionInvoicePDFStaging}
	if err := repo.CreateStaging(ctx, duplicate); err == nil {
		t.Fatal("duplicate live revision accepted")
	}
	if err := repo.PromoteStaged(ctx, id, checksum); err != nil {
		t.Fatal(err)
	}
	if err := repo.MarkDeletePending(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := NewTransactionInvoicePDFFlow(repo, store, nil, nil).Cleanup(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.ByID(ctx, id); err != nil || got != nil {
		t.Fatalf("metadata after cleanup = %v, err = %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(path))); !os.IsNotExist(err) {
		t.Fatalf("PDF remains after cleanup: %v", err)
	}
	down, err := os.ReadFile("../migrations/0181_create_transaction_invoice_pdfs_down.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(string(down)).Error; err != nil {
		t.Fatal(err)
	}
	if db.Migrator().HasTable("transaction_invoice_pdfs") {
		t.Fatal("rollback did not remove PDF metadata table")
	}
}
