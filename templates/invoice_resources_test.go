package invoiceresources

import (
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
)

func TestRevisionDigestTracksPrintableContentAndStableItemOrder(t *testing.T) {
	description := "Service A"
	quantity := "2"
	unitPrice := int64(500)
	total := int64(1000)
	description2 := "Service B"
	base := &dto.TransactionInvoiceResponse{
		ID:            1,
		InvoiceNumber: 42,
		Items: []dto.TransactionInvoiceItemResponse{
			{ID: 10, Position: 1, Description: &description, Quantity: &quantity, UnitPrice: &unitPrice, LineTotal: &total},
			{ID: 11, Position: 2, Description: &description2, Quantity: &quantity, UnitPrice: &unitPrice, LineTotal: &total},
		},
	}
	first, err := RevisionDigest(base)
	if err != nil {
		t.Fatal(err)
	}

	// A recreated row has a new database ID and arrives in a different slice
	// order, but its saved position and printable values are unchanged.
	secondRow := base.Items[0]
	secondRow.ID = 99
	firstRow := base.Items[1]
	firstRow.ID = 98
	recreated := *base
	recreated.ID = 200
	recreated.Items = []dto.TransactionInvoiceItemResponse{firstRow, secondRow}
	second, err := RevisionDigest(&recreated)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("identical printable content produced different revisions: %s != %s", first, second)
	}

	changedDescription := "Service B"
	changed := *base
	changed.Items = append([]dto.TransactionInvoiceItemResponse(nil), base.Items...)
	changed.Items[0].Description = &changedDescription
	changedDigest, err := RevisionDigest(&changed)
	if err != nil {
		t.Fatal(err)
	}
	if first == changedDigest {
		t.Fatal("printable edit did not change the revision")
	}
}

func TestRevisionDigestKeepsAbsentMoneyDistinctFromZero(t *testing.T) {
	absent, err := RevisionDigest(&dto.TransactionInvoiceResponse{})
	if err != nil {
		t.Fatal(err)
	}
	zero := int64(0)
	withZero, err := RevisionDigest(&dto.TransactionInvoiceResponse{PayableTotal: &zero})
	if err != nil {
		t.Fatal(err)
	}
	if absent == withZero {
		t.Fatal("absent money and explicit zero produced the same revision")
	}
}
