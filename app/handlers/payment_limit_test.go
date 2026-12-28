package handlers

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/utils"
	"github.com/go-playground/validator/v10"
	"github.com/gofiber/fiber/v3"
)

func TestPaymentAmountValidation(t *testing.T) {
	customerValidator := NewPaymentHandler(nil, nil, nil, false).validator
	adminValidator := NewPaymentAdminHandler(nil, nil).(*PaymentAdminHandler).validator

	requests := []struct {
		name     string
		limit    uint64
		validate func(amount uint64) error
	}{
		{"gateway", utils.MaxPaymentAmountWithTax, func(amount uint64) error {
			return customerValidator.Struct(dto.ChargeWalletRequest{AmountWithTax: amount})
		}},
		{"receipt", utils.MaxDepositReceiptAmountWithTax, func(amount uint64) error {
			return customerValidator.Struct(dto.SubmitDepositReceiptRequest{Amount: amount, FileName: "receipt.pdf", ContentType: "application/pdf", FileSize: 1, FileBase64: "YQ=="})
		}},
		{"admin charge", utils.MaxPaymentAmountWithTax, func(amount uint64) error {
			return adminValidator.Struct(dto.AdminChargeWalletRequest{CustomerID: 1, AmountWithTax: amount})
		}},
		{"admin preview", utils.MaxPaymentAmountWithTax, func(amount uint64) error {
			return adminValidator.Struct(dto.AdminPreviewWalletChargeImpactRequest{CustomerID: 1, AmountWithTax: amount})
		}},
	}

	amounts := []uint64{
		999,
		1000,
		utils.MaxPaymentAmountWithTax,
		utils.MaxPaymentAmountWithTax + 1,
		utils.MaxDepositReceiptAmountWithTax,
		utils.MaxDepositReceiptAmountWithTax + 1,
	}
	for _, request := range requests {
		for _, amount := range amounts {
			valid := amount >= 1000 && amount <= request.limit
			err := request.validate(amount)
			if request.name == "receipt" && amount > request.limit {
				fields, ok := err.(validator.ValidationErrors)
				if !ok || len(fields) != 1 || getValidationErrorMessage(fields[0]) != fmt.Sprintf("Amount must be at most %d tomans", request.limit) {
					t.Fatalf("unexpected receipt amount validation: %v", err)
				}
			}
			if (err == nil) != valid {
				t.Errorf("%s amount %d: valid=%t, error=%v", request.name, amount, valid, err)
			}
		}
	}

	if got := utils.MaxPaymentAmountWithTax * 10 / 11; got != 2_000_000_000 {
		t.Errorf("maximum gateway free balance = %d", got)
	}
	if got := utils.MaxDepositReceiptAmountWithTax * 10 / 11; got != 8_000_000_000 {
		t.Errorf("maximum receipt free balance = %d", got)
	}
}

func TestProformaPreviewRejectsAmountAboveLimit(t *testing.T) {
	app := fiber.New()
	handler := NewPaymentHandler(nil, nil, nil, false)
	app.Get("/preview", func(c fiber.Ctx) error {
		c.Locals("customer_id", uint(1))
		return handler.PreviewProformaInvoiceByAmount(c)
	})
	request := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/preview?amount=%d", utils.MaxPaymentAmountWithTax+1), nil)
	response, err := app.Test(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", response.StatusCode, http.StatusBadRequest)
	}
}
