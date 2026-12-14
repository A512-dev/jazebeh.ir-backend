package businessflow

import (
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/google/uuid"
)

func TestMultimediaDownloadFilename(t *testing.T) {
	const storedPath = "data/uploads/multimedia/2026-12-09/3f1c9a1e-0b1e-4d3a-9b6e-6f1f5d2c8a77.pdf"
	const storedName = "3f1c9a1e-0b1e-4d3a-9b6e-6f1f5d2c8a77.pdf"
	assetUUID := uuid.MustParse("3f1c9a1e-0b1e-4d3a-9b6e-6f1f5d2c8a77")

	tests := []struct {
		name     string
		original string
		want     string
	}{
		{"plain", "invoice-1403.pdf", "invoice-1403.pdf"},
		{"spaces", "scan 2026 (1).pdf", "scan 2026 (1).pdf"},
		{"uppercase extension", "INVOICE.PDF", "INVOICE.PDF"},
		{"persian", "فاکتور ۱۴۰۳.pdf", "فاکتور ۱۴۰۳.pdf"},
		{"surrounding spaces", "  invoice.pdf  ", "invoice.pdf"},
		{"empty", "", storedName},
		{"blank", "   ", storedName},
		{"dot", ".", storedName},
		{"dot dot", "..", storedName},
		{"posix traversal", "../../etc/passwd.pdf", "passwd.pdf"},
		{"windows traversal", `..\..\windows\system32\evil.pdf`, "evil.pdf"},
		{"windows nested", `invoices\1403\report.pdf`, "report.pdf"},
		{"extension only", ".pdf", assetUUID.String() + ".pdf"},
		{"extension only uppercase", ".PDF", assetUUID.String() + ".pdf"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			asset := &models.MultimediaAsset{UUID: assetUUID, OriginalFilename: tc.original, StoredPath: storedPath}
			if got := multimediaDownloadFilename(asset, storedPath); got != tc.want {
				t.Fatalf("multimediaDownloadFilename(%q) = %q, want %q", tc.original, got, tc.want)
			}
		})
	}

	t.Run("nil asset", func(t *testing.T) {
		if got := multimediaDownloadFilename(nil, storedPath); got != storedName {
			t.Fatalf("multimediaDownloadFilename(nil) = %q, want %q", got, storedName)
		}
	})
}
