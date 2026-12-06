package businessflow

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type invoiceIntegrationAudit struct{ repository.AuditLogRepository }

func (invoiceIntegrationAudit) Save(context.Context, *models.AuditLog) error { return nil }

type invoiceIntegrationMedia struct {
	repository.MultimediaAssetRepository
}

func (invoiceIntegrationMedia) ExistsByUUID(context.Context, string) (bool, error) { return true, nil }

func TestTransactionInvoiceExclusivityPostgres(t *testing.T) {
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
	schema := "invoice_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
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
	if err := db.Exec(`CREATE TABLE transactions (id BIGSERIAL PRIMARY KEY, uuid UUID NOT NULL, customer_id BIGINT NOT NULL, amount BIGINT NOT NULL, metadata JSONB, updated_at TIMESTAMPTZ, deleted_at TIMESTAMPTZ)`).Error; err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile("../migrations/0176_create_transaction_invoices.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(string(migration)).Error; err != nil {
		t.Fatal(err)
	}
	transactionRepo := repository.NewTransactionRepository(db)
	invoiceRepo := repository.NewTransactionInvoiceRepository(db)
	customerRepo := &transactionInvoiceTestCustomerRepository{customer: &models.Customer{ID: 7}}
	invoiceFlow := NewTransactionInvoiceFlow(invoiceRepo, transactionRepo, customerRepo, db)
	paymentFlow := &PaymentFlowImpl{db: db, transactionRepo: transactionRepo, transactionInvoiceRepo: invoiceRepo, auditRepo: invoiceIntegrationAudit{}, multimediaRepo: invoiceIntegrationMedia{}}
	ctx := context.Background()
	for i := 0; i < 10; i++ {
		transactionUUID := uuid.NewString()
		var id uint
		err := db.Raw(`INSERT INTO transactions (uuid, customer_id, amount, metadata) VALUES (?, 7, 100, '{"source":"payment_callback_increase_customer_free_plus_credit","operation":"increase_customer_free_plus_credit"}') RETURNING id`, transactionUUID).Scan(&id).Error
		if err != nil {
			t.Fatal(err)
		}
		start := make(chan struct{})
		outcomes := make(chan error, 2)
		go func() {
			<-start
			_, err := invoiceFlow.Create(ctx, &dto.CreateTransactionInvoiceRequest{TransactionUUID: transactionUUID})
			outcomes <- err
		}()
		go func() {
			<-start
			_, err := paymentFlow.AddInvoiceToTransaction(ctx, &dto.AdminAddInvoiceToTransactionRequest{TransactionUUID: transactionUUID, CustomerInvoiceUUID: uuid.NewString()}, 1, nil)
			outcomes <- err
		}()
		close(start)
		first, second := <-outcomes, <-outcomes
		if (first == nil) == (second == nil) {
			t.Fatalf("iteration %d: expected one success, got %v and %v", i, first, second)
		}
		failure := first
		if failure == nil {
			failure = second
		}
		if !errors.Is(failure, ErrTransactionInvoiceAlreadyExists) && !errors.Is(failure, ErrTransactionExternalInvoiceExists) {
			t.Fatalf("unexpected conflict: %v", failure)
		}
		transaction, err := transactionRepo.ByID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		invoice, err := invoiceRepo.ByTransactionID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		hasExternal := strings.Contains(string(transaction.Metadata), "customer_invoice_uuid")
		if (invoice != nil) == hasExternal {
			t.Fatal(fmt.Sprintf("iteration %d: invoice=%v metadata=%s", i, invoice != nil, transaction.Metadata))
		}
	}
	transactionUUID := uuid.NewString()
	if err := db.Exec(`INSERT INTO transactions (uuid, customer_id, amount, metadata) VALUES (?, 7, 100, '{"source":"payment_callback_increase_customer_free_plus_credit","operation":"increase_customer_free_plus_credit"}')`, transactionUUID).Error; err != nil {
		t.Fatal(err)
	}
	request := &dto.CreateTransactionInvoiceRequest{TransactionUUID: transactionUUID}
	firstInvoice, err := invoiceFlow.Create(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := invoiceFlow.Create(ctx, request); !errors.Is(err, ErrTransactionInvoiceAlreadyExists) {
		t.Fatalf("duplicate invoice: %v", err)
	}
	if err := invoiceFlow.SoftDelete(ctx, transactionUUID); err != nil {
		t.Fatal(err)
	}
	replacement, err := invoiceFlow.Create(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if replacement.InvoiceNumber <= firstInvoice.InvoiceNumber {
		t.Fatal("replacement invoice number did not increase")
	}
	if err := invoiceFlow.SoftDelete(ctx, transactionUUID); err != nil {
		t.Fatal(err)
	}
	if _, err := paymentFlow.AddInvoiceToTransaction(ctx, &dto.AdminAddInvoiceToTransactionRequest{TransactionUUID: transactionUUID, CustomerInvoiceUUID: uuid.NewString()}, 1, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := invoiceFlow.Create(ctx, request); !errors.Is(err, ErrTransactionExternalInvoiceExists) {
		t.Fatalf("invoice after external link: %v", err)
	}
}
