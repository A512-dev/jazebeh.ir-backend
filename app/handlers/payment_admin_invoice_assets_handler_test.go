package handlers

import (
	"bytes"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"testing"

	invoiceresources "github.com/amirphl/Yamata-no-Orochi/templates"
	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/require"
)

func TestGetInvoiceAsset(t *testing.T) {
	tests := []struct {
		name         string
		asset        string
		resourcePath string
		wantStatus   int
	}{
		{name: "logo", asset: "logo", resourcePath: "invoice_assets/logo.png", wantStatus: http.StatusOK},
		{name: "stamp", asset: "stamp", resourcePath: "invoice_assets/stamp.png", wantStatus: http.StatusOK},
		{name: "unsupported", asset: "font", wantStatus: http.StatusNotFound},
		{name: "path traversal", asset: "%2E%2E%2Flogo", wantStatus: http.StatusNotFound},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			handler := NewPaymentAdminHandler(nil, nil).(*PaymentAdminHandler)
			app := fiber.New()
			app.Get("/invoice-assets/:asset", handler.GetInvoiceAsset)
			response, err := app.Test(httptest.NewRequest(http.MethodGet, "/invoice-assets/"+tc.asset, nil))
			require.NoError(t, err)
			defer response.Body.Close()
			require.Equal(t, tc.wantStatus, response.StatusCode)
			require.Equal(t, "no-store", response.Header.Get("Cache-Control"))
			require.Equal(t, "nosniff", response.Header.Get("X-Content-Type-Options"))
			if tc.wantStatus != http.StatusOK {
				require.NotEqual(t, "image/png", response.Header.Get("Content-Type"))
				return
			}

			want, err := fs.ReadFile(invoiceresources.Files(), tc.resourcePath)
			require.NoError(t, err)
			got, err := io.ReadAll(response.Body)
			require.NoError(t, err)
			require.Equal(t, "image/png", response.Header.Get("Content-Type"))
			require.True(t, bytes.Equal(want, got), "response must match the selected embedded asset")
		})
	}
}
