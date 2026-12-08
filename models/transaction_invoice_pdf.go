package models

import (
	"time"

	"github.com/google/uuid"
)

type TransactionInvoicePDFStatus string

const (
	TransactionInvoicePDFStaging       TransactionInvoicePDFStatus = "staging"
	TransactionInvoicePDFReady         TransactionInvoicePDFStatus = "ready"
	TransactionInvoicePDFDeletePending TransactionInvoicePDFStatus = "delete_pending"
)

// TransactionInvoicePDF stores metadata for a private rendered invoice file.
type TransactionInvoicePDF struct {
	ID             uuid.UUID                   `gorm:"type:uuid;primaryKey"`
	InvoiceID      uint                        `gorm:"not null"`
	RevisionDigest string                      `gorm:"type:char(64);not null"`
	RelativePath   string                      `gorm:"column:relative_file_path;not null"`
	FileSHA256     *string                     `gorm:"type:char(64)"`
	Status         TransactionInvoicePDFStatus `gorm:"type:varchar(20);not null"`
	CreatedAt      time.Time                   `gorm:"not null"`
	UpdatedAt      time.Time                   `gorm:"not null"`
}

func (TransactionInvoicePDF) TableName() string { return "transaction_invoice_pdfs" }
