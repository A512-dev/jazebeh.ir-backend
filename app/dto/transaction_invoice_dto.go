package dto

import (
	"bytes"
	"encoding/json"
	"time"
)

// Optional records whether a JSON field was supplied. Value == nil means the
// caller explicitly supplied null; a non-nil pointer preserves explicit zero
// and empty-string values.
type Optional[T any] struct {
	Set   bool
	Value *T
}

func (o *Optional[T]) UnmarshalJSON(data []byte) error {
	o.Set = true
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		o.Value = nil
		return nil
	}

	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	o.Value = &value
	return nil
}

// TransactionInvoiceContentRequest contains all mutable invoice content.
// Optional fields preserve omitted versus explicit values for both create and
// update requests.
type TransactionInvoiceContentRequest struct {
	InvoiceDate Optional[string] `json:"invoice_date,omitempty"`

	SellerName               Optional[string] `json:"seller_name,omitempty"`
	SellerNationalID         Optional[string] `json:"seller_national_id,omitempty"`
	SellerRegistrationNumber Optional[string] `json:"seller_registration_number,omitempty"`
	SellerPostalCode         Optional[string] `json:"seller_postal_code,omitempty"`
	SellerWebsite            Optional[string] `json:"seller_website,omitempty"`
	SellerAddress            Optional[string] `json:"seller_address,omitempty"`

	BuyerName       Optional[string] `json:"buyer_name,omitempty"`
	BuyerNationalID Optional[string] `json:"buyer_national_id,omitempty"`
	BuyerPhone      Optional[string] `json:"buyer_phone,omitempty"`
	BuyerPostalCode Optional[string] `json:"buyer_postal_code,omitempty"`
	BuyerAddress    Optional[string] `json:"buyer_address,omitempty"`

	BankName      Optional[string] `json:"bank_name,omitempty"`
	IBAN          Optional[string] `json:"iban,omitempty"`
	AccountNumber Optional[string] `json:"account_number,omitempty"`
	AccountHolder Optional[string] `json:"account_holder,omitempty"`

	ServiceSubtotal Optional[int64] `json:"service_subtotal,omitempty"`
	Tax             Optional[int64] `json:"tax,omitempty"`
	Charges         Optional[int64] `json:"charges,omitempty"`
	PayableTotal    Optional[int64] `json:"payable_total,omitempty"`

	Items Optional[[]TransactionInvoiceItemRequest] `json:"items,omitempty"`
}

// CreateTransactionInvoiceRequest creates an invoice for a transaction UUID.
type CreateTransactionInvoiceRequest struct {
	TransactionUUID string `json:"transaction_uuid" validate:"required,uuid"`
	TransactionInvoiceContentRequest
}

// UpdateTransactionInvoiceRequest changes invoice content only. Invoice
// number and transaction association are intentionally absent.
type UpdateTransactionInvoiceRequest struct {
	TransactionInvoiceContentRequest
}

// TransactionInvoiceItemRequest is a mutable line-item payload. Position and
// ID are intentionally absent; the server derives position from array order.
type TransactionInvoiceItemRequest struct {
	ServiceCode    Optional[string] `json:"service_code,omitempty"`
	Description    Optional[string] `json:"description,omitempty"`
	Unit           Optional[string] `json:"unit,omitempty"`
	Quantity       Optional[string] `json:"quantity,omitempty"`
	UnitPrice      Optional[int64]  `json:"unit_price,omitempty"`
	DiscountAmount Optional[int64]  `json:"discount_amount,omitempty"`
	LineTotal      Optional[int64]  `json:"line_total,omitempty"`
}

// TransactionInvoiceResponse is the API-facing invoice representation. It
// exposes the transaction UUID, not the internal numeric transaction ID.
type TransactionInvoiceResponse struct {
	ID              uint    `json:"id"`
	InvoiceNumber   uint64  `json:"invoice_number"`
	TransactionUUID string  `json:"transaction_uuid"`
	InvoiceDate     *string `json:"invoice_date,omitempty"`

	SellerName               *string `json:"seller_name,omitempty"`
	SellerNationalID         *string `json:"seller_national_id,omitempty"`
	SellerRegistrationNumber *string `json:"seller_registration_number,omitempty"`
	SellerPostalCode         *string `json:"seller_postal_code,omitempty"`
	SellerWebsite            *string `json:"seller_website,omitempty"`
	SellerAddress            *string `json:"seller_address,omitempty"`

	BuyerName       *string `json:"buyer_name,omitempty"`
	BuyerNationalID *string `json:"buyer_national_id,omitempty"`
	BuyerPhone      *string `json:"buyer_phone,omitempty"`
	BuyerPostalCode *string `json:"buyer_postal_code,omitempty"`
	BuyerAddress    *string `json:"buyer_address,omitempty"`

	BankName      *string `json:"bank_name,omitempty"`
	IBAN          *string `json:"iban,omitempty"`
	AccountNumber *string `json:"account_number,omitempty"`
	AccountHolder *string `json:"account_holder,omitempty"`

	ServiceSubtotal *int64 `json:"service_subtotal,omitempty"`
	Tax             *int64 `json:"tax,omitempty"`
	Charges         *int64 `json:"charges,omitempty"`
	PayableTotal    *int64 `json:"payable_total,omitempty"`

	CreatedAt time.Time                        `json:"created_at"`
	UpdatedAt time.Time                        `json:"updated_at"`
	Items     []TransactionInvoiceItemResponse `json:"items"`
}

// TransactionInvoiceItemResponse is the API-facing ordered line-item shape.
type TransactionInvoiceItemResponse struct {
	ID             uint    `json:"id"`
	Position       int     `json:"position"`
	ServiceCode    *string `json:"service_code,omitempty"`
	Description    *string `json:"description,omitempty"`
	Unit           *string `json:"unit,omitempty"`
	Quantity       *string `json:"quantity,omitempty"`
	UnitPrice      *int64  `json:"unit_price,omitempty"`
	DiscountAmount *int64  `json:"discount_amount,omitempty"`
	LineTotal      *int64  `json:"line_total,omitempty"`
}
