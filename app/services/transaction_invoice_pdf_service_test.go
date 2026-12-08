package services

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	invoiceresources "github.com/amirphl/Yamata-no-Orochi/templates"
	"github.com/stretchr/testify/require"
)

func TestValidateTransactionInvoicePDF(t *testing.T) {
	tests := []struct {
		name    string
		pdf     []byte
		wantErr bool
	}{
		{name: "valid PDF", pdf: []byte("%PDF-1.7\nbody\n%%EOF\n")},
		{name: "empty", pdf: nil, wantErr: true},
		{name: "missing PDF header", pdf: []byte("not a PDF\n%%EOF\n"), wantErr: true},
		{name: "missing end marker", pdf: []byte("%PDF-1.7\nbody"), wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateTransactionInvoicePDF(test.pdf)
			if test.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestRenderWaitHonorsRequestCancellation(t *testing.T) {
	serviceCtx, cancelService := context.WithCancel(context.Background())
	defer cancelService()
	service := &TransactionInvoicePDFService{
		slots:        make(chan struct{}, transactionInvoicePDFRenderLimit),
		lifecycleCtx: serviceCtx,
		cancel:       cancelService,
	}
	service.slots <- struct{}{}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err := service.Render(ctx, &dto.TransactionInvoiceResponse{})
	require.ErrorIs(t, err, context.DeadlineExceeded)
}

func TestResolveChromiumExecutableRejectsNonExecutableFile(t *testing.T) {
	path := t.TempDir() + "/chromium"
	require.NoError(t, os.WriteFile(path, []byte("not executable"), 0o600))
	_, err := resolveChromiumExecutable(path)
	require.Error(t, err)
}

func TestTransactionInvoicePDFServiceChromiumIntegration(t *testing.T) {
	executable := strings.TrimSpace(os.Getenv("CHROMIUM_EXECUTABLE"))
	if executable == "" {
		for _, candidate := range []string{"chromium", "chromium-browser", "google-chrome"} {
			if found, err := exec.LookPath(candidate); err == nil {
				executable = found
				break
			}
		}
	}
	if executable == "" {
		t.Skip("Chromium is not installed; set CHROMIUM_EXECUTABLE to run the PDF integration test")
	}
	versionCtx, cancelVersion := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelVersion()
	if output, err := exec.CommandContext(versionCtx, executable, "--version").CombinedOutput(); err != nil {
		t.Skipf("Chromium executable at %s is unavailable in this environment: %s", executable, strings.TrimSpace(string(output)))
	}

	service, err := NewTransactionInvoicePDFService(executable)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, service.Close()) })

	invoice := &dto.TransactionInvoiceResponse{
		InvoiceNumber: 1405,
		InvoiceDate:   stringPointer("۱۴۰۵/۰۹/۱۷"),
		SellerName:    stringPointer("فروشنده نمونه"),
		BuyerName:     stringPointer("خریدار نمونه"),
		Items: []dto.TransactionInvoiceItemResponse{{
			Position: 0, Description: stringPointer("شرح فارسی برای آزمون PDF"),
			UnitPrice: int64Pointer(125), LineTotal: int64Pointer(125),
		}},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pdf, err := service.Render(ctx, invoice)
	require.NoError(t, err)
	require.True(t, bytes.HasPrefix(pdf, []byte("%PDF-")))
	require.Contains(t, string(pdf), "%%EOF")

	markup, err := invoiceresources.RenderHTML(invoice)
	require.NoError(t, err)
	require.Contains(t, string(markup), "فاکتور فروش کالا و خدمات")
	require.Contains(t, string(markup), "شرح فارسی برای آزمون PDF")
	require.GreaterOrEqual(t, strings.Count(string(markup), "data:image/png;base64,"), 2)
	require.Contains(t, string(markup), "data:font/otf;base64,")

	if pdftotext, err := exec.LookPath("pdftotext"); err == nil {
		command := exec.CommandContext(ctx, pdftotext, "-", "-")
		command.Stdin = bytes.NewReader(pdf)
		text, commandErr := command.Output()
		require.NoError(t, commandErr)
		extractedText := strings.NewReplacer("\u202a", "", "\u202b", "", "\u202c", "", "\u2066", "", "\u2067", "", "\u2068", "", "\u2069", "").Replace(string(text))
		// PDF text extraction can reorder joined Persian glyphs; assert stable
		// Persian content after removing directional control characters.
		require.Contains(t, extractedText, "فاکتور فروش")
		require.Contains(t, extractedText, "شرح فارسی برای آزمون PDF")
	} else {
		t.Log("pdftotext is not installed; checked the embedded Persian text and real Chromium PDF output")
	}
}

func stringPointer(value string) *string { return &value }
func int64Pointer(value int64) *int64    { return &value }
