package businessflow

import (
	"errors"
	"math"
	"strings"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/utils"
)

// buildTransactionInvoice applies creation defaults and calculations.
func buildTransactionInvoice(
	req *dto.CreateTransactionInvoiceRequest,
	transaction *models.Transaction,
	customer *models.Customer,
) (*models.TransactionInvoice, error) {
	if req == nil {
		return nil, errors.New("transaction invoice request is required")
	}
	if transaction == nil {
		return nil, ErrTransactionNotFound
	}
	if customer == nil {
		return nil, ErrCustomerNotFound
	}
	if transaction.Amount > math.MaxInt64 {
		return nil, errors.New("transaction amount overflows int64")
	}

	invoice := &models.TransactionInvoice{TransactionID: transaction.ID}
	applyTransactionInvoiceContent(invoice, &req.TransactionInvoiceContentRequest)

	if !req.InvoiceDate.Set {
		date, err := utils.TodayJalaliTehran()
		if err != nil {
			return nil, err
		}
		invoice.InvoiceDate = &date
	}
	if !req.PayableTotal.Set {
		amount := int64(transaction.Amount)
		invoice.PayableTotal = &amount
	}
	applyTransactionInvoiceBuyerDefaults(invoice, req, customer)

	if err := recalculateInvoice(invoice, &req.TransactionInvoiceContentRequest, true, true, nil); err != nil {
		return nil, err
	}
	return invoice, nil
}

// applyTransactionInvoiceUpdate preserves omitted fields and replaces items
// only when the request explicitly supplies the item array.
func applyTransactionInvoiceUpdate(
	existing *models.TransactionInvoice,
	req *dto.UpdateTransactionInvoiceRequest,
) (*models.TransactionInvoice, error) {
	if existing == nil {
		return nil, errors.New("existing transaction invoice is required")
	}
	if req == nil {
		return nil, errors.New("transaction invoice request is required")
	}

	invoice := cloneInvoice(existing)
	itemsChanged := req.Items.Set
	applyTransactionInvoiceContent(invoice, &req.TransactionInvoiceContentRequest)
	if err := recalculateInvoice(invoice, &req.TransactionInvoiceContentRequest, itemsChanged, false, existing); err != nil {
		return nil, err
	}
	return invoice, nil
}

func recalculateInvoice(
	invoice *models.TransactionInvoice,
	content *dto.TransactionInvoiceContentRequest,
	itemsChanged bool,
	isCreate bool,
	previous *models.TransactionInvoice,
) error {
	if (itemsChanged || isCreate) && !content.ServiceSubtotal.Set {
		subtotal, ok, err := subtotalFromItems(invoice.Items)
		if err != nil {
			return err
		}
		if ok {
			invoice.ServiceSubtotal = &subtotal
		} else if !isCreate {
			invoice.ServiceSubtotal = nil
		}
	}

	taxDependencyChanged := itemsChanged || content.ServiceSubtotal.Set || isCreate
	if !content.Tax.Set && taxDependencyChanged {
		if invoice.ServiceSubtotal == nil {
			if !isCreate {
				invoice.Tax = nil
			}
		} else if isCreate || taxWasDefault(previous) {
			tax := defaultTaxFromSubtotal(*invoice.ServiceSubtotal)
			invoice.Tax = &tax
		}
	}

	payableDependencyChanged := itemsChanged || content.ServiceSubtotal.Set || content.Tax.Set || content.Charges.Set || isCreate
	if !content.PayableTotal.Set && payableDependencyChanged {
		if invoice.ServiceSubtotal != nil && invoice.Tax != nil && invoice.Charges != nil {
			payable, err := addAmounts(*invoice.ServiceSubtotal, *invoice.Tax, *invoice.Charges)
			if err != nil {
				return err
			}
			invoice.PayableTotal = &payable
		} else if !isCreate {
			invoice.PayableTotal = nil
		}
	}
	return nil
}

func defaultTaxFromSubtotal(subtotal int64) int64 {
	quotient := subtotal / 10
	remainder := subtotal % 10
	if remainder != 0 && remainder < 0 {
		remainder = -remainder
	}
	if remainder >= 5 {
		if subtotal < 0 {
			quotient--
		} else {
			quotient++
		}
	}
	return quotient
}

func taxWasDefault(previous *models.TransactionInvoice) bool {
	if previous == nil || previous.Tax == nil || previous.ServiceSubtotal == nil {
		return true
	}
	return *previous.Tax == defaultTaxFromSubtotal(*previous.ServiceSubtotal)
}

func subtotalFromItems(items []models.TransactionInvoiceItem) (int64, bool, error) {
	if len(items) == 0 {
		return 0, false, nil
	}
	for _, item := range items {
		if item.LineTotal == nil {
			return 0, false, nil
		}
	}
	var subtotal int64
	for _, item := range items {
		var err error
		subtotal, err = addAmounts(subtotal, *item.LineTotal)
		if err != nil {
			return 0, false, err
		}
	}
	return subtotal, true, nil
}

// applyTransactionInvoiceItemDefaults preserves explicit values, including null.
func applyTransactionInvoiceItemDefaults(item *models.TransactionInvoiceItem, req dto.TransactionInvoiceItemRequest) {
	if !req.Unit.Set {
		item.Unit = invoiceStringPtr(DefaultTransactionInvoiceUnit)
	}
	if !req.UnitPrice.Set {
		item.UnitPrice = invoiceInt64Ptr(DefaultTransactionInvoiceUnitPrice)
	}
}

// applyTransactionInvoiceBuyerDefaults fills only omitted buyer fields.
func applyTransactionInvoiceBuyerDefaults(
	invoice *models.TransactionInvoice,
	req *dto.CreateTransactionInvoiceRequest,
	customer *models.Customer,
) {
	if !req.BuyerName.Set {
		invoice.BuyerName = buyerNameDefault(customer)
	}
	if !req.BuyerNationalID.Set {
		invoice.BuyerNationalID = cloneString(customer.NationalID)
	}
	if !req.BuyerPhone.Set {
		invoice.BuyerPhone = firstNonBlank(customer.CompanyPhone, &customer.RepresentativeMobile)
	}
	if !req.BuyerAddress.Set {
		invoice.BuyerAddress = cloneString(customer.CompanyAddress)
	}
	if !req.BuyerPostalCode.Set {
		invoice.BuyerPostalCode = cloneString(customer.PostalCode)
	}
}

func buyerNameDefault(customer *models.Customer) *string {
	if customer.CompanyName != nil && strings.TrimSpace(*customer.CompanyName) != "" {
		return cloneString(customer.CompanyName)
	}
	name := strings.TrimSpace(customer.RepresentativeFirstName + " " + customer.RepresentativeLastName)
	if name == "" {
		return nil
	}
	return &name
}

func firstNonBlank(values ...*string) *string {
	for _, value := range values {
		if value != nil && strings.TrimSpace(*value) != "" {
			return cloneString(value)
		}
	}
	return nil
}

func addAmounts(values ...int64) (int64, error) {
	var result int64
	for _, value := range values {
		if (value > 0 && result > math.MaxInt64-value) || (value < 0 && result < math.MinInt64-value) {
			return 0, errors.New("invoice amount overflows int64")
		}
		result += value
	}
	return result, nil
}
