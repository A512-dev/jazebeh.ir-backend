package repository

import (
	"context"
	"os"
	"strings"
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
	migration, err := os.ReadFile("../migrations/0192_index_receipt_payment_links.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(string(migration)).Error; err != nil {
		t.Fatal(err)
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
	receipts := []*models.DepositReceipt{{ID: 1, Status: models.DepositReceiptStatusApproved}}
	txs := []*models.Transaction{{ID: 2, Type: models.TransactionTypeDeposit, Status: models.TransactionStatusCompleted, Metadata: []byte(meta)}}
	if err := enrichReceiptLinks(db, receipts); err != nil {
		t.Fatal(err)
	}
	if err := enrichTransactionReceiptLinks(db, txs); err != nil {
		t.Fatal(err)
	}
	if r := receipts[0]; r.TransactionUUID == nil || *r.TransactionUUID != transaction || r.TransactionInvoiceID == nil || *r.TransactionInvoiceID != 9 {
		t.Fatalf("receipt link: %+v", r)
	}
	if tr := txs[0]; !tr.ReceiptMethod || tr.ReceiptUUID == nil || *tr.ReceiptUUID != receipt || tr.ReceiptNote != note {
		t.Fatalf("transaction link: %+v", tr)
	}
	// Exercise the reverse lookup with a larger unrelated payment population.
	exec(`INSERT INTO payment_requests
 SELECT n, 42, 7, gen_random_uuid(), 'completed',
 jsonb_build_object('source','deposit_receipt','deposit_receipt_uuid',gen_random_uuid()::text), NULL
 FROM generate_series(100,20100) AS n`)
	exec("ANALYZE payment_requests")
	query := db.ToSQL(func(tx *gorm.DB) *gorm.DB {
		return receiptLinksQuery(tx).Where("r.id IN ?", []uint{1}).Find(&[]receiptTransactionLink{})
	})
	var plan []string
	if err := db.Raw("EXPLAIN (ANALYZE, BUFFERS) " + query).Scan(&plan).Error; err != nil {
		t.Fatal(err)
	}
	t.Log(strings.Join(plan, "\n"))
	if !strings.Contains(strings.Join(plan, "\n"), "idx_payment_requests_receipt_link") {
		t.Fatal("reverse lookup did not use receipt index")
	}
	// Compare with the same query before the index, then restore the migration.
	down, err := os.ReadFile("../migrations/0192_index_receipt_payment_links_down.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec(string(down))
	var baseline []string
	if err := db.Raw("EXPLAIN (ANALYZE, BUFFERS) " + query).Scan(&baseline).Error; err != nil {
		t.Fatal(err)
	}
	t.Log("Without receipt index:\n" + strings.Join(baseline, "\n"))
	exec(string(migration))
	exec("UPDATE deposit_receipts SET note = ''")
	if err := enrichTransactionReceiptLinks(db, txs); err != nil {
		t.Fatal(err)
	}
	if !txs[0].ReceiptMethod || txs[0].ReceiptUUID == nil || txs[0].ReceiptNote != "" {
		t.Fatal("empty note must retain receipt identity")
	}
	exec("UPDATE deposit_receipts SET note = ?", note)
	exec("UPDATE deposit_receipts SET customer_id=43")
	if err := enrichTransactionReceiptLinks(db, txs); err != nil {
		t.Fatal(err)
	}
	if txs[0].ReceiptUUID != nil || txs[0].ReceiptNote != "" {
		t.Fatal("cross-customer receipt was exposed")
	}
	exec("UPDATE deposit_receipts SET customer_id=42")
	exec("UPDATE payment_requests SET metadata=metadata || jsonb_build_object('deposit_receipt_uuid','invalid') WHERE id=12")
	if err := enrichTransactionReceiptLinks(db, txs); err != nil {
		t.Fatal(err)
	}
	if txs[0].ReceiptUUID != nil || txs[0].ReceiptNote != "" {
		t.Fatal("malformed receipt ID was exposed")
	}
	exec("UPDATE payment_requests SET metadata=metadata || jsonb_build_object('deposit_receipt_uuid',?::text) WHERE id=12", receipt)
	exec("UPDATE transaction_invoices SET deleted_at=now()")
	exec("UPDATE transactions SET metadata=metadata || jsonb_build_object('customer_invoice_uuid',?::text)", uploaded)
	receipts[0] = &models.DepositReceipt{ID: 1, Status: models.DepositReceiptStatusApproved}
	if err := enrichReceiptLinks(db, receipts); err != nil {
		t.Fatal(err)
	}
	if r := receipts[0]; r.TransactionInvoiceID != nil || r.CustomerInvoiceUUID == nil || *r.CustomerInvoiceUUID != uploaded {
		t.Fatalf("uploaded invoice link: %+v", r)
	}
	exec("INSERT INTO transactions SELECT 3, ?::uuid, customer_id, wallet_id, correlation_id, status, type, metadata, deleted_at FROM transactions WHERE id=2", uuid.NewString())
	receipts[0] = &models.DepositReceipt{ID: 1, Status: models.DepositReceiptStatusApproved}
	if err := enrichReceiptLinks(db, receipts); err != nil {
		t.Fatal(err)
	}
	if err := enrichTransactionReceiptLinks(db, txs); err != nil {
		t.Fatal(err)
	}
	if receipts[0].TransactionUUID != nil || txs[0].ReceiptUUID != nil || txs[0].ReceiptNote != "" || !txs[0].ReceiptMethod {
		t.Fatal("ambiguous links must be hidden")
	}
	exec("DELETE FROM transactions WHERE id=3")
	exec("UPDATE deposit_receipts SET deleted_at=now()")
	if err := enrichTransactionReceiptLinks(db, txs); err != nil {
		t.Fatal(err)
	}
	if tr := txs[0]; !tr.ReceiptMethod || tr.ReceiptUUID != nil || tr.ReceiptNote != "" {
		t.Fatalf("deleted receipt link: %+v", tr)
	}
}
