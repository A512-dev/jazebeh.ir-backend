package migrations

import (
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestInvoiceFloorUpgrade(t *testing.T) {
	dsn := os.Getenv("YAMATA_MIGRATION_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("YAMATA_MIGRATION_TEST_POSTGRES_DSN is not set")
	}
	for _, tc := range []struct {
		name           string
		start, want    int
		alreadyApplied bool
	}{
		{"new installation", 1, 1001, false},
		{"existing issued invoice", 1002, 1002, true},
		{"manually lowered invoice", 30, 30, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			db, err := pgx.Connect(ctx, dsn)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close(ctx)
			exec := func(sql string, args ...any) {
				t.Helper()
				if _, err := db.Exec(ctx, sql, args...); err != nil {
					t.Fatal(err)
				}
			}
			read := func(file string) string {
				t.Helper()
				data, err := os.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}
				return string(data)
			}
			exec("SET search_path = pg_temp")
			exec("CREATE TEMP SEQUENCE transaction_invoice_number_seq; CREATE TEMP TABLE transaction_invoices(invoice_number bigint CONSTRAINT uk_transaction_invoices_invoice_number UNIQUE)")
			exec("INSERT INTO transaction_invoices VALUES ($1)", tc.start)
			if tc.alreadyApplied {
				exec("SELECT setval('transaction_invoice_number_seq', 1002)")
			} else {
				exec(read("0187_raise_transaction_invoice_number_floor.sql"))
			}
			up := read("0197_mark_applied_transaction_invoice_floor.sql")
			exec(up)
			exec(read("0197_mark_applied_transaction_invoice_floor_down.sql"))
			exec(up)
			var minimum int
			if err := db.QueryRow(ctx, "SELECT seqmin FROM pg_sequence WHERE seqrelid = 'transaction_invoice_number_seq'::regclass").Scan(&minimum); err != nil || minimum != 999 {
				t.Fatalf("sequence minimum = %d, error = %v", minimum, err)
			}
			wantNext := 1003
			if !tc.alreadyApplied {
				wantNext = tc.want + 1
			}
			var row struct {
				InvoiceNumber int
				Next          int
			}
			if err := db.QueryRow(ctx, "SELECT invoice_number, nextval('transaction_invoice_number_seq') FROM transaction_invoices").Scan(&row.InvoiceNumber, &row.Next); err != nil {
				t.Fatal(err)
			}
			if row.InvoiceNumber != tc.want || row.Next != wantNext {
				t.Fatalf("after replay got %+v, want invoice %d and next %d", row, tc.want, wantNext)
			}
		})
	}
}
