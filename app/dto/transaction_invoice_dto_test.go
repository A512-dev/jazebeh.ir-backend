package dto

import (
	"encoding/json"
	"testing"
)

func TestOptionalDistinguishesOmittedZeroAndNull(t *testing.T) {
	var request UpdateTransactionInvoiceRequest
	if err := json.Unmarshal([]byte(`{"tax":0}`), &request); err != nil {
		t.Fatal(err)
	}
	if !request.Tax.Set || request.Tax.Value == nil || *request.Tax.Value != 0 {
		t.Fatalf("explicit zero was not preserved: %#v", request.Tax)
	}

	request = UpdateTransactionInvoiceRequest{}
	if err := json.Unmarshal([]byte(`{"tax":null}`), &request); err != nil {
		t.Fatal(err)
	}
	if !request.Tax.Set || request.Tax.Value != nil {
		t.Fatalf("explicit null was not preserved: %#v", request.Tax)
	}

	request = UpdateTransactionInvoiceRequest{}
	if err := json.Unmarshal([]byte(`{}`), &request); err != nil {
		t.Fatal(err)
	}
	if request.Tax.Set {
		t.Fatal("omitted tax was marked as supplied")
	}
}

func TestOptionalDistinguishesExplicitEmptyString(t *testing.T) {
	var request UpdateTransactionInvoiceRequest
	if err := json.Unmarshal([]byte(`{"buyer_name":""}`), &request); err != nil {
		t.Fatal(err)
	}
	if !request.BuyerName.Set || request.BuyerName.Value == nil || *request.BuyerName.Value != "" {
		t.Fatalf("explicit empty string was not preserved: %#v", request.BuyerName)
	}
}

func TestInvoiceItemsDistinguishOmittedNullAndEmpty(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		set  bool
		null bool
	}{
		{name: "omitted", body: `{}`},
		{name: "null", body: `{"items":null}`, set: true, null: true},
		{name: "empty", body: `{"items":[]}`, set: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var request UpdateTransactionInvoiceRequest
			if err := json.Unmarshal([]byte(tc.body), &request); err != nil {
				t.Fatal(err)
			}
			if request.Items.Set != tc.set {
				t.Fatalf("items presence = %v, want %v", request.Items.Set, tc.set)
			}
			if tc.set && (request.Items.Value == nil) != tc.null {
				t.Fatalf("items value = %#v, null = %v", request.Items.Value, tc.null)
			}
			if tc.set && !tc.null && len(*request.Items.Value) != 0 {
				t.Fatal("expected an empty item collection")
			}
		})
	}
}
