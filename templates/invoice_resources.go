// Package invoiceresources exposes private invoice resources embedded in the
// backend binary. Callers should serve these only through authorized handlers.
package invoiceresources

import (
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"html/template"
	"io/fs"
	"math/big"
	"sort"
	"strconv"
	"strings"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
)

//go:embed transaction_invoice_fa.html transaction_invoice.css invoice_assets/logo.png invoice_assets/stamp.png invoice_assets/invoice-font.otf
var resources embed.FS

// printableInvoice is the complete, stable input used by the invoice template.
// Keep timestamps, database IDs, and fields not shown in the PDF out of this
// projection so equivalent printable invoices have the same revision digest.
type printableInvoice struct {
	Invoice printableInvoiceFields
}

type printableInvoiceFields struct {
	InvoiceNumber            uint64                 `json:"invoice_number"`
	InvoiceDate              *string                `json:"invoice_date"`
	SellerName               *string                `json:"seller_name"`
	SellerNationalID         *string                `json:"seller_national_id"`
	SellerRegistrationNumber *string                `json:"seller_registration_number"`
	SellerPostalCode         *string                `json:"seller_postal_code"`
	SellerWebsite            *string                `json:"seller_website"`
	SellerAddress            *string                `json:"seller_address"`
	BuyerName                *string                `json:"buyer_name"`
	BuyerNationalID          *string                `json:"buyer_national_id"`
	BuyerPhone               *string                `json:"buyer_phone"`
	BuyerPostalCode          *string                `json:"buyer_postal_code"`
	BuyerAddress             *string                `json:"buyer_address"`
	BankName                 *string                `json:"bank_name"`
	IBAN                     *string                `json:"iban"`
	AccountNumber            *string                `json:"account_number"`
	AccountHolder            *string                `json:"account_holder"`
	ServiceSubtotal          *int64                 `json:"service_subtotal"`
	Tax                      *int64                 `json:"tax"`
	Charges                  *int64                 `json:"charges"`
	PayableTotal             *int64                 `json:"payable_total"`
	Items                    []printableInvoiceItem `json:"items"`
}

type printableInvoiceItem struct {
	ServiceCode    *string `json:"service_code"`
	Description    *string `json:"description"`
	Unit           *string `json:"unit"`
	Quantity       *string `json:"quantity"`
	UnitPrice      *int64  `json:"unit_price"`
	DiscountAmount *int64  `json:"discount_amount"`
	LineTotal      *int64  `json:"line_total"`
}

func printableData(invoice *dto.TransactionInvoiceResponse) (printableInvoice, error) {
	if invoice == nil {
		return printableInvoice{}, fmt.Errorf("invoice is required")
	}
	items := append([]dto.TransactionInvoiceItemResponse(nil), invoice.Items...)
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].Position < items[j].Position
	})
	printableItems := make([]printableInvoiceItem, 0, len(items))
	for _, item := range items {
		printableItems = append(printableItems, printableInvoiceItem{
			ServiceCode: item.ServiceCode, Description: item.Description, Unit: item.Unit,
			Quantity: item.Quantity, UnitPrice: item.UnitPrice,
			DiscountAmount: item.DiscountAmount, LineTotal: item.LineTotal,
		})
	}
	return printableInvoice{Invoice: printableInvoiceFields{
		InvoiceNumber: invoice.InvoiceNumber, InvoiceDate: invoice.InvoiceDate,
		SellerName: invoice.SellerName, SellerNationalID: invoice.SellerNationalID,
		SellerRegistrationNumber: invoice.SellerRegistrationNumber,
		SellerPostalCode:         invoice.SellerPostalCode, SellerWebsite: invoice.SellerWebsite,
		SellerAddress: invoice.SellerAddress, BuyerName: invoice.BuyerName,
		BuyerNationalID: invoice.BuyerNationalID, BuyerPhone: invoice.BuyerPhone,
		BuyerPostalCode: invoice.BuyerPostalCode, BuyerAddress: invoice.BuyerAddress,
		BankName: invoice.BankName, IBAN: invoice.IBAN, AccountNumber: invoice.AccountNumber,
		AccountHolder: invoice.AccountHolder, ServiceSubtotal: invoice.ServiceSubtotal,
		Tax: invoice.Tax, Charges: invoice.Charges, PayableTotal: invoice.PayableTotal,
		Items: printableItems,
	}}, nil
}

// RevisionDigest returns the SHA-256 digest of the printable invoice data.
// The invoice row ID is intentionally handled by the metadata key separately.
func RevisionDigest(invoice *dto.TransactionInvoiceResponse) (string, error) {
	data, err := printableData(invoice)
	if err != nil {
		return "", err
	}
	encoded, err := json.Marshal(data)
	if err != nil {
		return "", fmt.Errorf("encode printable invoice data: %w", err)
	}
	markup, err := fs.ReadFile(resources, "transaction_invoice_fa.html")
	if err != nil {
		return "", fmt.Errorf("read invoice template: %w", err)
	}
	stylesheet, err := fs.ReadFile(resources, "transaction_invoice.css")
	if err != nil {
		return "", fmt.Errorf("read invoice stylesheet: %w", err)
	}
	hash := sha256.New()
	hash.Write(encoded)
	hash.Write(markup)
	hash.Write(stylesheet)
	digest := hash.Sum(nil)
	return hex.EncodeToString(digest), nil
}

// Files returns the embedded private invoice resources.
func Files() fs.FS {
	return resources
}

// RenderHTML renders an invoice snapshot with only embedded resources. The
// input is copied before sorting so rendering never mutates the saved snapshot.
func RenderHTML(invoice *dto.TransactionInvoiceResponse) ([]byte, error) {
	data, err := printableData(invoice)
	if err != nil {
		return nil, err
	}
	markup, err := fs.ReadFile(resources, "transaction_invoice_fa.html")
	if err != nil {
		return nil, fmt.Errorf("read invoice template: %w", err)
	}
	stylesheet, err := fs.ReadFile(resources, "transaction_invoice.css")
	if err != nil {
		return nil, fmt.Errorf("read invoice stylesheet: %w", err)
	}
	font, err := fs.ReadFile(resources, "invoice_assets/invoice-font.otf")
	if err != nil {
		return nil, fmt.Errorf("read invoice font: %w", err)
	}
	logo, err := fs.ReadFile(resources, "invoice_assets/logo.png")
	if err != nil {
		return nil, fmt.Errorf("read invoice logo: %w", err)
	}
	stamp, err := fs.ReadFile(resources, "invoice_assets/stamp.png")
	if err != nil {
		return nil, fmt.Errorf("read invoice stamp: %w", err)
	}

	css := strings.ReplaceAll(string(stylesheet), "__FONT_DATA_URI__", "data:font/otf;base64,"+base64String(font))
	funcs := template.FuncMap{
		"add":      func(a, b int) int { return a + b },
		"faNumber": persianNumber,
		"hasAny":   hasAnyValue,
		"rial":     rial,
		"value": func(value *string) string {
			if value == nil {
				return ""
			}
			return persianDigits(*value)
		},
		"withMoney": moneyField,
		"withValue": textField,
	}
	tmpl, err := template.New("transaction_invoice_fa.html").Funcs(funcs).Parse(string(markup))
	if err != nil {
		return nil, fmt.Errorf("parse invoice template: %w", err)
	}

	templateData := struct {
		Invoice      printableInvoiceFields
		CSS          template.CSS
		LogoDataURI  template.URL
		StampDataURI template.URL
	}{
		Invoice:      data.Invoice,
		CSS:          template.CSS(css),
		LogoDataURI:  template.URL("data:image/png;base64," + base64String(logo)),
		StampDataURI: template.URL("data:image/png;base64," + base64String(stamp)),
	}
	var output strings.Builder
	if err := tmpl.Execute(&output, templateData); err != nil {
		return nil, fmt.Errorf("execute invoice template: %w", err)
	}
	return []byte(output.String()), nil
}

func base64String(value []byte) string {
	return base64.StdEncoding.EncodeToString(value)
}

func hasAnyValue(values ...any) bool {
	for _, value := range values {
		switch current := value.(type) {
		case *string:
			if current != nil && strings.TrimSpace(*current) != "" {
				return true
			}
		case *int64:
			if current != nil {
				return true
			}
		}
	}
	return false
}

func textField(label string, value *string) template.HTML {
	if value == nil || strings.TrimSpace(*value) == "" {
		return ""
	}
	return template.HTML(`<div class="invoice__field"><dt>` + html.EscapeString(label) + `</dt><dd>` + html.EscapeString(persianDigits(*value)) + `</dd></div>`)
}

func moneyField(label string, value *int64) template.HTML {
	if value == nil {
		return ""
	}
	return template.HTML(`<div class="invoice__total"><dt>` + html.EscapeString(label) + `</dt><dd>` + string(rial(value)) + `</dd></div>`)
}

func rial(value *int64) template.HTML {
	if value == nil {
		return ""
	}
	return template.HTML(html.EscapeString(formatRials(*value)) + ` <span class="invoice__unit">ریال</span>`)
}

func formatRials(tomans int64) string {
	rials := new(big.Int).Mul(big.NewInt(tomans), big.NewInt(10))
	return persianNumber(rials.String())
}

func persianNumber(value any) string {
	var text string
	switch number := value.(type) {
	case int:
		text = strconv.Itoa(number)
	case int64:
		text = strconv.FormatInt(number, 10)
	case uint64:
		text = strconv.FormatUint(number, 10)
	case string:
		text = number
	default:
		text = fmt.Sprint(value)
	}
	negative := strings.HasPrefix(text, "-")
	text = strings.TrimPrefix(text, "-")
	var grouped strings.Builder
	if negative {
		grouped.WriteByte('-')
	}
	for i, r := range text {
		if i > 0 && (len(text)-i)%3 == 0 {
			grouped.WriteByte(',')
		}
		grouped.WriteRune(r)
	}
	return persianDigits(grouped.String())
}

func persianDigits(value string) string {
	return strings.NewReplacer(
		"0", "۰", "1", "۱", "2", "۲", "3", "۳", "4", "۴",
		"5", "۵", "6", "۶", "7", "۷", "8", "۸", "9", "۹",
	).Replace(value)
}
