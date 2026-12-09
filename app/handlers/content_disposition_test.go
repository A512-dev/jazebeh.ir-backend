package handlers

import (
	"net/url"
	"strings"
	"testing"
)

func TestAttachmentContentDisposition(t *testing.T) {
	const persian = "فاکتور ۱۴۰۳.pdf"

	tests := []struct {
		name     string
		filename string
		want     string
	}{
		{"token", "invoice-1403.pdf", "attachment; filename=invoice-1403.pdf"},
		{"spaces", "invoice 1403.pdf", `attachment; filename="invoice 1403.pdf"`},
		{"parentheses", "scan 2026 (1).pdf", `attachment; filename="scan 2026 (1).pdf"`},
		{"separators", "invoice,1403;v2.pdf", `attachment; filename="invoice,1403;v2.pdf"`},
		{"quote", `a"b.pdf`, `attachment; filename="a\"b.pdf"`},
		{"traversal", "../../etc/passwd.pdf", "attachment; filename=passwd.pdf"},
		{"control characters", "in\r\nvoice.pdf", "attachment; filename=invoice.pdf"},
		{"empty", "", "attachment; filename=download"},
		{"dot", ".", "attachment; filename=download"},
		{"dot dot", "..", "attachment; filename=download"},
		{"persian", persian, `attachment; filename="______ ____.pdf"; filename*=utf-8''` + url.PathEscape(persian)},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := attachmentContentDisposition(tc.filename)
			if got != tc.want {
				t.Fatalf("attachmentContentDisposition(%q) = %q, want %q", tc.filename, got, tc.want)
			}
			if strings.ContainsAny(got, "\r\n") {
				t.Fatalf("header value must not contain CR or LF: %q", got)
			}
		})
	}
}

func TestAttachmentContentDispositionPersianRoundTrip(t *testing.T) {
	const persian = "فاکتور ۱۴۰۳.pdf"

	got := attachmentContentDisposition(persian)
	_, value, ok := strings.Cut(got, "filename*=utf-8''")
	if !ok {
		t.Fatalf("missing RFC 5987 parameter: %q", got)
	}
	decoded, err := url.PathUnescape(value)
	if err != nil {
		t.Fatalf("PathUnescape(%q): %v", value, err)
	}
	if decoded != persian {
		t.Fatalf("decoded filename = %q, want %q", decoded, persian)
	}
}
