package businessflow

import (
	"encoding/json"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/models"
)

func TestReceiptTransactionResponseFields(t *testing.T) {
	flow := &PaymentFlowImpl{}
	receipt := "11111111-1111-4111-8111-111111111111"
	for _, linked := range []bool{true, false} {
		transaction := &models.Transaction{BalanceBefore: []byte("{}"), BalanceAfter: []byte("{}")}
		if linked {
			transaction.ReceiptMethod = true
			transaction.ReceiptUUID = &receipt
			transaction.ReceiptNote = "  یادداشت\nدوم "
		}
		customer, err := flow.convertTransactionToTransactionHistoryItem(transaction)
		if err != nil {
			t.Fatal(err)
		}
		admin, err := flow.convertTransactionHistoryRecordToTransactionHistoryItem(transaction)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range []any{customer, admin} {
			raw, err := json.Marshal(item)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]any
			if err := json.Unmarshal(raw, &fields); err != nil {
				t.Fatal(err)
			}
			if fields["receipt_method"] != linked || fields["note"] != transaction.ReceiptNote {
				t.Fatalf("fields: %s", raw)
			}
			ref, exists := fields["receipt_uuid"]
			if !exists || (linked && ref != receipt) || (!linked && ref != nil) {
				t.Fatalf("receipt UUID: %s", raw)
			}
		}
	}
}
