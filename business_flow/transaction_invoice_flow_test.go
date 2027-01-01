package businessflow

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
	"github.com/amirphl/Yamata-no-Orochi/utils"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestInvoiceSubtotalOverflowReturnsError(t *testing.T) {
	items := []dto.TransactionInvoiceItemRequest{{Total: optionalInt64(math.MaxInt64)}, {Total: optionalInt64(1)}}
	request := &dto.CreateTransactionInvoiceRequest{TransactionInvoiceContentRequest: dto.TransactionInvoiceContentRequest{Items: dto.Optional[[]dto.TransactionInvoiceItemRequest]{Set: true, Value: &items}}}
	_, err := buildTransactionInvoice(request, &models.Transaction{ID: 1}, &models.Customer{})
	if err == nil {
		t.Fatal("expected an error for overflowing subtotal")
	}
}

func TestInvoiceDefaultTaxRounding(t *testing.T) {
	for _, tc := range []struct{ subtotal, want int64 }{{25, 3}, {-25, -3}, {24, 2}, {-24, -2}, {0, 0}} {
		if got := defaultTaxFromSubtotal(tc.subtotal); got != tc.want {
			t.Errorf("tax for %d = %d, want %d", tc.subtotal, got, tc.want)
		}
	}
}

func TestBuildTransactionInvoiceDateAndPayableDefaults(t *testing.T) {
	date := "1405-01-02"
	zero := int64(0)
	tests := []struct {
		name        string
		content     dto.TransactionInvoiceContentRequest
		wantDate    *string
		wantPayable *int64
		defaultDate bool
	}{
		{name: "omitted", wantPayable: invoiceInt64Ptr(500), defaultDate: true},
		{name: "explicit values", content: dto.TransactionInvoiceContentRequest{InvoiceDate: optionalString(date), PayableTotal: optionalInt64(zero)}, wantDate: &date, wantPayable: &zero},
		{name: "explicit null", content: dto.TransactionInvoiceContentRequest{InvoiceDate: dto.Optional[string]{Set: true}, PayableTotal: dto.Optional[int64]{Set: true}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			before, err := utils.TodayJalaliTehran()
			if err != nil {
				t.Fatal(err)
			}
			invoice, err := buildTransactionInvoice(&dto.CreateTransactionInvoiceRequest{TransactionInvoiceContentRequest: tc.content}, &models.Transaction{ID: 1, Amount: 500}, &models.Customer{})
			if err != nil {
				t.Fatal(err)
			}
			after, err := utils.TodayJalaliTehran()
			if err != nil {
				t.Fatal(err)
			}
			if tc.defaultDate {
				if invoice.InvoiceDate == nil || (*invoice.InvoiceDate != before && *invoice.InvoiceDate != after) {
					t.Fatalf("default date = %v, expected Tehran date %s or %s", invoice.InvoiceDate, before, after)
				}
			} else if (invoice.InvoiceDate == nil) != (tc.wantDate == nil) || (tc.wantDate != nil && *invoice.InvoiceDate != *tc.wantDate) {
				t.Fatalf("date = %v, want %v", invoice.InvoiceDate, tc.wantDate)
			}
			if (invoice.PayableTotal == nil) != (tc.wantPayable == nil) || (tc.wantPayable != nil && *invoice.PayableTotal != *tc.wantPayable) {
				t.Fatalf("payable = %v, want %v", invoice.PayableTotal, tc.wantPayable)
			}
		})
	}
}

func TestBuildTransactionInvoiceAppliesDefaultsAndCalculations(t *testing.T) {
	companyName := "Acme Co"
	nationalID := "12345678901"
	companyPhone := "021123456"
	companyAddress := "Tehran"
	postalCode := "1234567890"
	customer := &models.Customer{
		CompanyName:             &companyName,
		NationalID:              &nationalID,
		CompanyPhone:            &companyPhone,
		CompanyAddress:          &companyAddress,
		PostalCode:              &postalCode,
		RepresentativeFirstName: "Reza",
		RepresentativeLastName:  "Ahmadi",
		RepresentativeMobile:    "09120000000",
	}
	transaction := &models.Transaction{ID: 42, Amount: 1000}
	quantityA, priceA, discountA := "1.5", int64(3), int64(1)
	quantityB, priceB := "-1.5", int64(1)
	tax, charges := int64(3), int64(4)
	req := &dto.CreateTransactionInvoiceRequest{
		TransactionUUID: "00000000-0000-0000-0000-000000000001",
		TransactionInvoiceContentRequest: dto.TransactionInvoiceContentRequest{
			Tax:     dto.Optional[int64]{Set: true, Value: &tax},
			Charges: dto.Optional[int64]{Set: true, Value: &charges},
			Items: dto.Optional[[]dto.TransactionInvoiceItemRequest]{Set: true, Value: &[]dto.TransactionInvoiceItemRequest{
				{Quantity: optionalString(quantityA), UnitPrice: optionalInt64(priceA), DiscountAmount: optionalInt64(discountA)},
				{Quantity: optionalString(quantityB), UnitPrice: optionalInt64(priceB)},
			}},
		},
	}

	invoice, err := buildTransactionInvoice(req, transaction, customer)
	if err != nil {
		t.Fatal(err)
	}
	if invoice.InvoiceDate == nil || len(*invoice.InvoiceDate) != 10 {
		t.Fatalf("invoice date was not defaulted: %#v", invoice.InvoiceDate)
	}
	if invoice.BuyerName == nil || *invoice.BuyerName != companyName {
		t.Fatalf("buyer company fallback = %#v", invoice.BuyerName)
	}
	if invoice.BuyerPhone == nil || *invoice.BuyerPhone != companyPhone {
		t.Fatalf("buyer phone fallback = %#v", invoice.BuyerPhone)
	}
	if len(invoice.Items) != 2 || invoice.Items[0].Position != 1 || invoice.Items[1].Position != 2 {
		t.Fatalf("item positions = %#v", invoice.Items)
	}
	if invoice.Items[0].LineTotal == nil || *invoice.Items[0].LineTotal != 4 {
		t.Fatalf("first line total = %#v", invoice.Items[0].LineTotal)
	}
	if invoice.Items[1].LineTotal == nil || *invoice.Items[1].LineTotal != -2 {
		t.Fatalf("second line total = %#v", invoice.Items[1].LineTotal)
	}
	if invoice.ServiceSubtotal == nil || *invoice.ServiceSubtotal != 2 {
		t.Fatalf("subtotal = %#v", invoice.ServiceSubtotal)
	}
	if invoice.PayableTotal == nil || *invoice.PayableTotal != 9 {
		t.Fatalf("payable total = %#v", invoice.PayableTotal)
	}
}

func TestBuildTransactionInvoiceExplicitOverridesAndBuyerFallback(t *testing.T) {
	firstName, lastName, mobile := "Mina", "Karimi", "09121111111"
	customer := &models.Customer{RepresentativeFirstName: firstName, RepresentativeLastName: lastName, RepresentativeMobile: mobile}
	transaction := &models.Transaction{ID: 7, Amount: 500}
	zero, subtotal, payable := int64(0), int64(99), int64(0)
	lineOverride := int64(77)
	request := &dto.CreateTransactionInvoiceRequest{
		TransactionInvoiceContentRequest: dto.TransactionInvoiceContentRequest{
			ServiceSubtotal: dto.Optional[int64]{Set: true, Value: &subtotal},
			PayableTotal:    dto.Optional[int64]{Set: true, Value: &payable},
			Tax:             dto.Optional[int64]{Set: true, Value: &zero},
			Items: dto.Optional[[]dto.TransactionInvoiceItemRequest]{Set: true, Value: &[]dto.TransactionInvoiceItemRequest{{
				Quantity: optionalString("2"), UnitPrice: optionalInt64(3), Total: optionalInt64(lineOverride),
			}}},
		},
	}

	invoice, err := buildTransactionInvoice(request, transaction, customer)
	if err != nil {
		t.Fatal(err)
	}
	if invoice.BuyerName == nil || *invoice.BuyerName != "Mina Karimi" {
		t.Fatalf("representative fallback = %#v", invoice.BuyerName)
	}
	if invoice.ServiceSubtotal == nil || *invoice.ServiceSubtotal != lineOverride || invoice.PayableTotal == nil || *invoice.PayableTotal != 0 {
		t.Fatalf("explicit overrides were not preserved: subtotal=%v payable=%v", invoice.ServiceSubtotal, invoice.PayableTotal)
	}
	if invoice.Items[0].LineTotal == nil || *invoice.Items[0].LineTotal != lineOverride {
		t.Fatalf("line override = %#v", invoice.Items[0].LineTotal)
	}
}

func TestBuildTransactionInvoiceBuyerDefaultsAndOverrides(t *testing.T) {
	company, nationalID, phone, address, postal := "Company", "123", "021", "Address", "456"
	customer := &models.Customer{
		CompanyName: &company, NationalID: &nationalID, CompanyPhone: &phone,
		CompanyAddress: &address, PostalCode: &postal,
		RepresentativeFirstName: "Mina", RepresentativeLastName: "Karimi", RepresentativeMobile: "0912",
	}
	transaction := &models.Transaction{ID: 1, Amount: 100}
	invoice, err := buildTransactionInvoice(&dto.CreateTransactionInvoiceRequest{}, transaction, customer)
	if err != nil {
		t.Fatal(err)
	}
	for name, field := range map[string]struct {
		got  *string
		want string
	}{
		"name": {invoice.BuyerName, company}, "national ID": {invoice.BuyerNationalID, nationalID},
		"phone": {invoice.BuyerPhone, phone}, "address": {invoice.BuyerAddress, address}, "postal code": {invoice.BuyerPostalCode, postal},
	} {
		if field.got == nil || *field.got != field.want {
			t.Errorf("buyer %s = %v, want %q", name, field.got, field.want)
		}
	}
	if invoice.SellerName != nil || invoice.SellerNationalID != nil || invoice.SellerRegistrationNumber != nil || invoice.SellerPostalCode != nil || invoice.SellerWebsite != nil || invoice.SellerAddress != nil || invoice.BankName != nil || invoice.IBAN != nil || invoice.AccountNumber != nil {
		t.Fatal("seller and bank details should be blank by default")
	}

	blank := "  "
	customer.CompanyName, customer.CompanyPhone = &blank, &blank
	request := &dto.CreateTransactionInvoiceRequest{TransactionInvoiceContentRequest: dto.TransactionInvoiceContentRequest{
		BuyerNationalID: dto.Optional[string]{Set: true}, BuyerAddress: optionalString(""), SellerName: optionalString("Seller"), BankName: optionalString("Bank"),
	}}
	invoice, err = buildTransactionInvoice(request, transaction, customer)
	if err != nil {
		t.Fatal(err)
	}
	if invoice.BuyerName == nil || *invoice.BuyerName != "Mina Karimi" || invoice.BuyerPhone == nil || *invoice.BuyerPhone != "0912" {
		t.Fatalf("representative fallback: name=%v phone=%v", invoice.BuyerName, invoice.BuyerPhone)
	}
	if invoice.BuyerNationalID != nil || invoice.BuyerAddress == nil || *invoice.BuyerAddress != "" {
		t.Fatal("explicit null and empty buyer values must override defaults")
	}
	if invoice.SellerName == nil || *invoice.SellerName != "Seller" || invoice.BankName == nil || *invoice.BankName != "Bank" {
		t.Fatal("explicit seller and bank values must be retained")
	}
	if *customer.NationalID != nationalID || *customer.CompanyAddress != address || transaction.Amount != 100 {
		t.Fatal("building invoice modified the transaction or customer")
	}
}

func TestBuildTransactionInvoiceDefaultsTaxFromSubtotalAndAllowsOverride(t *testing.T) {
	transaction := &models.Transaction{ID: 8, Amount: 500}
	customer := &models.Customer{RepresentativeFirstName: "Mina", RepresentativeLastName: "Karimi"}
	zeroCharges := int64(0)
	lineTotal := int64(25)
	request := &dto.CreateTransactionInvoiceRequest{
		TransactionInvoiceContentRequest: dto.TransactionInvoiceContentRequest{
			Charges: dto.Optional[int64]{Set: true, Value: &zeroCharges},
			Items: dto.Optional[[]dto.TransactionInvoiceItemRequest]{Set: true, Value: &[]dto.TransactionInvoiceItemRequest{{
				Total: optionalInt64(lineTotal),
			}}},
		},
	}

	invoice, err := buildTransactionInvoice(request, transaction, customer)
	if err != nil {
		t.Fatal(err)
	}
	if invoice.Tax == nil || *invoice.Tax != 3 {
		t.Fatalf("default tax = %#v, want 3 for 10%% of 25 rounded halfway away from zero", invoice.Tax)
	}
	if invoice.PayableTotal == nil || *invoice.PayableTotal != 28 {
		t.Fatalf("payable total with default tax = %#v, want 28", invoice.PayableTotal)
	}

	override := int64(7)
	request.Tax = dto.Optional[int64]{Set: true, Value: &override}
	invoice, err = buildTransactionInvoice(request, transaction, customer)
	if err != nil {
		t.Fatal(err)
	}
	if invoice.Tax == nil || *invoice.Tax != 7 || invoice.PayableTotal == nil || *invoice.PayableTotal != 32 {
		t.Fatalf("explicit tax override was not applied: tax=%v payable=%v", invoice.Tax, invoice.PayableTotal)
	}
}

func TestBuildTransactionInvoiceLeavesIncompleteCalculationsUnset(t *testing.T) {
	transaction := &models.Transaction{ID: 7, Amount: 500}
	customer := &models.Customer{RepresentativeFirstName: "Mina", RepresentativeLastName: "Karimi"}
	request := &dto.CreateTransactionInvoiceRequest{
		TransactionInvoiceContentRequest: dto.TransactionInvoiceContentRequest{
			Items: dto.Optional[[]dto.TransactionInvoiceItemRequest]{Set: true, Value: &[]dto.TransactionInvoiceItemRequest{{Quantity: optionalString("2"), UnitPrice: dto.Optional[int64]{Set: true}}}},
		},
	}

	invoice, err := buildTransactionInvoice(request, transaction, customer)
	if err != nil {
		t.Fatal(err)
	}
	if invoice.ServiceSubtotal != nil {
		t.Fatalf("incomplete subtotal = %v, want nil", *invoice.ServiceSubtotal)
	}
	if invoice.PayableTotal == nil || *invoice.PayableTotal != 500 {
		t.Fatalf("creation payable default = %#v", invoice.PayableTotal)
	}
}

func TestUpdateTransactionInvoicePreservesOmittedAndReplacesItems(t *testing.T) {
	buyer := "Buyer"
	tax, charges, subtotal, payable := int64(10), int64(2), int64(20), int64(32)
	oldQuantity, oldPrice, oldLine := "2", int64(10), int64(20)
	existing := &models.TransactionInvoice{
		ID: 9, InvoiceNumber: 55, TransactionID: 77, BuyerName: &buyer,
		ServiceSubtotal: &subtotal, Tax: &tax, Charges: &charges, PayableTotal: &payable,
		Items: []models.TransactionInvoiceItem{{Position: 1, Quantity: &oldQuantity, UnitPrice: &oldPrice, LineTotal: &oldLine}},
	}

	updated, err := applyTransactionInvoiceUpdate(existing, &dto.UpdateTransactionInvoiceRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if updated.InvoiceNumber != 55 || updated.TransactionID != 77 || updated.BuyerName == nil || *updated.BuyerName != buyer || len(updated.Items) != 1 {
		t.Fatalf("omitted fields were not preserved: %#v", updated)
	}

	newItems := []dto.TransactionInvoiceItemRequest{
		{Quantity: optionalString("3"), UnitPrice: optionalInt64(10), Total: optionalInt64(30)},
		{Quantity: optionalString("1"), UnitPrice: optionalInt64(2), Total: optionalInt64(2)},
	}
	updated, err = applyTransactionInvoiceUpdate(existing, &dto.UpdateTransactionInvoiceRequest{
		TransactionInvoiceContentRequest: dto.TransactionInvoiceContentRequest{
			Items: dto.Optional[[]dto.TransactionInvoiceItemRequest]{Set: true, Value: &newItems},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(updated.Items) != 2 || updated.Items[0].Position != 1 || updated.Items[1].Position != 2 {
		t.Fatalf("replaced item positions = %#v", updated.Items)
	}
	if updated.ServiceSubtotal == nil || *updated.ServiceSubtotal != 32 || updated.Tax == nil || *updated.Tax != 3 || updated.PayableTotal == nil || *updated.PayableTotal != 37 {
		t.Fatalf("downstream recalculation failed: subtotal=%v payable=%v", updated.ServiceSubtotal, updated.PayableTotal)
	}

	zero := int64(0)
	items := []dto.TransactionInvoiceItemRequest{}
	updated, err = applyTransactionInvoiceUpdate(existing, &dto.UpdateTransactionInvoiceRequest{
		TransactionInvoiceContentRequest: dto.TransactionInvoiceContentRequest{
			Items:        dto.Optional[[]dto.TransactionInvoiceItemRequest]{Set: true, Value: &items},
			PayableTotal: dto.Optional[int64]{Set: true, Value: &zero},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(updated.Items) != 0 || updated.PayableTotal == nil || *updated.PayableTotal != 0 {
		t.Fatalf("explicit item replacement/zero failed: %#v", updated)
	}
}

func TestInvoiceRecalculationHonorsSameRequestOverrides(t *testing.T) {
	subtotal, tax, charges, payable := int64(100), int64(40), int64(2), int64(142)
	existing := &models.TransactionInvoice{ServiceSubtotal: &subtotal, Tax: &tax, Charges: &charges, PayableTotal: &payable}
	newSubtotal, customTax, customPayable := int64(200), int64(7), int64(999)
	updated, err := applyTransactionInvoiceUpdate(existing, &dto.UpdateTransactionInvoiceRequest{TransactionInvoiceContentRequest: dto.TransactionInvoiceContentRequest{
		ServiceSubtotal: optionalInt64(newSubtotal), Tax: optionalInt64(customTax), PayableTotal: optionalInt64(customPayable),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Tax == nil || *updated.Tax != customTax || updated.PayableTotal == nil || *updated.PayableTotal != customPayable {
		t.Fatalf("same-request overrides were lost: tax=%v payable=%v", updated.Tax, updated.PayableTotal)
	}
	updated, err = applyTransactionInvoiceUpdate(updated, &dto.UpdateTransactionInvoiceRequest{TransactionInvoiceContentRequest: dto.TransactionInvoiceContentRequest{ServiceSubtotal: optionalInt64(300)}})
	if err != nil {
		t.Fatal(err)
	}
	if updated.ServiceSubtotal == nil || *updated.ServiceSubtotal != subtotal || updated.Tax == nil || *updated.Tax != customTax || updated.PayableTotal == nil || *updated.PayableTotal != customPayable {
		t.Fatalf("read-only subtotal changed: tax=%v payable=%v", updated.Tax, updated.PayableTotal)
	}
}

func TestUpdateTransactionInvoiceExplicitClearRecalculatesDependents(t *testing.T) {
	tax, charges, subtotal, payable := int64(10), int64(2), int64(20), int64(32)
	existing := &models.TransactionInvoice{ID: 9, ServiceSubtotal: &subtotal, Tax: &tax, Charges: &charges, PayableTotal: &payable}
	request := &dto.UpdateTransactionInvoiceRequest{TransactionInvoiceContentRequest: dto.TransactionInvoiceContentRequest{
		Tax: dto.Optional[int64]{Set: true, Value: nil},
	}}

	updated, err := applyTransactionInvoiceUpdate(existing, request)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Tax != nil || updated.PayableTotal != nil {
		t.Fatalf("cleared tax did not clear dependent payable total: tax=%v payable=%v", updated.Tax, updated.PayableTotal)
	}
}

func TestUpdateTransactionInvoiceItemReplacementAndClear(t *testing.T) {
	first, second := "first", "second"
	firstTotal, secondTotal, subtotal, tax, charges, payable := int64(10), int64(20), int64(30), int64(3), int64(2), int64(35)
	existing := &models.TransactionInvoice{
		Items: []models.TransactionInvoiceItem{
			{ID: 1, Position: 1, Description: &first, LineTotal: &firstTotal},
			{ID: 2, Position: 2, Description: &second, LineTotal: &secondTotal},
		},
		ServiceSubtotal: &subtotal, Tax: &tax, Charges: &charges, PayableTotal: &payable,
	}
	items := []dto.TransactionInvoiceItemRequest{{Description: optionalString(second), Total: optionalInt64(secondTotal)}}
	updated, err := applyTransactionInvoiceUpdate(existing, &dto.UpdateTransactionInvoiceRequest{TransactionInvoiceContentRequest: dto.TransactionInvoiceContentRequest{
		Items: dto.Optional[[]dto.TransactionInvoiceItemRequest]{Set: true, Value: &items},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(updated.Items) != 1 || updated.Items[0].Position != 1 || *updated.Items[0].Description != second || *updated.ServiceSubtotal != 20 || *updated.PayableTotal != 24 {
		t.Fatalf("item replacement failed: %#v", updated)
	}
	cleared, err := applyTransactionInvoiceUpdate(updated, &dto.UpdateTransactionInvoiceRequest{TransactionInvoiceContentRequest: dto.TransactionInvoiceContentRequest{
		Items: dto.Optional[[]dto.TransactionInvoiceItemRequest]{Set: true},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(cleared.Items) != 0 || cleared.ServiceSubtotal != nil || cleared.Tax != nil || cleared.PayableTotal != nil {
		t.Fatalf("cleared items did not clear dependent values: %#v", cleared)
	}
	if len(existing.Items) != 2 || existing.Items[0].ID != 1 || *existing.ServiceSubtotal != 30 {
		t.Fatal("update mutated the original invoice")
	}
}

func TestUpdateTransactionInvoiceReordersItems(t *testing.T) {
	first, second := "first", "second"
	firstTotal, secondTotal, charges := int64(-10), int64(20), int64(0)
	existing := &models.TransactionInvoice{
		Items: []models.TransactionInvoiceItem{
			{Position: 1, Description: &first, LineTotal: &firstTotal},
			{Position: 2, Description: &second, LineTotal: &secondTotal},
		},
		Charges: &charges,
	}
	items := []dto.TransactionInvoiceItemRequest{
		{Description: optionalString(second), Total: optionalInt64(secondTotal)},
		{Description: optionalString(first), Total: optionalInt64(firstTotal)},
	}
	updated, err := applyTransactionInvoiceUpdate(existing, &dto.UpdateTransactionInvoiceRequest{TransactionInvoiceContentRequest: dto.TransactionInvoiceContentRequest{
		Items: dto.Optional[[]dto.TransactionInvoiceItemRequest]{Set: true, Value: &items},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(updated.Items) != 2 || updated.Items[0].Position != 1 || *updated.Items[0].Description != second || updated.Items[1].Position != 2 || *updated.Items[1].Description != first {
		t.Fatalf("item order = %#v", updated.Items)
	}
	if updated.ServiceSubtotal == nil || *updated.ServiceSubtotal != 10 || updated.PayableTotal == nil || *updated.PayableTotal != 11 {
		t.Fatalf("totals after reorder: subtotal=%v payable=%v", updated.ServiceSubtotal, updated.PayableTotal)
	}
}

func TestInvoiceRequestJSONUsesExplicitItemArray(t *testing.T) {
	var request dto.UpdateTransactionInvoiceRequest
	if err := json.Unmarshal([]byte(`{"items":[]}`), &request); err != nil {
		t.Fatal(err)
	}
	if !request.Items.Set || request.Items.Value == nil || len(*request.Items.Value) != 0 {
		t.Fatalf("explicit empty item array was not preserved: %#v", request.Items)
	}
}

func TestCreateTransactionInvoiceRequiresExistingTransaction(t *testing.T) {
	invoiceRepo := &transactionInvoiceTestRepository{}
	flow := NewTransactionInvoiceFlow(invoiceRepo, &transactionInvoiceTestTransactionRepository{}, nil, nil)
	_, err := flow.Create(context.Background(), &dto.CreateTransactionInvoiceRequest{TransactionUUID: "00000000-0000-0000-0000-000000000001"})
	if !errors.Is(err, ErrTransactionNotFound) {
		t.Fatalf("create with missing transaction: %v", err)
	}
	if invoiceRepo.created {
		t.Fatal("invoice was created without a transaction")
	}
}

func TestValidateInvoiceCreationConflicts(t *testing.T) {
	tests := []struct {
		name     string
		metadata string
		invoice  *models.TransactionInvoice
		want     error
	}{
		{name: "no invoice", metadata: `{}`},
		{name: "external invoice", metadata: `{"customer_invoice_uuid":"123"}`, want: ErrTransactionExternalInvoiceExists},
		{name: "active invoice", metadata: `{}`, invoice: &models.TransactionInvoice{ID: 1}, want: ErrTransactionInvoiceAlreadyExists},
		{name: "deleted invoice", metadata: `{}`, invoice: &models.TransactionInvoice{DeletedAt: gorm.DeletedAt{Valid: true}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			flow := &TransactionInvoiceFlowImpl{invoiceRepo: &transactionInvoiceTestRepository{invoice: tc.invoice}}
			err := flow.validateInvoiceCreation(context.Background(), &models.Transaction{ID: 1, Metadata: json.RawMessage(tc.metadata)})
			if !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestValidateInvoiceCreationRejectsInvalidMetadata(t *testing.T) {
	flow := &TransactionInvoiceFlowImpl{invoiceRepo: &transactionInvoiceTestRepository{}}
	if err := flow.validateInvoiceCreation(context.Background(), &models.Transaction{Metadata: json.RawMessage(`{`)}); err == nil {
		t.Fatal("invalid metadata must not bypass the external invoice check")
	}
}

func TestEnsureNoTransactionInvoice(t *testing.T) {
	for _, tc := range []struct {
		name    string
		invoice *models.TransactionInvoice
		want    error
	}{
		{name: "no invoice"},
		{name: "active invoice", invoice: &models.TransactionInvoice{ID: 1}, want: ErrTransactionInvoiceAlreadyExists},
		{name: "deleted invoice", invoice: &models.TransactionInvoice{DeletedAt: gorm.DeletedAt{Valid: true}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := ensureNoTransactionInvoice(context.Background(), &transactionInvoiceTestRepository{invoice: tc.invoice}, 1)
			if !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestSoftDeletedInvoiceNoLongerBlocksInvoiceChoices(t *testing.T) {
	ctx := context.Background()
	invoiceRepo := &transactionInvoiceTestRepository{invoice: &models.TransactionInvoice{ID: 1}}
	flow := &TransactionInvoiceFlowImpl{invoiceRepo: invoiceRepo}
	transaction := &models.Transaction{ID: 42}
	if err := flow.validateInvoiceCreation(ctx, transaction); !errors.Is(err, ErrTransactionInvoiceAlreadyExists) {
		t.Fatalf("replacement before deletion: %v", err)
	}
	if err := ensureNoTransactionInvoice(ctx, invoiceRepo, transaction.ID); !errors.Is(err, ErrTransactionInvoiceAlreadyExists) {
		t.Fatalf("external link before deletion: %v", err)
	}
	if err := invoiceRepo.SoftDelete(ctx, 1, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := flow.validateInvoiceCreation(ctx, transaction); err != nil {
		t.Fatalf("replacement after deletion: %v", err)
	}
	if err := ensureNoTransactionInvoice(ctx, invoiceRepo, transaction.ID); err != nil {
		t.Fatalf("external link after deletion: %v", err)
	}
}

func optionalString(value string) dto.Optional[string] {
	return dto.Optional[string]{Set: true, Value: &value}
}
func optionalInt64(value int64) dto.Optional[int64] {
	return dto.Optional[int64]{Set: true, Value: &value}
}

func TestTransactionInvoiceFlowPersistsThroughRepository(t *testing.T) {
	dsn := os.Getenv("YAMATA_TRANSACTION_INVOICE_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("YAMATA_TRANSACTION_INVOICE_TEST_POSTGRES_DSN is not set")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.Exec(`CREATE TEMP TABLE transactions (id BIGINT PRIMARY KEY)`).Error; err != nil {
		t.Fatal(err)
	}
	// Updates and deletion retire PDF metadata through the real repository.
	// Use the migration in this connection's temporary schema for isolation.
	pdfMigration, err := os.ReadFile("../migrations/0181_create_transaction_invoice_pdfs.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(strings.Replace(string(pdfMigration), "CREATE TABLE transaction_invoice_pdfs", "CREATE TEMP TABLE transaction_invoice_pdfs", 1)).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO transactions (id) VALUES (42)`).Error; err != nil {
		t.Fatal(err)
	}

	transaction := &models.Transaction{
		ID:         42,
		UUID:       uuid.MustParse("00000000-0000-0000-0000-000000000042"),
		CustomerID: 7,
		Amount:     1000,
	}
	customer := &models.Customer{ID: 7, RepresentativeFirstName: "Mina", RepresentativeLastName: "Karimi"}
	invoiceRepo := &transactionInvoiceTestRepository{}
	flow := NewTransactionInvoiceFlow(
		invoiceRepo,
		&transactionInvoiceTestTransactionRepository{transaction: transaction},
		&transactionInvoiceTestCustomerRepository{customer: customer},
		db,
	)
	lineTotal := int64(25)
	request := &dto.CreateTransactionInvoiceRequest{
		TransactionUUID: transaction.UUID.String(),
		TransactionInvoiceContentRequest: dto.TransactionInvoiceContentRequest{
			Items: dto.Optional[[]dto.TransactionInvoiceItemRequest]{Set: true, Value: &[]dto.TransactionInvoiceItemRequest{{
				Total: optionalInt64(lineTotal),
			}}},
		},
	}

	created, err := flow.Create(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if !invoiceRepo.created || created == nil || created.InvoiceNumber != 9001 || created.TransactionUUID != transaction.UUID.String() {
		t.Fatalf("create was not persisted through repository: %#v", created)
	}

	fetched, err := flow.GetByTransactionUUID(context.Background(), transaction.UUID.String())
	if err != nil {
		t.Fatal(err)
	}
	if fetched == nil || fetched.InvoiceNumber != created.InvoiceNumber {
		t.Fatalf("repository read returned %#v", fetched)
	}

	updated, err := flow.Update(context.Background(), transaction.UUID.String(), &dto.UpdateTransactionInvoiceRequest{
		TransactionInvoiceContentRequest: dto.TransactionInvoiceContentRequest{
			BuyerName: optionalString("Updated buyer"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !invoiceRepo.updated || updated.BuyerName == nil || *updated.BuyerName != "Updated buyer" {
		t.Fatalf("update was not persisted through repository: %#v", updated)
	}

	if err := flow.SoftDelete(context.Background(), transaction.UUID.String()); err != nil {
		t.Fatal(err)
	}
	if !invoiceRepo.deleted {
		t.Fatal("soft delete was not persisted through repository")
	}
	if _, err := flow.GetByTransactionUUID(context.Background(), transaction.UUID.String()); !errors.Is(err, ErrTransactionInvoiceNotFound) {
		t.Fatalf("lookup after soft delete = %v, want ErrTransactionInvoiceNotFound", err)
	}
}

func TestGetForCustomerByTransactionUUIDRejectsBeforeInvoiceRead(t *testing.T) {
	active := true
	ownerID := uint(7)
	transaction := &models.Transaction{ID: 10, CustomerID: ownerID, UUID: uuid.New()}
	cases := []struct {
		name           string
		uuid           string
		customerID     uint
		customer       *models.Customer
		transaction    *models.Transaction
		want           error
		customerErr    error
		transactionErr error
	}{
		{name: "malformed uuid", uuid: "bad", customerID: ownerID, want: ErrTransactionUUIDInvalid},
		{name: "zero customer", uuid: transaction.UUID.String(), want: ErrCustomerNotFound},
		{name: "missing customer", uuid: transaction.UUID.String(), customerID: ownerID, want: ErrCustomerNotFound},
		{name: "inactive customer", uuid: transaction.UUID.String(), customerID: ownerID, customer: &models.Customer{ID: ownerID}, want: ErrAccountInactive},
		{name: "missing transaction", uuid: transaction.UUID.String(), customerID: ownerID, customer: &models.Customer{ID: ownerID, IsActive: &active}, want: ErrTransactionNotFound},
		{name: "foreign owner", uuid: transaction.UUID.String(), customerID: ownerID, customer: &models.Customer{ID: ownerID, IsActive: &active}, transaction: &models.Transaction{ID: 10, CustomerID: 99, UUID: transaction.UUID}, want: ErrTransactionInvoiceForbidden},
		{name: "customer repository failure", uuid: transaction.UUID.String(), customerID: ownerID, customerErr: errors.New("customer db failed"), want: errors.New("customer db failed")},
		{name: "transaction repository failure", uuid: transaction.UUID.String(), customerID: ownerID, customer: &models.Customer{ID: ownerID, IsActive: &active}, transactionErr: errors.New("transaction db failed"), want: errors.New("transaction db failed")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tr := &transactionInvoiceTestTransactionRepository{transaction: tc.transaction, err: tc.transactionErr}
			cr := &transactionInvoiceTestCustomerRepository{customer: tc.customer, err: tc.customerErr}
			ir := &transactionInvoiceTestRepository{}
			flow := &TransactionInvoiceFlowImpl{transactionRepo: tr, customerRepo: cr, invoiceRepo: ir}
			_, err := flow.GetForCustomerByTransactionUUID(context.Background(), tc.uuid, tc.customerID)
			if err == nil || !strings.Contains(err.Error(), tc.want.Error()) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
			if ir.lookupCalls != 0 {
				t.Fatalf("invoice repository called %d times on rejection", ir.lookupCalls)
			}
		})
	}
}

func TestInvoiceIssueRequestChecksBothInvoiceTypesBeforeCooldown(t *testing.T) {
	active := true
	customerID := uint(7)
	transactionUUID := uuid.New()
	for _, tc := range []struct {
		name      string
		metadata  string
		invoice   *models.TransactionInvoice
		want      error
		lookupErr error
		ownerID   uint
	}{
		{name: "structured invoice", invoice: &models.TransactionInvoice{ID: 9}, want: ErrInvoiceIssueAlreadyAssigned},
		{name: "uploaded invoice", metadata: `{"customer_invoice_uuid":"11111111-1111-4111-8111-111111111111"}`, want: ErrInvoiceIssueAlreadyAssigned},
		{name: "deleted structured invoice", invoice: &models.TransactionInvoice{ID: 9, DeletedAt: gorm.DeletedAt{Valid: true}}, want: ErrCacheNotAvailable},
		{name: "no invoice", want: ErrCacheNotAvailable},
		{name: "foreign owner", ownerID: 99, want: ErrForbidden},
		{name: "invoice repository failure", lookupErr: errors.New("invoice db failed"), want: errors.New("invoice db failed")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner := customerID
			if tc.ownerID != 0 {
				owner = tc.ownerID
			}
			trx := &models.Transaction{ID: 10, CustomerID: owner, UUID: transactionUUID, Metadata: []byte(tc.metadata)}
			invoiceRepo := &transactionInvoiceTestRepository{invoice: tc.invoice, lookupErr: tc.lookupErr}
			flow := &PaymentFlowImpl{
				customerRepo:           &transactionInvoiceTestCustomerRepository{customer: &models.Customer{ID: customerID, IsActive: &active}},
				transactionRepo:        &transactionInvoiceTestTransactionRepository{transaction: trx},
				transactionInvoiceRepo: invoiceRepo,
			}
			_, err := flow.NotifyInvoiceIssueRequest(context.Background(), &dto.NotifyInvoiceIssueRequest{TransactionUUID: transactionUUID.String()}, customerID, nil)
			if err == nil || !strings.Contains(err.Error(), tc.want.Error()) {
				t.Fatalf("error=%v want=%v", err, tc.want)
			}
			if tc.want == ErrInvoiceIssueAlreadyAssigned && invoiceRepo.lookupCalls != 1 {
				t.Fatalf("lookup calls=%d, want 1", invoiceRepo.lookupCalls)
			}
		})
	}
}

type transactionInvoiceTestTransactionRepository struct {
	repository.TransactionRepository
	transaction *models.Transaction
	err         error
	byUUIDCalls int
}

func (r *transactionInvoiceTestTransactionRepository) ByUUID(context.Context, string) (*models.Transaction, error) {
	r.byUUIDCalls++
	return r.transaction, r.err
}

func (r *transactionInvoiceTestTransactionRepository) ByID(context.Context, uint) (*models.Transaction, error) {
	return r.transaction, r.err
}

type transactionInvoiceTestCustomerRepository struct {
	repository.CustomerRepository
	customer *models.Customer
	err      error
	calls    int
}

func (r *transactionInvoiceTestCustomerRepository) ByID(context.Context, uint) (*models.Customer, error) {
	r.calls++
	return r.customer, r.err
}

type transactionInvoiceTestRepository struct {
	invoice     *models.TransactionInvoice
	created     bool
	updated     bool
	deleted     bool
	lookupCalls int
	lookupErr   error
}

func (r *transactionInvoiceTestRepository) Create(
	_ context.Context,
	invoice *models.TransactionInvoice,
	items []*models.TransactionInvoiceItem,
) error {
	invoice.ID = 501
	invoice.InvoiceNumber = 9001
	r.invoice = cloneTransactionInvoiceTestValue(invoice, items)
	r.created = true
	return nil
}

func (r *transactionInvoiceTestRepository) ByTransactionID(
	_ context.Context,
	_ uint,
) (*models.TransactionInvoice, error) {
	r.lookupCalls++
	if r.lookupErr != nil {
		return nil, r.lookupErr
	}
	if r.invoice == nil || r.invoice.DeletedAt.Valid {
		return nil, nil
	}
	return cloneInvoice(r.invoice), nil
}

func (r *transactionInvoiceTestRepository) UpdateWithItems(
	_ context.Context,
	invoice *models.TransactionInvoice,
	items []*models.TransactionInvoiceItem,
	replaceItems, _ bool,
) error {
	if replaceItems {
		r.invoice = cloneTransactionInvoiceTestValue(invoice, items)
	} else {
		previousItems := r.invoice.Items
		r.invoice = cloneInvoice(invoice)
		r.invoice.Items = previousItems
	}
	r.updated = true
	return nil
}

func (r *transactionInvoiceTestRepository) SoftDelete(
	_ context.Context,
	invoiceID uint,
	deletedAt time.Time,
) error {
	if r.invoice == nil || r.invoice.ID != invoiceID {
		return gorm.ErrRecordNotFound
	}
	if deletedAt.IsZero() {
		deletedAt = time.Now().UTC()
	}
	r.invoice.DeletedAt = gorm.DeletedAt{Time: deletedAt, Valid: true}
	r.deleted = true
	return nil
}

func cloneTransactionInvoiceTestValue(
	invoice *models.TransactionInvoice,
	items []*models.TransactionInvoiceItem,
) *models.TransactionInvoice {
	clone := cloneInvoice(invoice)
	clone.Items = make([]models.TransactionInvoiceItem, len(items))
	for i, item := range items {
		clone.Items[i] = *item
	}
	return clone
}

func TestInvoiceLineTotalCalculation(t *testing.T) {
	tests := []struct {
		name                string
		item                dto.TransactionInvoiceItemRequest
		wantTotal, wantLine *int64
		wantOverflow        bool
	}{
		{name: "rounded decimal less discount", item: dto.TransactionInvoiceItemRequest{Quantity: optionalString("1.5"), UnitPrice: optionalInt64(3), DiscountAmount: optionalInt64(1)}, wantTotal: invoiceInt64Ptr(5), wantLine: invoiceInt64Ptr(4)},
		{name: "negative rounding", item: dto.TransactionInvoiceItemRequest{Quantity: optionalString("-1.5"), UnitPrice: optionalInt64(1)}, wantTotal: invoiceInt64Ptr(-2), wantLine: invoiceInt64Ptr(-2)},
		{name: "editable total overrides default", item: dto.TransactionInvoiceItemRequest{Quantity: optionalString("2"), UnitPrice: optionalInt64(5), Total: optionalInt64(50), DiscountAmount: optionalInt64(8)}, wantTotal: invoiceInt64Ptr(50), wantLine: invoiceInt64Ptr(42)},
		{name: "explicit null total stays incomplete", item: dto.TransactionInvoiceItemRequest{Quantity: optionalString("2"), Total: dto.Optional[int64]{Set: true}}},
		{name: "missing quantity", item: dto.TransactionInvoiceItemRequest{}},
		{name: "product overflow", item: dto.TransactionInvoiceItemRequest{Quantity: optionalString("2"), UnitPrice: optionalInt64(math.MaxInt64)}, wantOverflow: true},
		{name: "subtraction overflow", item: dto.TransactionInvoiceItemRequest{Total: optionalInt64(math.MaxInt64), DiscountAmount: optionalInt64(-1)}, wantOverflow: true},
		{name: "minimum discount overflow", item: dto.TransactionInvoiceItemRequest{Total: optionalInt64(0), DiscountAmount: optionalInt64(math.MinInt64)}, wantOverflow: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			items := []dto.TransactionInvoiceItemRequest{tc.item}
			invoice, err := buildTransactionInvoice(&dto.CreateTransactionInvoiceRequest{TransactionInvoiceContentRequest: dto.TransactionInvoiceContentRequest{Items: dto.Optional[[]dto.TransactionInvoiceItemRequest]{Set: true, Value: &items}}}, &models.Transaction{}, &models.Customer{})
			if tc.wantOverflow {
				if !errors.Is(err, ErrTransactionInvoiceAmountOverflow) {
					t.Fatalf("error = %v, want overflow", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got := invoice.Items[0]
			if (got.Total == nil) != (tc.wantTotal == nil) || got.Total != nil && *got.Total != *tc.wantTotal {
				t.Fatalf("total = %v, want %v", got.Total, tc.wantTotal)
			}
			if (got.LineTotal == nil) != (tc.wantLine == nil) || got.LineTotal != nil && *got.LineTotal != *tc.wantLine {
				t.Fatalf("line_total = %v, want %v", got.LineTotal, tc.wantLine)
			}
		})
	}
}

func TestInvoiceItemDiscountUpdateRecalculatesInvoice(t *testing.T) {
	oldTotal, oldLine, subtotal, tax, charges, payable := int64(100), int64(90), int64(90), int64(9), int64(3), int64(102)
	existing := &models.TransactionInvoice{Items: []models.TransactionInvoiceItem{{Total: &oldTotal, LineTotal: &oldLine}}, ServiceSubtotal: &subtotal, Tax: &tax, Charges: &charges, PayableTotal: &payable}
	items := []dto.TransactionInvoiceItemRequest{{Total: optionalInt64(100), DiscountAmount: optionalInt64(25)}}
	updated, err := applyTransactionInvoiceUpdate(existing, &dto.UpdateTransactionInvoiceRequest{TransactionInvoiceContentRequest: dto.TransactionInvoiceContentRequest{Items: dto.Optional[[]dto.TransactionInvoiceItemRequest]{Set: true, Value: &items}}})
	if err != nil {
		t.Fatal(err)
	}
	if *updated.Items[0].LineTotal != 75 || *updated.ServiceSubtotal != 75 || *updated.Tax != 8 || *updated.PayableTotal != 86 {
		t.Fatalf("incorrect recalculation: %+v, line %+v", updated, updated.Items[0])
	}
	if *existing.Items[0].LineTotal != 90 || *existing.PayableTotal != 102 {
		t.Fatal("original invoice changed")
	}
}

func TestInvoiceAcceptsCalculatedFieldsAndRecalculatesFromEditedItems(t *testing.T) {
	var req dto.UpdateTransactionInvoiceRequest
	if err := json.Unmarshal([]byte(`{"service_subtotal":90,"items":[{"total":100,"discount_amount":25,"line_total":90}]}`), &req); err != nil {
		t.Fatal(err)
	}
	subtotal, tax, charges, payable := int64(90), int64(9), int64(3), int64(102)
	existing := &models.TransactionInvoice{ServiceSubtotal: &subtotal, Tax: &tax, Charges: &charges, PayableTotal: &payable}
	updated, err := applyTransactionInvoiceUpdate(existing, &req)
	if err != nil {
		t.Fatal(err)
	}
	if *updated.Items[0].LineTotal != 75 || *updated.ServiceSubtotal != 75 || *updated.Tax != 8 || *updated.PayableTotal != 86 {
		t.Fatalf("unexpected totals: %+v item %+v", updated, updated.Items[0])
	}
}

func TestInvoiceDefaultAccountHolder(t *testing.T) {
	for _, tc := range []struct {
		name  string
		input dto.Optional[string]
		want  *string
	}{
		{name: "omitted", want: invoiceStringPtr("شرکت راه‌کارهای هدفمند خلاق")},
		{name: "custom", input: optionalString("Custom"), want: invoiceStringPtr("Custom")},
		{name: "empty", input: optionalString(""), want: invoiceStringPtr("")},
		{name: "null", input: dto.Optional[string]{Set: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			invoice, err := buildTransactionInvoice(&dto.CreateTransactionInvoiceRequest{TransactionInvoiceContentRequest: dto.TransactionInvoiceContentRequest{AccountHolder: tc.input}}, &models.Transaction{}, &models.Customer{})
			if err != nil {
				t.Fatal(err)
			}
			if (invoice.AccountHolder == nil) != (tc.want == nil) || invoice.AccountHolder != nil && *invoice.AccountHolder != *tc.want {
				t.Fatalf("account holder = %v, want %v", invoice.AccountHolder, tc.want)
			}
		})
	}
}
