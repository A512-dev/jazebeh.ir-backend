package models

import (
	"time"

	"gorm.io/gorm"
)

// TransactionInvoice is an editable invoice associated with one transaction.
// InvoiceDate and line-item Quantity are decimal/date strings deliberately:
// they preserve the source representation without converting through a float.
type TransactionInvoice struct {
	ID            uint    `gorm:"primaryKey;autoIncrement"                     json:"id"`
	InvoiceNumber uint64  `gorm:"unique;not null;default:nextval('transaction_invoice_number_seq')" json:"invoice_number"`
	TransactionID uint    `gorm:"not null;index"                               json:"transaction_id"`
	InvoiceDate   *string `gorm:"type:varchar(10)"                              json:"invoice_date,omitempty"`

	SellerName               *string `gorm:"type:varchar(255)" json:"seller_name,omitempty"`
	SellerNationalID         *string `gorm:"type:varchar(32)"  json:"seller_national_id,omitempty"`
	SellerRegistrationNumber *string `gorm:"type:varchar(64)"  json:"seller_registration_number,omitempty"`
	SellerPostalCode         *string `gorm:"type:varchar(32)"  json:"seller_postal_code,omitempty"`
	SellerWebsite            *string `gorm:"type:text"         json:"seller_website,omitempty"`
	SellerAddress            *string `gorm:"type:text"         json:"seller_address,omitempty"`

	BuyerName       *string `gorm:"type:varchar(255)" json:"buyer_name,omitempty"`
	BuyerNationalID *string `gorm:"type:varchar(32)"  json:"buyer_national_id,omitempty"`
	BuyerPhone      *string `gorm:"type:varchar(32)"  json:"buyer_phone,omitempty"`
	BuyerPostalCode *string `gorm:"type:varchar(32)"  json:"buyer_postal_code,omitempty"`
	BuyerAddress    *string `gorm:"type:text"         json:"buyer_address,omitempty"`

	BankName      *string `gorm:"type:varchar(255)" json:"bank_name,omitempty"`
	IBAN          *string `gorm:"type:varchar(64)"  json:"iban,omitempty"`
	AccountNumber *string `gorm:"type:varchar(64)"  json:"account_number,omitempty"`
	AccountHolder *string `gorm:"type:varchar(255)" json:"account_holder,omitempty"`

	ServiceSubtotal *int64 `gorm:"type:bigint" json:"service_subtotal,omitempty"`
	Tax             *int64 `gorm:"type:bigint" json:"tax,omitempty"`
	Charges         *int64 `gorm:"type:bigint" json:"charges,omitempty"`
	PayableTotal    *int64 `gorm:"type:bigint" json:"payable_total,omitempty"`

	CreatedAt time.Time      `gorm:"not null;default:CURRENT_TIMESTAMP" json:"created_at"`
	UpdatedAt time.Time      `gorm:"not null;default:CURRENT_TIMESTAMP" json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index"                              json:"deleted_at,omitempty"`

	Items []TransactionInvoiceItem `gorm:"foreignKey:InvoiceID" json:"items,omitempty"`
}

// TransactionInvoiceItem is an ordered invoice line. Nullable content lets an
// administrator save an incomplete draft and fill it in later.
type TransactionInvoiceItem struct {
	ID        uint `gorm:"primaryKey;autoIncrement" json:"id"`
	InvoiceID uint `gorm:"not null;index"          json:"invoice_id"`
	Position  int  `gorm:"not null"                  json:"position"`

	ServiceCode    *string `gorm:"type:varchar(255)" json:"service_code,omitempty"`
	Description    *string `gorm:"type:text"         json:"description,omitempty"`
	Unit           *string `gorm:"type:varchar(64);default:'unit'" json:"unit,omitempty"`
	Quantity       *string `gorm:"type:numeric"      json:"quantity,omitempty"`
	UnitPrice      *int64  `gorm:"type:bigint;default:1000000" json:"unit_price,omitempty"`
	DiscountAmount *int64  `gorm:"type:bigint"       json:"discount_amount,omitempty"`
	Total          *int64  `gorm:"type:bigint"       json:"total,omitempty"`
	LineTotal      *int64  `gorm:"type:bigint"       json:"line_total,omitempty"`
}
