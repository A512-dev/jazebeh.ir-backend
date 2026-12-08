package dto

import (
	"encoding/json"
	"os"
	"testing"
)

func TestTransactionInvoiceSwaggerItems(t *testing.T) {
	data, err := os.ReadFile("../../docs/swagger.json")
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		Paths map[string]map[string]struct {
			Responses map[string]struct {
				Schema struct {
					AllOf []struct {
						Properties map[string]struct {
							Ref string `json:"$ref"`
						} `json:"properties"`
					} `json:"allOf"`
				} `json:"schema"`
			} `json:"responses"`
		} `json:"paths"`
		Definitions map[string]struct {
			Properties map[string]struct {
				Type  string `json:"type"`
				Items struct {
					Ref string `json:"$ref"`
				} `json:"items"`
			} `json:"properties"`
		} `json:"definitions"`
	}
	if err := json.Unmarshal(data, &document); err != nil {
		t.Fatal(err)
	}
	path := document.Paths["/api/v1/payments/transaction-invoices/{transaction_uuid}"]["get"]
	if len(path.Responses["200"].Schema.AllOf) < 2 || path.Responses["200"].Schema.AllOf[1].Properties["data"].Ref != "#/definitions/dto.TransactionInvoiceResponse" {
		t.Fatalf("customer invoice route or response schema missing from Swagger: %#v", path.Responses["200"])
	}
	for _, name := range []string{"dto.TransactionInvoiceCreateSwagger", "dto.TransactionInvoiceUpdateSwagger"} {
		items := document.Definitions[name].Properties["items"]
		if items.Type != "array" || items.Items.Ref != "#/definitions/dto.TransactionInvoiceItemRequest" {
			t.Fatalf("%s items = %#v", name, items)
		}
	}
	properties := document.Definitions["dto.TransactionInvoiceItemRequest"].Properties
	for name, kind := range map[string]string{"service_code": "string", "description": "string", "unit": "string", "quantity": "string", "unit_price": "integer", "discount_amount": "integer", "total": "integer"} {
		if properties[name].Type != kind {
			t.Errorf("%s type = %q, want %q", name, properties[name].Type, kind)
		}
	}
	if document.Definitions["dto.TransactionHistoryItem"].Properties["transaction_invoice_id"].Type != "integer" {
		t.Fatal("transaction history invoice ID missing from Swagger")
	}
}

func TestInvoiceItemAcceptsCalculatedLineTotal(t *testing.T) {
	for _, input := range []string{`{"line_total":5}`, `{"line_total":null}`, `{"LINE_TOTAL":5}`} {
		var item TransactionInvoiceItemRequest
		if err := json.Unmarshal([]byte(input), &item); err != nil {
			t.Fatalf("rejected %s: %v", input, err)
		}
	}
}
