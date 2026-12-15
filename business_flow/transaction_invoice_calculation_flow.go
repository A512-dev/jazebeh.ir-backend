package businessflow

import (
	"errors"
	"math"
	"math/big"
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
		return nil, ErrTransactionInvoiceAmountOverflow
	}
	if req.InvoiceNumber.Set && (req.InvoiceNumber.Value == nil || *req.InvoiceNumber.Value == 0 || *req.InvoiceNumber.Value > math.MaxInt64) {
		return nil, ErrTransactionInvoiceNumberInvalid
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
	if !req.AccountHolder.Set {
		invoice.AccountHolder = invoiceStringPtr("شرکت راه‌کارهای هدفمند خلاق")
	}
	applyTransactionInvoiceBuyerDefaults(invoice, req, customer)

	if err := recalculateInvoice(invoice, &req.TransactionInvoiceContentRequest, true, true); err != nil {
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
	if err := recalculateInvoice(invoice, &req.TransactionInvoiceContentRequest, itemsChanged, false); err != nil {
		return nil, err
	}
	return invoice, nil
}

func recalculateInvoice(
	invoice *models.TransactionInvoice,
	content *dto.TransactionInvoiceContentRequest,
	itemsChanged bool,
	isCreate bool,
) error {
	if itemsChanged || isCreate {
		for i := range invoice.Items {
			item := &invoice.Items[i]
			req := (*content.Items.Value)[i]
			if !req.Total.Set && item.Quantity != nil && item.UnitPrice != nil {
				quantity, ok := new(big.Rat).SetString(*item.Quantity)
				if !ok {
					return errors.New("item quantity must be a decimal string")
				}
				amount := new(big.Rat).Mul(quantity, new(big.Rat).SetInt64(*item.UnitPrice))
				q, rem := new(big.Int).QuoRem(amount.Num(), amount.Denom(), new(big.Int))
				if new(big.Int).Lsh(new(big.Int).Abs(rem), 1).Cmp(amount.Denom()) >= 0 {
					if amount.Sign() < 0 {
						q.Sub(q, big.NewInt(1))
					} else {
						q.Add(q, big.NewInt(1))
					}
				}
				if !q.IsInt64() {
					return ErrTransactionInvoiceAmountOverflow
				}
				item.Total = invoiceInt64Ptr(q.Int64())
			}
			if item.Total != nil {
				result := big.NewInt(*item.Total)
				if item.DiscountAmount != nil {
					result.Sub(result, big.NewInt(*item.DiscountAmount))
				}
				if !result.IsInt64() {
					return ErrTransactionInvoiceAmountOverflow
				}
				item.LineTotal = invoiceInt64Ptr(result.Int64())
			}
		}
	}
	if itemsChanged || isCreate {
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

	taxDependencyChanged := itemsChanged || isCreate
	if !content.Tax.Set && taxDependencyChanged {
		if invoice.ServiceSubtotal == nil {
			if !isCreate {
				invoice.Tax = nil
			}
		} else {
			tax := defaultTaxFromSubtotal(*invoice.ServiceSubtotal)
			invoice.Tax = &tax
		}
	}

	payableDependencyChanged := itemsChanged || content.Tax.Set || content.Charges.Set || isCreate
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
			return 0, ErrTransactionInvoiceAmountOverflow
		}
		result += value
	}
	return result, nil
}
