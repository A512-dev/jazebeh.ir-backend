package repository

import "gorm.io/gorm"

// Join only by the stored receipt foreign key. Distinct column aliases avoid
// ambiguity in the existing transaction history filters.
const transactionReceiptColumns = `linked_receipt.receipt_uuid, COALESCE(linked_receipt.receipt_note, '') AS receipt_note`
const transactionReceiptJoin = `LEFT JOIN (
 SELECT id AS linked_receipt_id, customer_id AS receipt_owner_id,
 uuid::text AS receipt_uuid, note AS receipt_note FROM deposit_receipts
 WHERE deleted_at IS NULL AND status = 'approved'
 ) AS linked_receipt ON linked_receipt.linked_receipt_id = transactions.deposit_receipt_id
 AND linked_receipt.receipt_owner_id = transactions.customer_id
 AND transactions.receipt_method`

// The transaction and both invoice types already store their authoritative
// identifiers. Fetch them using the indexed foreign key in the list query.
func withReceiptTransactionProjection(query *gorm.DB) *gorm.DB {
	return query.Select(`deposit_receipts.*, linked_credit.transaction_uuid,
 active_invoice.invoice_id AS transaction_invoice_id, linked_credit.customer_invoice_uuid`).
		Joins(`LEFT JOIN (
 SELECT id AS linked_transaction_id, deposit_receipt_id AS linked_receipt_id,
 customer_id AS credit_owner_id, uuid::text AS transaction_uuid,
 CASE WHEN jsonb_typeof(metadata->'customer_invoice_uuid') = 'string'
 AND metadata->>'customer_invoice_uuid' ~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
 THEN metadata->>'customer_invoice_uuid' END AS customer_invoice_uuid
 FROM transactions WHERE deleted_at IS NULL AND receipt_method AND status = 'completed'
 ) AS linked_credit ON linked_credit.linked_receipt_id = deposit_receipts.id
 AND linked_credit.credit_owner_id = deposit_receipts.customer_id AND deposit_receipts.status = 'approved'`).
		Joins(`LEFT JOIN (
 SELECT id AS invoice_id, transaction_id AS invoice_transaction_id
 FROM transaction_invoices WHERE deleted_at IS NULL
 ) AS active_invoice ON active_invoice.invoice_transaction_id = linked_credit.linked_transaction_id`)
}
