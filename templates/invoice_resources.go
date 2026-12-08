// Package invoiceresources exposes private invoice resources embedded in the
// backend binary. Callers should serve these only through authorized handlers.
package invoiceresources

import (
	"embed"
	"encoding/base64"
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

// Files returns the embedded private invoice resources.
func Files() fs.FS {
	return resources
}

// RenderHTML renders an invoice snapshot with only embedded resources. The
// input is copied before sorting so rendering never mutates the saved snapshot.
func RenderHTML(invoice *dto.TransactionInvoiceResponse) ([]byte, error) {
	if invoice == nil {
		return nil, fmt.Errorf("invoice is required")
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

	snapshot := *invoice
	snapshot.Items = append([]dto.TransactionInvoiceItemResponse(nil), invoice.Items...)
	sort.SliceStable(snapshot.Items, func(i, j int) bool {
		return snapshot.Items[i].Position < snapshot.Items[j].Position
	})
	data := struct {
		Invoice      *dto.TransactionInvoiceResponse
		CSS          template.CSS
		LogoDataURI  template.URL
		StampDataURI template.URL
	}{
		Invoice:      &snapshot,
		CSS:          template.CSS(css),
		LogoDataURI:  template.URL("data:image/png;base64," + base64String(logo)),
		StampDataURI: template.URL("data:image/png;base64," + base64String(stamp)),
	}
	var output strings.Builder
	if err := tmpl.Execute(&output, data); err != nil {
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
	return template.HTML(`<div class="invoice__total"><dt>` + html.EscapeString(label) + `</dt><dd>` + html.EscapeString(formatRials(*value)) + `</dd></div>`)
}

func rial(value *int64) string {
	if value == nil {
		return ""
	}
	return formatRials(*value)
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
