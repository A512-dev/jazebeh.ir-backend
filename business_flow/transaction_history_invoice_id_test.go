package businessflow

import (
	"encoding/json"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/google/uuid"
)

func TestTransactionHistoryItemStructuredInvoiceIDJSON(t *testing.T) {
	flow := &PaymentFlowImpl{}
	id := uint(19)
	trx := &models.Transaction{UUID: uuid.New(), BalanceBefore: []byte(`{}`), BalanceAfter: []byte(`{}`), TransactionInvoiceID: &id}
	item, err := flow.convertTransactionToTransactionHistoryItem(trx)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(item)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatal(err)
	}
	if got["transaction_invoice_id"] != float64(id) {
		t.Fatalf("structured invoice id = %v", got["transaction_invoice_id"])
	}
	if _, exists := got["customer_invoice_uuid"]; exists {
		t.Fatalf("unexpected uploaded invoice uuid: %v", got["customer_invoice_uuid"])
	}

	trx.TransactionInvoiceID = nil
	item, err = flow.convertTransactionToTransactionHistoryItem(trx)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err = json.Marshal(item)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatal(err)
	}
	if value, exists := got["transaction_invoice_id"]; !exists || value != nil {
		t.Fatalf("null invoice id expected, got %#v", got["transaction_invoice_id"])
	}
}
