package businessflow

import (
	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/models"
)

func applyTransactionInvoiceContent(value *models.TransactionInvoice, content *dto.TransactionInvoiceContentRequest) {
	if content.InvoiceNumber.Set && content.InvoiceNumber.Value != nil {
		value.InvoiceNumber = *content.InvoiceNumber.Value
	}
	applyOptionalString(&value.InvoiceDate, content.InvoiceDate)
	applyOptionalString(&value.SellerName, content.SellerName)
	applyOptionalString(&value.SellerNationalID, content.SellerNationalID)
	applyOptionalString(&value.SellerRegistrationNumber, content.SellerRegistrationNumber)
	applyOptionalString(&value.SellerPostalCode, content.SellerPostalCode)
	applyOptionalString(&value.SellerWebsite, content.SellerWebsite)
	applyOptionalString(&value.SellerAddress, content.SellerAddress)
	applyOptionalString(&value.BuyerName, content.BuyerName)
	applyOptionalString(&value.BuyerNationalID, content.BuyerNationalID)
	applyOptionalString(&value.BuyerPhone, content.BuyerPhone)
	applyOptionalString(&value.BuyerPostalCode, content.BuyerPostalCode)
	applyOptionalString(&value.BuyerAddress, content.BuyerAddress)
	applyOptionalString(&value.BankName, content.BankName)
	applyOptionalString(&value.IBAN, content.IBAN)
	applyOptionalString(&value.AccountNumber, content.AccountNumber)
	applyOptionalString(&value.AccountHolder, content.AccountHolder)
	applyOptionalInt64(&value.Tax, content.Tax)
	applyOptionalInt64(&value.Charges, content.Charges)
	applyOptionalInt64(&value.PayableTotal, content.PayableTotal)

	if content.Items.Set {
		if content.Items.Value == nil {
			value.Items = nil
		} else {
			items := make([]models.TransactionInvoiceItem, 0, len(*content.Items.Value))
			for position, item := range *content.Items.Value {
				items = append(items, invoiceItemFromRequest(item, position+1))
			}
			value.Items = items
		}
	}
}

func invoiceItemFromRequest(req dto.TransactionInvoiceItemRequest, position int) models.TransactionInvoiceItem {
	item := models.TransactionInvoiceItem{Position: position}
	applyOptionalString(&item.ServiceCode, req.ServiceCode)
	applyOptionalString(&item.Description, req.Description)

	applyOptionalString(&item.Unit, req.Unit)
	applyOptionalString(&item.Quantity, req.Quantity)
	applyOptionalInt64(&item.UnitPrice, req.UnitPrice)
	applyOptionalInt64(&item.DiscountAmount, req.DiscountAmount)
	applyOptionalInt64(&item.Total, req.Total)
	applyTransactionInvoiceItemDefaults(&item, req)

	return item
}

func transactionInvoiceItemsForRepository(invoice *models.TransactionInvoice) []*models.TransactionInvoiceItem {
	if invoice == nil || len(invoice.Items) == 0 {
		return nil
	}
	items := make([]*models.TransactionInvoiceItem, len(invoice.Items))
	for i := range invoice.Items {
		items[i] = &invoice.Items[i]
	}
	return items
}

func transactionInvoiceResponse(invoice *models.TransactionInvoice, transactionUUID string) *dto.TransactionInvoiceResponse {
	if invoice == nil {
		return nil
	}
	response := &dto.TransactionInvoiceResponse{
		ID:                       invoice.ID,
		InvoiceNumber:            invoice.InvoiceNumber,
		TransactionUUID:          transactionUUID,
		InvoiceDate:              cloneString(invoice.InvoiceDate),
		SellerName:               cloneString(invoice.SellerName),
		SellerNationalID:         cloneString(invoice.SellerNationalID),
		SellerRegistrationNumber: cloneString(invoice.SellerRegistrationNumber),
		SellerPostalCode:         cloneString(invoice.SellerPostalCode),
		SellerWebsite:            cloneString(invoice.SellerWebsite),
		SellerAddress:            cloneString(invoice.SellerAddress),
		BuyerName:                cloneString(invoice.BuyerName),
		BuyerNationalID:          cloneString(invoice.BuyerNationalID),
		BuyerPhone:               cloneString(invoice.BuyerPhone),
		BuyerPostalCode:          cloneString(invoice.BuyerPostalCode),
		BuyerAddress:             cloneString(invoice.BuyerAddress),
		BankName:                 cloneString(invoice.BankName),
		IBAN:                     cloneString(invoice.IBAN),
		AccountNumber:            cloneString(invoice.AccountNumber),
		AccountHolder:            cloneString(invoice.AccountHolder),
		ServiceSubtotal:          cloneInt64(invoice.ServiceSubtotal),
		Tax:                      cloneInt64(invoice.Tax),
		Charges:                  cloneInt64(invoice.Charges),
		PayableTotal:             cloneInt64(invoice.PayableTotal),
		CreatedAt:                invoice.CreatedAt,
		UpdatedAt:                invoice.UpdatedAt,
		Items:                    make([]dto.TransactionInvoiceItemResponse, 0, len(invoice.Items)),
	}
	for _, item := range invoice.Items {
		response.Items = append(response.Items, dto.TransactionInvoiceItemResponse{
			ID:             item.ID,
			Position:       item.Position,
			ServiceCode:    cloneString(item.ServiceCode),
			Description:    cloneString(item.Description),
			Unit:           cloneString(item.Unit),
			Quantity:       cloneString(item.Quantity),
			UnitPrice:      cloneInt64(item.UnitPrice),
			DiscountAmount: cloneInt64(item.DiscountAmount),
			Total:          cloneInt64(item.Total),
			LineTotal:      cloneInt64(item.LineTotal),
		})
	}
	return response
}
func applyOptionalString(target **string, value dto.Optional[string]) {
	if !value.Set {
		return
	}
	if value.Value == nil {
		*target = nil
		return
	}
	*target = invoiceStringPtr(*value.Value)
}

func applyOptionalInt64(target **int64, value dto.Optional[int64]) {
	if !value.Set {
		return
	}
	if value.Value == nil {
		*target = nil
		return
	}
	*target = invoiceInt64Ptr(*value.Value)
}

func cloneInvoice(invoice *models.TransactionInvoice) *models.TransactionInvoice {
	clone := *invoice
	clone.InvoiceDate = cloneString(invoice.InvoiceDate)
	clone.SellerName = cloneString(invoice.SellerName)
	clone.SellerNationalID = cloneString(invoice.SellerNationalID)
	clone.SellerRegistrationNumber = cloneString(invoice.SellerRegistrationNumber)
	clone.SellerPostalCode = cloneString(invoice.SellerPostalCode)
	clone.SellerWebsite = cloneString(invoice.SellerWebsite)
	clone.SellerAddress = cloneString(invoice.SellerAddress)
	clone.BuyerName = cloneString(invoice.BuyerName)
	clone.BuyerNationalID = cloneString(invoice.BuyerNationalID)
	clone.BuyerPhone = cloneString(invoice.BuyerPhone)
	clone.BuyerPostalCode = cloneString(invoice.BuyerPostalCode)
	clone.BuyerAddress = cloneString(invoice.BuyerAddress)
	clone.BankName = cloneString(invoice.BankName)
	clone.IBAN = cloneString(invoice.IBAN)
	clone.AccountNumber = cloneString(invoice.AccountNumber)
	clone.AccountHolder = cloneString(invoice.AccountHolder)
	clone.ServiceSubtotal = cloneInt64(invoice.ServiceSubtotal)
	clone.Tax = cloneInt64(invoice.Tax)
	clone.Charges = cloneInt64(invoice.Charges)
	clone.PayableTotal = cloneInt64(invoice.PayableTotal)
	clone.Items = append([]models.TransactionInvoiceItem(nil), invoice.Items...)
	for i := range clone.Items {
		clone.Items[i].ServiceCode = cloneString(invoice.Items[i].ServiceCode)
		clone.Items[i].Description = cloneString(invoice.Items[i].Description)
		clone.Items[i].Unit = cloneString(invoice.Items[i].Unit)
		clone.Items[i].Quantity = cloneString(invoice.Items[i].Quantity)
		clone.Items[i].UnitPrice = cloneInt64(invoice.Items[i].UnitPrice)
		clone.Items[i].DiscountAmount = cloneInt64(invoice.Items[i].DiscountAmount)
		clone.Items[i].Total = cloneInt64(invoice.Items[i].Total)
		clone.Items[i].LineTotal = cloneInt64(invoice.Items[i].LineTotal)
	}
	return &clone
}

func cloneString(value *string) *string {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func cloneInt64(value *int64) *int64 {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func invoiceStringPtr(value string) *string { return &value }
func invoiceInt64Ptr(value int64) *int64    { return &value }
