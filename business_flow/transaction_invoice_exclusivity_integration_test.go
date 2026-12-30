package businessflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
	invoiceresources "github.com/amirphl/Yamata-no-Orochi/templates"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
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
	if err := db.Exec(`CREATE TABLE transactions (id BIGSERIAL PRIMARY KEY, uuid UUID NOT NULL, customer_id BIGINT NOT NULL, wallet_id BIGINT, type TEXT, status TEXT, amount BIGINT NOT NULL, metadata JSONB, created_at TIMESTAMPTZ DEFAULT now(), updated_at TIMESTAMPTZ, deleted_at TIMESTAMPTZ, receipt_method BOOLEAN NOT NULL DEFAULT false, deposit_receipt_id BIGINT)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE TABLE deposit_receipts (id BIGINT PRIMARY KEY, uuid UUID NOT NULL, customer_id BIGINT NOT NULL, status TEXT, note TEXT, deleted_at TIMESTAMPTZ)`).Error; err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile("../migrations/0178_create_transaction_invoices.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(string(migration)).Error; err != nil {
		t.Fatal(err)
	}
	itemsMigration, err := os.ReadFile("../migrations/0180_add_invoice_item_total.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(string(itemsMigration)).Error; err != nil {
		t.Fatal(err)
	}
	pdfMigration, err := os.ReadFile("../migrations/0181_create_transaction_invoice_pdfs.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(string(pdfMigration)).Error; err != nil {
		t.Fatal(err)
	}
	transactionRepo := repository.NewTransactionRepository(db)
	invoiceRepo := repository.NewTransactionInvoiceRepository(db)
	active := true
	customerRepo := &transactionInvoiceTestCustomerRepository{customer: &models.Customer{ID: 7, IsActive: &active}}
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
	if err := db.Exec(`UPDATE transactions SET wallet_id = 3 WHERE uuid = ?`, transactionUUID).Error; err != nil {
		t.Fatal(err)
	}
	request := &dto.CreateTransactionInvoiceRequest{
		TransactionUUID: transactionUUID,
		TransactionInvoiceContentRequest: dto.TransactionInvoiceContentRequest{
			InvoiceDate: optionalString("1405-02-03"), SellerName: optionalString("Stored seller"), SellerNationalID: optionalString("12345678901"),
			SellerRegistrationNumber: optionalString("REG-9"), SellerPostalCode: optionalString("1234567890"), SellerWebsite: optionalString("seller.test"), SellerAddress: optionalString("Tehran"),
			BuyerName: optionalString("Stored buyer"), BuyerNationalID: optionalString("10987654321"), BuyerPhone: optionalString("09120000000"), BuyerPostalCode: optionalString("0987654321"), BuyerAddress: optionalString("Shiraz"),
			BankName: optionalString("Test Bank"), IBAN: optionalString("IR000000000000000000000000"), AccountNumber: optionalString("123"), AccountHolder: optionalString("Stored holder"),
			Tax: optionalInt64(17), Charges: optionalInt64(23), PayableTotal: optionalInt64(456789),
			Items: dto.Optional[[]dto.TransactionInvoiceItemRequest]{Set: true, Value: &[]dto.TransactionInvoiceItemRequest{{ServiceCode: optionalString("SVC"), Description: optionalString("Stored line"), Unit: optionalString("hour"), Quantity: optionalString("1.250"), UnitPrice: optionalInt64(120000), DiscountAmount: optionalInt64(2000), Total: optionalInt64(123456)}}},
		},
	}
	firstInvoice, err := invoiceFlow.Create(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	buyerInvoice, err := invoiceFlow.GetForCustomerByTransactionUUID(ctx, transactionUUID, 7)
	if err != nil {
		t.Fatalf("buyer read: %v", err)
	}
	if buyerInvoice.ID != firstInvoice.ID || buyerInvoice.InvoiceNumber != firstInvoice.InvoiceNumber || buyerInvoice.TransactionUUID != transactionUUID || buyerInvoice.Items == nil {
		t.Fatalf("buyer response did not preserve saved invoice: %#v", buyerInvoice)
	}
	if !reflect.DeepEqual(buyerInvoice, firstInvoice) {
		t.Fatalf("buyer response differs from saved create response: buyer=%+v saved=%+v", buyerInvoice, firstInvoice)
	}
	emptyUUID := uuid.NewString()
	if err := db.Exec(`INSERT INTO transactions (uuid, customer_id, amount, metadata) VALUES (?, 7, 100, '{"source":"payment_callback_increase_customer_free_plus_credit","operation":"increase_customer_free_plus_credit"}')`, emptyUUID).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := invoiceFlow.Create(ctx, &dto.CreateTransactionInvoiceRequest{TransactionUUID: emptyUUID}); err != nil {
		t.Fatalf("create incomplete invoice: %v", err)
	}
	t.Run("content update while allocator locked", func(t *testing.T) {
		holder := db.Begin()
		if holder.Error != nil {
			t.Fatal(holder.Error)
		}
		defer holder.Rollback()
		if err := holder.Exec("SELECT pg_advisory_xact_lock(741852963)").Error; err != nil {
			t.Fatal(err)
		}
		bounded, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if _, err := invoiceFlow.Update(bounded, emptyUUID, &dto.UpdateTransactionInvoiceRequest{}); err != nil {
			t.Fatal(err)
		}
	})
	emptyInvoice, err := invoiceFlow.GetForCustomerByTransactionUUID(ctx, emptyUUID, 7)
	if err != nil {
		t.Fatalf("read incomplete invoice: %v", err)
	}
	if emptyInvoice.Items == nil || len(emptyInvoice.Items) != 0 || emptyInvoice.BuyerNationalID != nil {
		t.Fatalf("incomplete/empty invoice response: %+v", emptyInvoice)
	}
	emptyRevision, err := invoiceresources.RevisionDigest(emptyInvoice)
	if err != nil {
		t.Fatal(err)
	}
	pdfID := uuid.New()
	if err := db.Exec(`INSERT INTO transaction_invoice_pdfs (id, invoice_id, revision_digest, relative_file_path, file_sha256, status) VALUES (?, ?, ?, ?, ?, 'ready')`, pdfID, emptyInvoice.ID, emptyRevision, "saved.pdf", strings.Repeat("a", 64)).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := invoiceFlow.Update(ctx, emptyUUID, &dto.UpdateTransactionInvoiceRequest{}); err != nil {
		t.Fatal(err)
	}
	var pdfStatus string
	if err := db.Raw(`SELECT status FROM transaction_invoice_pdfs WHERE id = ?`, pdfID).Scan(&pdfStatus).Error; err != nil {
		t.Fatal(err)
	}
	if pdfStatus != "ready" {
		t.Fatalf("unchanged invoice retired PDF: %s", pdfStatus)
	}
	if _, err := invoiceFlow.Update(ctx, emptyUUID, &dto.UpdateTransactionInvoiceRequest{TransactionInvoiceContentRequest: dto.TransactionInvoiceContentRequest{SellerName: optionalString("Changed seller")}}); err != nil {
		t.Fatal(err)
	}
	if err := db.Raw(`SELECT status FROM transaction_invoice_pdfs WHERE id = ?`, pdfID).Scan(&pdfStatus).Error; err != nil {
		t.Fatal(err)
	}
	if pdfStatus != "delete_pending" {
		t.Fatalf("printable edit left PDF status %s", pdfStatus)
	}
	if err := db.Exec(`UPDATE transaction_invoice_pdfs SET status = 'ready' WHERE id = ?`, pdfID).Error; err != nil {
		t.Fatal(err)
	}
	if err := invoiceFlow.SoftDelete(ctx, emptyUUID); err != nil {
		t.Fatal(err)
	}
	if err := db.Raw(`SELECT status FROM transaction_invoice_pdfs WHERE id = ?`, pdfID).Scan(&pdfStatus).Error; err != nil {
		t.Fatal(err)
	}
	if pdfStatus != "delete_pending" {
		t.Fatalf("deleted invoice left PDF status %s", pdfStatus)
	}
	if buyerInvoice.InvoiceDate == nil || *buyerInvoice.InvoiceDate != "1405-02-03" || buyerInvoice.SellerName == nil || *buyerInvoice.SellerName != "Stored seller" || buyerInvoice.BuyerName == nil || *buyerInvoice.BuyerName != "Stored buyer" || buyerInvoice.BankName == nil || *buyerInvoice.BankName != "Test Bank" || buyerInvoice.IBAN == nil || *buyerInvoice.IBAN != "IR000000000000000000000000" || buyerInvoice.ServiceSubtotal == nil || *buyerInvoice.ServiceSubtotal != 121456 || buyerInvoice.Tax == nil || *buyerInvoice.Tax != 17 || buyerInvoice.Charges == nil || *buyerInvoice.Charges != 23 || buyerInvoice.PayableTotal == nil || *buyerInvoice.PayableTotal != 456789 {
		encoded, _ := json.Marshal(buyerInvoice)
		t.Fatalf("buyer read changed saved header fields: %s", encoded)
	}
	if len(buyerInvoice.Items) != 1 || buyerInvoice.Items[0].Quantity == nil || *buyerInvoice.Items[0].Quantity != "1.250" || buyerInvoice.Items[0].Total == nil || *buyerInvoice.Items[0].Total != 123456 || buyerInvoice.Items[0].UnitPrice == nil || *buyerInvoice.Items[0].UnitPrice != 120000 || buyerInvoice.Items[0].DiscountAmount == nil || *buyerInvoice.Items[0].DiscountAmount != 2000 {
		t.Fatalf("buyer read changed saved item precision/amounts: %#v", buyerInvoice.Items)
	}
	historyRows, historyCount, err := transactionRepo.GetHistoryWithMetadata(ctx, 3, 7, nil, nil, nil, nil, 100, 0)
	if err != nil {
		t.Fatalf("customer history query: %v", err)
	}
	if historyCount != 1 || len(historyRows) != 1 || historyRows[0].TransactionInvoiceID == nil || *historyRows[0].TransactionInvoiceID != firstInvoice.ID {
		t.Fatalf("customer history invoice projection count=%d rows=%+v", historyCount, historyRows)
	}
	queryCounter := &invoiceHistoryQueryCounter{}
	countingRepo := repository.NewTransactionRepository(db.Session(&gorm.Session{Logger: queryCounter}))
	pageTwoUUID := uuid.NewString()
	if err := db.Exec(`INSERT INTO transactions (uuid, customer_id, wallet_id, type, status, amount, metadata, created_at) VALUES (?, 7, 3, 'credit', 'completed', 200, '{"source":"payment_callback_increase_customer_free_plus_credit","operation":"increase_customer_free_plus_credit"}', now() + interval '1 second')`, pageTwoUUID).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO transactions (uuid, customer_id, wallet_id, type, status, amount, metadata) VALUES (?, 7, 3, 'credit', 'completed', 300, '{"source":"unlisted","operation":"unlisted"}')`, uuid.NewString()).Error; err != nil {
		t.Fatal(err)
	}
	creditType := models.TransactionTypeCredit
	completed := models.TransactionStatus("completed")
	var pageTwoCreatedAt time.Time
	if err := db.Raw(`SELECT created_at FROM transactions WHERE uuid = ?`, pageTwoUUID).Scan(&pageTwoCreatedAt).Error; err != nil {
		t.Fatal(err)
	}
	historyRows, historyCount, err = transactionRepo.GetHistoryWithMetadata(ctx, 3, 7, &pageTwoCreatedAt, &pageTwoCreatedAt, &creditType, &completed, 1, 0)
	if err != nil {
		t.Fatalf("filtered customer history: %v", err)
	}
	if historyCount != 1 || len(historyRows) != 1 || historyRows[0].UUID.String() != pageTwoUUID {
		t.Fatalf("filtered/paginated history count=%d rows=%+v", historyCount, historyRows)
	}
	assertCustomerHistoryInvoiceID(t, ctx, transactionRepo, pageTwoUUID, nil)
	for i := 0; i < 8; i++ {
		if err := db.Exec(`INSERT INTO transactions (uuid, customer_id, wallet_id, type, status, amount, metadata) VALUES (?, 7, 3, 'credit', 'completed', 10, '{"source":"payment_callback_increase_customer_free_plus_credit","operation":"increase_customer_free_plus_credit"}')`, uuid.NewString()).Error; err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := countingRepo.GetHistoryWithMetadata(ctx, 3, 7, nil, nil, nil, nil, 100, 0); err != nil {
		t.Fatal(err)
	}
	if queryCounter.InvoiceQueries() != 2 {
		t.Fatalf("history used %d invoice queries, want count + page query only", queryCounter.InvoiceQueries())
	}
	zero := int64(0)
	if _, err := invoiceFlow.Update(ctx, transactionUUID, &dto.UpdateTransactionInvoiceRequest{TransactionInvoiceContentRequest: dto.TransactionInvoiceContentRequest{Tax: optionalInt64(zero), PayableTotal: optionalInt64(zero)}}); err != nil {
		t.Fatal(err)
	}
	updatedBuyerInvoice, err := invoiceFlow.GetForCustomerByTransactionUUID(ctx, transactionUUID, 7)
	if err != nil {
		t.Fatalf("buyer read after admin update: %v", err)
	}
	if updatedBuyerInvoice.Tax == nil || *updatedBuyerInvoice.Tax != 0 || updatedBuyerInvoice.PayableTotal == nil || *updatedBuyerInvoice.PayableTotal != 0 {
		t.Fatalf("buyer read did not preserve explicit zero values: %#v", updatedBuyerInvoice)
	}
	if _, err := invoiceFlow.Create(ctx, request); !errors.Is(err, ErrTransactionInvoiceAlreadyExists) {
		t.Fatalf("duplicate invoice: %v", err)
	}
	if err := invoiceFlow.SoftDelete(ctx, transactionUUID); err != nil {
		t.Fatal(err)
	}
	assertCustomerHistoryInvoiceID(t, ctx, transactionRepo, transactionUUID, nil)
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
	assertCustomerHistoryInvoiceID(t, ctx, transactionRepo, transactionUUID, nil)
	if _, err := paymentFlow.AddInvoiceToTransaction(ctx, &dto.AdminAddInvoiceToTransactionRequest{TransactionUUID: transactionUUID, CustomerInvoiceUUID: uuid.NewString()}, 1, nil); err != nil {
		t.Fatal(err)
	}
	assertCustomerHistoryInvoiceID(t, ctx, transactionRepo, transactionUUID, nil)
	if _, err := invoiceFlow.Create(ctx, request); !errors.Is(err, ErrTransactionExternalInvoiceExists) {
		t.Fatalf("invoice after external link: %v", err)
	}

	// A detach keeps unrelated JSONB values intact and permits a replacement structured invoice.
	var stored string
	if err := db.Raw(`SELECT metadata->>'customer_invoice_uuid' FROM transactions WHERE uuid = ?`, transactionUUID).Scan(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`UPDATE transactions SET metadata = jsonb_set(metadata, '{nested}', '{"number":9007199254740993}'::jsonb) WHERE uuid = ?`, transactionUUID).Error; err != nil {
		t.Fatal(err)
	}
	transactionID := uuid.MustParse(transactionUUID)
	result, err := paymentFlow.DetachInvoiceFromTransaction(ctx, transactionID, 1, nil)
	if err != nil || !result.Detached {
		t.Fatalf("detach: result=%+v err=%v", result, err)
	}
	var preserved string
	if err := db.Raw(`SELECT metadata->'nested'->>'number' FROM transactions WHERE uuid = ?`, transactionUUID).Scan(&preserved).Error; err != nil || preserved != "9007199254740993" {
		t.Fatalf("nested value=%s err=%v", preserved, err)
	}
	result, err = paymentFlow.DetachInvoiceFromTransaction(ctx, transactionID, 1, nil)
	if err != nil || result.Detached {
		t.Fatalf("repeat detach: result=%+v err=%v", result, err)
	}
	finalReplacement, err := invoiceFlow.Create(ctx, request)
	if err != nil {
		t.Fatalf("structured replacement: %v", err)
	}
	assertCustomerHistoryInvoiceID(t, ctx, transactionRepo, transactionUUID, &finalReplacement.ID)
	// The admin list projects the same active ID as the document endpoint.
	if err := db.Exec(`CREATE TABLE customers (id BIGINT PRIMARY KEY, account_type_id BIGINT, deleted_at TIMESTAMPTZ)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE TABLE account_types (id BIGINT PRIMARY KEY, deleted_at TIMESTAMPTZ)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO customers (id) VALUES (7)`).Error; err != nil {
		t.Fatal(err)
	}
	rows, err := transactionRepo.GetAdminListWithCustomer(ctx, models.TransactionFilter{}, "id DESC", 100, 0)
	if err != nil {
		t.Fatalf("list projection: %v", err)
	}
	detail, err := invoiceFlow.GetByTransactionUUID(ctx, transactionUUID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, row := range rows {
		if row.UUID == transactionID {
			found = true
			if row.TransactionInvoiceID == nil || *row.TransactionInvoiceID != detail.ID {
				t.Fatalf("list invoice ID=%v detail=%d", row.TransactionInvoiceID, detail.ID)
			}
		}
	}
	if !found {
		t.Fatal("transaction absent from admin list")
	}
	// Shared transaction locks permit simultaneous buyer reads.
	var concurrentID uint
	if err := db.Raw(`SELECT id FROM transactions WHERE uuid = ?`, transactionUUID).Scan(&concurrentID).Error; err != nil {
		t.Fatal(err)
	}
	firstLocked := make(chan struct{})
	secondLocked := make(chan struct{})
	releaseReaders := make(chan struct{})
	reader := func(locked chan<- struct{}) {
		if err := repository.WithTransaction(ctx, db, func(txCtx context.Context) error {
			if err := repository.LockTransactionForShare(txCtx, concurrentID); err != nil {
				return err
			}
			close(locked)
			<-releaseReaders
			return nil
		}); err != nil {
			t.Errorf("shared reader transaction: %v", err)
		}
	}
	go reader(firstLocked)
	select {
	case <-firstLocked:
	case <-time.After(5 * time.Second):
		t.Fatal("first shared reader did not acquire lock")
	}
	go reader(secondLocked)
	select {
	case <-secondLocked:
	case <-time.After(5 * time.Second):
		close(releaseReaders)
		t.Fatal("second shared reader blocked behind first")
	}
	close(releaseReaders)
	// A buyer read waits behind an admin update lock and observes the committed replacement.
	writerLocked := make(chan struct{})
	releaseWriter := make(chan struct{})
	writerDone := make(chan error, 1)
	updatedBuyer := "Updated while locked"
	go func() {
		writerDone <- repository.WithTransaction(ctx, db, func(txCtx context.Context) error {
			if err := repository.LockTransactionForUpdate(txCtx, concurrentID); err != nil {
				return err
			}
			close(writerLocked)
			<-releaseWriter
			invoice, err := invoiceRepo.ByTransactionID(txCtx, concurrentID)
			if err != nil {
				return err
			}
			invoice.BuyerName = &updatedBuyer
			return invoiceRepo.UpdateWithItems(txCtx, invoice, nil, false, false)
		})
	}()
	select {
	case <-writerLocked:
	case <-time.After(5 * time.Second):
		t.Fatal("writer did not acquire update lock")
	}
	buyerDone := make(chan *dto.TransactionInvoiceResponse, 1)
	buyerErr := make(chan error, 1)
	go func() {
		response, err := invoiceFlow.GetForCustomerByTransactionUUID(ctx, transactionUUID, 7)
		buyerDone <- response
		buyerErr <- err
	}()
	waitForInvoiceLockWait(t, db, "FOR SHARE")
	close(releaseWriter)
	if err := <-writerDone; err != nil {
		t.Fatalf("writer update: %v", err)
	}
	response := <-buyerDone
	if err := <-buyerErr; err != nil {
		t.Fatalf("buyer read after writer: %v", err)
	}
	if response.BuyerName == nil || *response.BuyerName != updatedBuyer {
		t.Fatalf("buyer saw stale invoice: %#v", response.BuyerName)
	}
	// An admin update waits behind a held buyer shared lock.
	readerLocked := make(chan struct{})
	releaseBuyer := make(chan struct{})
	readerDone := make(chan error, 1)
	go func() {
		readerDone <- repository.WithTransaction(ctx, db, func(txCtx context.Context) error {
			if err := repository.LockTransactionForShare(txCtx, concurrentID); err != nil {
				return err
			}
			close(readerLocked)
			<-releaseBuyer
			return nil
		})
	}()
	select {
	case <-readerLocked:
	case <-time.After(5 * time.Second):
		t.Fatal("buyer did not acquire shared lock")
	}
	adminDone := make(chan error, 1)
	go func() {
		_, err := invoiceFlow.Update(ctx, transactionUUID, &dto.UpdateTransactionInvoiceRequest{TransactionInvoiceContentRequest: dto.TransactionInvoiceContentRequest{BuyerName: optionalString("Writer after reader")}})
		adminDone <- err
	}()
	waitForInvoiceLockWait(t, db, "FOR UPDATE")
	close(releaseBuyer)
	if err := <-readerDone; err != nil {
		t.Fatalf("reader transaction: %v", err)
	}
	if err := <-adminDone; err != nil {
		t.Fatalf("admin update after reader: %v", err)
	}
	// A bounded read blocked by a writer exits on cancellation, and a later read can lock.
	lockHeld := make(chan struct{})
	releaseLock := make(chan struct{})
	lockDone := make(chan error, 1)
	go func() {
		lockDone <- repository.WithTransaction(ctx, db, func(txCtx context.Context) error {
			if err := repository.LockTransactionForUpdate(txCtx, concurrentID); err != nil {
				return err
			}
			close(lockHeld)
			<-releaseLock
			return nil
		})
	}()
	select {
	case <-lockHeld:
	case <-time.After(5 * time.Second):
		t.Fatal("writer lock was not acquired")
	}
	boundedCtx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	_, boundedErr := invoiceFlow.GetForCustomerByTransactionUUID(boundedCtx, transactionUUID, 7)
	cancel()
	if boundedErr == nil {
		close(releaseLock)
		t.Fatal("bounded buyer read unexpectedly succeeded")
	}
	close(releaseLock)
	if err := <-lockDone; err != nil {
		t.Fatalf("release writer lock: %v", err)
	}
	if _, err := invoiceFlow.GetForCustomerByTransactionUUID(ctx, transactionUUID, 7); err != nil {
		t.Fatalf("read after canceled lock: %v", err)
	}
	if _, err := paymentFlow.DetachInvoiceFromTransaction(ctx, transactionID, 1, nil); !errors.Is(err, ErrTransactionInvoiceAlreadyExists) {
		t.Fatalf("structured conflict: %v", err)
	}
	if err := invoiceFlow.SoftDelete(ctx, transactionUUID); err != nil {
		t.Fatal(err)
	}
	replacementFile := uuid.New()
	if _, err := paymentFlow.AddInvoiceToTransaction(ctx, &dto.AdminAddInvoiceToTransactionRequest{TransactionUUID: transactionUUID, CustomerInvoiceUUID: replacementFile.String()}, 1, nil); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan *dto.AdminDetachInvoiceResponse, 2)
	failures := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			<-start
			result, err := paymentFlow.DetachInvoiceFromTransaction(ctx, transactionID, 1, nil)
			results <- result
			failures <- err
		}()
	}
	close(start)
	firstResult, secondResult := <-results, <-results
	if err := <-failures; err != nil {
		t.Fatal(err)
	}
	if err := <-failures; err != nil {
		t.Fatal(err)
	}
	if firstResult.Detached == secondResult.Detached {
		t.Fatalf("concurrent results: %+v %+v", firstResult, secondResult)
	}
	for _, value := range []string{`""`, `42`, `"00000000-0000-0000-0000-000000000000"`, `"invalid"`} {
		if err := db.Exec(`UPDATE transactions SET metadata = jsonb_set(metadata, '{customer_invoice_uuid}', ?::jsonb) WHERE uuid = ?`, value, transactionUUID).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := paymentFlow.DetachInvoiceFromTransaction(ctx, transactionID, 1, nil); !errors.Is(err, ErrTransactionInvoiceAssociationInvalid) {
			t.Fatalf("association %s: %v", value, err)
		}
	}
	t.Run("manual ceiling preserves automatic allocation", func(t *testing.T) {
		maximum := uint64(math.MaxInt64)
		req := &dto.UpdateTransactionInvoiceRequest{TransactionInvoiceContentRequest: dto.TransactionInvoiceContentRequest{InvoiceNumber: dto.Optional[uint64]{Set: true, Value: &maximum}}}
		manualUUID := uuid.NewString()
		if err := db.Exec("INSERT INTO transactions (uuid,customer_id,amount) VALUES (?,7,100)", manualUUID).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := invoiceFlow.Create(ctx, &dto.CreateTransactionInvoiceRequest{TransactionUUID: manualUUID}); err != nil {
			t.Fatal(err)
		}
		if _, err := invoiceFlow.Update(ctx, manualUUID, req); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 2; i++ {
			txUUID := uuid.NewString()
			if err := db.Exec("INSERT INTO transactions (uuid,customer_id,amount) VALUES (?,7,100)", txUUID).Error; err != nil {
				t.Fatal(err)
			}
			invoice, err := invoiceFlow.Create(ctx, &dto.CreateTransactionInvoiceRequest{TransactionUUID: txUUID})
			if err != nil {
				t.Fatal(err)
			}
			if invoice.InvoiceNumber < 1000 || invoice.InvoiceNumber == maximum {
				t.Fatalf("automatic number %d", invoice.InvoiceNumber)
			}
		}
	})

}

func assertCustomerHistoryInvoiceID(t *testing.T, ctx context.Context, repo repository.TransactionRepository, transactionUUID string, want *uint) {
	t.Helper()
	rows, _, err := repo.GetHistoryWithMetadata(ctx, 3, 7, nil, nil, nil, nil, 100, 0)
	if err != nil {
		t.Fatalf("history invoice lookup: %v", err)
	}
	for _, row := range rows {
		if row.UUID.String() != transactionUUID {
			continue
		}
		if (row.TransactionInvoiceID == nil) != (want == nil) || (want != nil && *row.TransactionInvoiceID != *want) {
			t.Fatalf("history invoice ID=%v want=%v", row.TransactionInvoiceID, want)
		}
		return
	}
	t.Fatalf("transaction %s absent from customer history", transactionUUID)
}

type invoiceHistoryQueryCounter struct {
	mu             sync.Mutex
	invoiceQueries int
}

func (l *invoiceHistoryQueryCounter) LogMode(logger.LogLevel) logger.Interface    { return l }
func (*invoiceHistoryQueryCounter) Info(context.Context, string, ...interface{})  {}
func (*invoiceHistoryQueryCounter) Warn(context.Context, string, ...interface{})  {}
func (*invoiceHistoryQueryCounter) Error(context.Context, string, ...interface{}) {}
func (l *invoiceHistoryQueryCounter) Trace(_ context.Context, _ time.Time, fc func() (string, int64), _ error) {
	sql, _ := fc()
	if strings.Contains(strings.ToLower(sql), "transaction_invoices") {
		l.mu.Lock()
		l.invoiceQueries++
		l.mu.Unlock()
	}
}
func (l *invoiceHistoryQueryCounter) InvoiceQueries() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.invoiceQueries
}

func waitForInvoiceLockWait(t *testing.T, db *gorm.DB, queryFragment string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var waiting bool
		if err := db.Raw(`SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND query ILIKE ?)`, "%"+queryFragment+"%").Scan(&waiting).Error; err != nil {
			t.Fatal(err)
		}
		if waiting {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("no PostgreSQL lock wait observed for query containing %q", queryFragment)
}
