package repository

import (
	"context"
	"os"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestReceiptTransactionLinksPostgres(t *testing.T) {
	dsn := os.Getenv("YAMATA_RECEIPT_LINK_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("YAMATA_RECEIPT_LINK_TEST_POSTGRES_DSN is not set")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	schema := "receipt_links_" + uuid.New().String()[:8]
	if err := db.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	scoped, err := gorm.Open(postgres.Open(postgresDSNWithSearchPath(dsn, schema)), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := scoped.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	db = scoped.WithContext(context.Background())
	for _, ddl := range []string{
		"CREATE TABLE deposit_receipts (id bigint PRIMARY KEY, uuid uuid UNIQUE, customer_id bigint, status text, note text, deleted_at timestamp)",
		"CREATE TABLE payment_requests (id bigint PRIMARY KEY, customer_id bigint, wallet_id bigint, correlation_id uuid, status text, metadata jsonb, deleted_at timestamp)",
		"CREATE TABLE transactions (id bigint PRIMARY KEY, uuid uuid, customer_id bigint, wallet_id bigint, correlation_id uuid, status text, type text, metadata jsonb, deleted_at timestamp)",
		"CREATE INDEX ON transactions(correlation_id)",
		"CREATE TABLE transaction_invoices (id bigint PRIMARY KEY, transaction_id bigint, deleted_at timestamp)",
	} {
		if err := db.Exec(ddl).Error; err != nil {
			t.Fatal(err)
		}
	}
	receipt, correlation, transaction, uploaded := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	note := "  پرداخت\nدوم "
	exec := func(query string, args ...any) {
		t.Helper()
		if err := db.Exec(query, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO deposit_receipts VALUES (1, ?, 42, 'approved', ?, NULL)", receipt, note)
	exec("INSERT INTO payment_requests VALUES (12, 42, 7, ?, 'completed', jsonb_build_object('source','deposit_receipt','deposit_receipt_uuid',?::text), NULL)", correlation, receipt)
	meta := `{"source":"payment_callback_increase_customer_free_plus_credit","operation":"increase_customer_free_plus_credit","payment_request_id":12,"payment_channel":"admin_direct_charge"}`
	exec("INSERT INTO transactions VALUES (2, ?, 42, 7, ?, 'completed','deposit',?::jsonb,NULL)", transaction, correlation, meta)
	exec("INSERT INTO transaction_invoices VALUES (9,2,NULL)")
	// A second unrelated receipt with two matching credits must stay unlinked.
	ambiguousReceipt, ambiguousCorrelation := uuid.NewString(), uuid.NewString()
	exec("INSERT INTO deposit_receipts VALUES (3, ?, 42, 'approved', '', NULL)", ambiguousReceipt)
	exec("INSERT INTO payment_requests VALUES (13, 42, 7, ?, 'completed', jsonb_build_object('source','deposit_receipt','deposit_receipt_uuid',?::text), NULL)", ambiguousCorrelation, ambiguousReceipt)
	exec("INSERT INTO transactions VALUES (3, ?, 42, 7, ?, 'completed','deposit',?::jsonb,NULL), (4, ?, 42, 7, ?, 'completed','deposit',?::jsonb,NULL)", uuid.NewString(), ambiguousCorrelation, `{"source":"payment_callback_increase_customer_free_plus_credit","operation":"increase_customer_free_plus_credit","payment_request_id":13}`, uuid.NewString(), ambiguousCorrelation, `{"source":"payment_callback_increase_customer_free_plus_credit","operation":"increase_customer_free_plus_credit","payment_request_id":13}`)
	migration, err := os.ReadFile("../migrations/0193_persist_receipt_transaction_links.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec(string(migration))
	ctx := context.Background()
	receiptRepo := NewDepositReceiptRepository(db)
	transactionRepo := NewTransactionRepository(db)
	readReceipt := func() *models.DepositReceipt {
		t.Helper()
		rows, err := receiptRepo.List(ctx, models.DepositReceiptFilter{}, 50, 0, "id DESC")
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			if r.ID == 3 && r.TransactionUUID != nil {
				t.Fatal("ambiguous receipt linked")
			}
		}
		for _, r := range rows {
			if r.ID == 1 {
				return r
			}
		}
		t.Fatal("receipt missing")
		return nil
	}
	readTransaction := func() *models.Transaction {
		t.Helper()
		rows, total, err := transactionRepo.GetHistoryWithMetadata(ctx, 7, 42, nil, nil, nil, nil, 20, 0)
		if err != nil {
			t.Fatal(err)
		}
		if total != 3 || len(rows) != 3 {
			t.Fatalf("history count=%d rows=%d", total, len(rows))
		}
		for _, tr := range rows {
			if tr.ID == 3 || tr.ID == 4 {
				if !tr.ReceiptMethod || tr.DepositReceiptID != nil || tr.ReceiptUUID != nil {
					t.Fatal("ambiguous transaction linked")
				}
			}
		}
		for _, tr := range rows {
			if tr.ID == 2 {
				return tr
			}
		}
		t.Fatal("transaction missing")
		return nil
	}
	r := readReceipt()
	if r.TransactionUUID == nil || *r.TransactionUUID != transaction || r.TransactionInvoiceID == nil || *r.TransactionInvoiceID != 9 {
		t.Fatalf("receipt link: %+v", r)
	}
	tr := readTransaction()
	if !tr.ReceiptMethod || tr.DepositReceiptID == nil || *tr.DepositReceiptID != 1 || tr.ReceiptUUID == nil || *tr.ReceiptUUID != receipt || tr.ReceiptNote != note {
		t.Fatalf("transaction link: %+v", tr)
	}

	// Reads no longer depend on the legacy payment request metadata.
	exec("DELETE FROM payment_requests")
	tr = readTransaction()
	if tr.ReceiptUUID == nil || tr.ReceiptNote != note {
		t.Fatal("persisted link lost")
	}
	exec("UPDATE transaction_invoices SET deleted_at=now()")
	if r = readReceipt(); r.TransactionInvoiceID != nil || r.TransactionUUID == nil {
		t.Fatal("deleted invoice still exposed")
	}
	exec("UPDATE transactions SET metadata=metadata || jsonb_build_object('customer_invoice_uuid',?::text) WHERE id=2", uploaded)
	if r = readReceipt(); r.CustomerInvoiceUUID == nil || *r.CustomerInvoiceUUID != uploaded {
		t.Fatal("uploaded invoice missing")
	}
	exec("UPDATE transactions SET metadata=metadata-'customer_invoice_uuid' WHERE id=2")
	if r = readReceipt(); r.CustomerInvoiceUUID != nil {
		t.Fatal("detached invoice still exposed")
	}
	exec("UPDATE deposit_receipts SET customer_id=43 WHERE id=1")
	if r = readReceipt(); r.TransactionUUID != nil {
		t.Fatal("cross-customer transaction exposed")
	}
	if tr = readTransaction(); tr.ReceiptUUID != nil || tr.ReceiptNote != "" {
		t.Fatal("cross-customer receipt exposed")
	}
	exec("UPDATE deposit_receipts SET customer_id=42, note='' WHERE id=1")
	if tr = readTransaction(); !tr.ReceiptMethod || tr.ReceiptUUID == nil || tr.ReceiptNote != "" {
		t.Fatal("empty note lost receipt identity")
	}
	exec("UPDATE deposit_receipts SET deleted_at=now() WHERE id=1")
	if tr = readTransaction(); !tr.ReceiptMethod || tr.ReceiptUUID != nil || tr.ReceiptNote != "" {
		t.Fatal("deleted receipt exposed")
	}
	// New payments can store the link without any payment request lookup.
	newReceipt, newTransaction := uuid.NewString(), uuid.NewString()
	exec("INSERT INTO deposit_receipts VALUES (5, ?, 42, 'approved', 'new note', NULL)", newReceipt)
	exec("INSERT INTO transactions (id,uuid,customer_id,wallet_id,correlation_id,status,type,metadata,receipt_method,deposit_receipt_id) VALUES (6,?,42,7,?,'completed','deposit',?::jsonb,true,5)", newTransaction, uuid.NewString(), meta)
	rows, err := receiptRepo.List(ctx, models.DepositReceiptFilter{}, 1, 0, "id DESC")
	if err != nil || len(rows) != 1 || rows[0].TransactionUUID == nil || *rows[0].TransactionUUID != newTransaction {
		t.Fatalf("new receipt lookup: %v / %+v", err, rows)
	}
	if err := db.Exec("UPDATE transactions SET deposit_receipt_id=5 WHERE id=2").Error; err == nil {
		t.Fatal("duplicate receipt link was accepted")
	}
	down, err := os.ReadFile("../migrations/0193_persist_receipt_transaction_links_down.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec(string(down))
}
