package repository

import (
	"encoding/json"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Both directions require the same immutable payment identity and depositor entry.
// Text comparisons on metadata avoid casts of malformed historical identifiers.
const receiptPaymentPredicate = `p.deleted_at IS NULL AND p.status = 'completed'
 AND p.metadata->>'source' = 'deposit_receipt'`
const receiptCreditJoin = `t.deleted_at IS NULL AND t.status = 'completed' AND t.type = 'deposit'
 AND t.metadata->>'source' = 'payment_callback_increase_customer_free_plus_credit'
 AND t.metadata->>'operation' = 'increase_customer_free_plus_credit'
 AND t.correlation_id = p.correlation_id AND t.customer_id = p.customer_id
 AND t.wallet_id = p.wallet_id AND t.metadata->>'payment_request_id' = p.id::text`
const receiptPaymentJoin = `p.metadata->>'deposit_receipt_uuid' = r.uuid::text
 AND p.customer_id = r.customer_id AND ` + receiptPaymentPredicate

type receiptTransactionLink struct {
	ReceiptID            uint
	TransactionID        uint
	TransactionUUID      string
	ReceiptUUID          string
	Note                 string
	TransactionInvoiceID *uint
	CustomerInvoiceUUID  *string
}

// Find only unambiguous links for the requested receipt page. The same query
// is used as the reverse check for transaction history.
func receiptLinksQuery(db *gorm.DB) *gorm.DB {
	return db.Table("deposit_receipts AS r").
		Select(`r.id AS receipt_id, t.id AS transaction_id, t.uuid::text AS transaction_uuid,
 r.uuid::text AS receipt_uuid, r.note, ti.id AS transaction_invoice_id,
 CASE WHEN jsonb_typeof(t.metadata->'customer_invoice_uuid') = 'string'
 THEN t.metadata->>'customer_invoice_uuid' END AS customer_invoice_uuid`).
		Joins("JOIN payment_requests AS p ON " + receiptPaymentJoin).
		Joins("JOIN transactions AS t ON " + receiptCreditJoin).
		Joins("LEFT JOIN transaction_invoices AS ti ON ti.transaction_id = t.id AND ti.deleted_at IS NULL").
		Where("r.deleted_at IS NULL AND r.status = 'approved'")
}

func enrichReceiptLinks(db *gorm.DB, receipts []*models.DepositReceipt) error {
	ids := make([]uint, 0, len(receipts))
	for _, receipt := range receipts {
		if receipt != nil && receipt.Status == models.DepositReceiptStatusApproved {
			ids = append(ids, receipt.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var links []receiptTransactionLink
	if err := receiptLinksQuery(db).Where("r.id IN ?", ids).Scan(&links).Error; err != nil {
		return err
	}
	unique := make(map[uint]*receiptTransactionLink)
	for i := range links {
		link := &links[i]
		if _, exists := unique[link.ReceiptID]; exists {
			unique[link.ReceiptID] = nil
		} else {
			unique[link.ReceiptID] = link
		}
	}
	for _, receipt := range receipts {
		if receipt == nil {
			continue
		}
		if link := unique[receipt.ID]; link != nil {
			receipt.TransactionUUID = &link.TransactionUUID
			receipt.TransactionInvoiceID = link.TransactionInvoiceID
			if link.CustomerInvoiceUUID != nil {
				if _, err := uuid.Parse(*link.CustomerInvoiceUUID); err == nil {
					receipt.CustomerInvoiceUUID = link.CustomerInvoiceUUID
				}
			}
		}
	}
	return nil
}

func enrichTransactionReceiptLinks(db *gorm.DB, transactions []*models.Transaction) error {
	ids := make([]uint, 0, len(transactions))
	for _, transaction := range transactions {
		if transaction == nil || transaction.Type != models.TransactionTypeDeposit || transaction.Status != models.TransactionStatusCompleted {
			continue
		}
		var metadata struct {
			Source    string `json:"source"`
			Operation string `json:"operation"`
		}
		if json.Unmarshal(transaction.Metadata, &metadata) == nil &&
			metadata.Source == models.TransactionSourceIncreaseCustomerFreePlusCredit && metadata.Operation == "increase_customer_free_plus_credit" {
			ids = append(ids, transaction.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}

	// Lateral count checks the complete relationship even when only one of
	// multiple matching credits happens to be present on the requested page.
	var rows []struct {
		TransactionID uint
		ReceiptUUID   *string
		Note          string
	}
	err := db.Table("transactions AS t").
		Select(`t.id AS transaction_id,
 CASE WHEN matches.total = 1 THEN r.uuid::text END AS receipt_uuid,
 CASE WHEN matches.total = 1 THEN r.note ELSE '' END AS note`).
		Joins("JOIN payment_requests AS p ON "+receiptCreditJoin+" AND "+receiptPaymentPredicate).
		Joins(`LEFT JOIN deposit_receipts AS r ON r.uuid = CASE
 WHEN p.metadata->>'deposit_receipt_uuid' ~ '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
 THEN (p.metadata->>'deposit_receipt_uuid')::uuid END
 AND r.customer_id = p.customer_id AND r.deleted_at IS NULL AND r.status = 'approved'`).
		Joins(`LEFT JOIN LATERAL (
 SELECT count(*) AS total FROM payment_requests AS p
 JOIN transactions AS t ON `+receiptCreditJoin+`
 WHERE `+receiptPaymentJoin+`
 ) AS matches ON r.id IS NOT NULL`).
		Where("t.id IN ?", ids).Scan(&rows).Error
	if err != nil {
		return err
	}
	byID := make(map[uint]int, len(rows))
	for i := range rows {
		byID[rows[i].TransactionID] = i
	}
	for _, transaction := range transactions {
		if transaction == nil {
			continue
		}
		if i, ok := byID[transaction.ID]; ok {
			transaction.ReceiptMethod = true
			transaction.ReceiptUUID = rows[i].ReceiptUUID
			transaction.ReceiptNote = rows[i].Note
		}
	}
	return nil
}
