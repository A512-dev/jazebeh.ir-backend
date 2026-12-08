package handlers

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/utils"
	"github.com/gofiber/fiber/v3"
)

func TestPaymentAmountValidation(t *testing.T) {
	customerValidator := NewPaymentHandler(nil, nil, nil, false).validator
	adminValidator := NewPaymentAdminHandler(nil, nil).(*PaymentAdminHandler).validator

	for _, amount := range []uint64{999, 1000, utils.MaxPaymentAmountWithTax, utils.MaxPaymentAmountWithTax + 1} {
		valid := amount >= 1000 && amount <= utils.MaxPaymentAmountWithTax
		requests := []struct {
			name     string
			validate func() error
		}{
			{"gateway", func() error { return customerValidator.Struct(dto.ChargeWalletRequest{AmountWithTax: amount}) }},
			{"receipt", func() error {
				return customerValidator.Struct(dto.SubmitDepositReceiptRequest{Amount: amount, FileName: "receipt.pdf", ContentType: "application/pdf", FileSize: 1, FileBase64: "YQ=="})
			}},
			{"admin charge", func() error {
				return adminValidator.Struct(dto.AdminChargeWalletRequest{CustomerID: 1, AmountWithTax: amount})
			}},
			{"admin preview", func() error {
				return adminValidator.Struct(dto.AdminPreviewWalletChargeImpactRequest{CustomerID: 1, AmountWithTax: amount})
			}},
		}
		for _, request := range requests {
			err := request.validate()
			if (err == nil) != valid {
				t.Errorf("%s amount %d: valid=%t, error=%v", request.name, amount, valid, err)
			}
		}
	}

	if got := utils.MaxPaymentAmountWithTax * 10 / 11; got != 2_000_000_000 {
		t.Errorf("maximum free balance = %d", got)
	}
}

func TestProformaPreviewRejectsAmountAboveLimit(t *testing.T) {
	app := fiber.New()
	handler := NewPaymentHandler(nil, nil, nil, false)
	app.Get("/preview", func(c fiber.Ctx) error {
		c.Locals("customer_id", uint(1))
		return handler.PreviewProformaInvoiceByAmount(c)
	})
	request := httptest.NewRequest(http.MethodGet, "/preview?amount=2200000001", nil)
	response, err := app.Test(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", response.StatusCode, http.StatusBadRequest)
	}
}
