package handlers

import (
	"context"
	"io"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	businessflow "github.com/amirphl/Yamata-no-Orochi/business_flow"
	"github.com/gofiber/fiber/v3"
)

const downloadMediaUUID = "3f1c9a1e-0b1e-4d3a-9b6e-6f1f5d2c8a77"

type stubMultimediaFlow struct {
	businessflow.MultimediaFlow
	filename    string
	contentType string
	data        []byte
	err         error
}

func (f *stubMultimediaFlow) DownloadMultimedia(_ context.Context, _ uint, _ string) (string, string, []byte, error) {
	return f.filename, f.contentType, f.data, f.err
}

type stubMultimediaAdminFlow struct {
	businessflow.MultimediaAdminFlow
	filename    string
	contentType string
	data        []byte
	err         error
}

func (f *stubMultimediaAdminFlow) DownloadMultimediaByAdmin(_ context.Context, _ string) (string, string, []byte, error) {
	return f.filename, f.contentType, f.data, f.err
}

type stubMultimediaBotFlow struct {
	businessflow.MultimediaBotFlow
	filename    string
	contentType string
	data        []byte
	err         error
}

func (f *stubMultimediaBotFlow) DownloadMultimediaByBot(_ context.Context, _ string) (string, string, []byte, error) {
	return f.filename, f.contentType, f.data, f.err
}

func TestMultimediaDownloadContentDisposition(t *testing.T) {
	const persian = "فاکتور ۱۴۰۳.pdf"
	payload := []byte("%PDF-1.7 multimedia payload")

	tests := []struct {
		name        string
		filename    string
		disposition string
	}{
		{"ascii", "invoice-1403.pdf", "attachment; filename=invoice-1403.pdf"},
		{"spaces", "invoice 1403.pdf", `attachment; filename="invoice 1403.pdf"`},
		{"persian", persian, `attachment; filename="______ ____.pdf"; filename*=utf-8''` + url.PathEscape(persian)},
	}

	endpoints := []struct {
		name string
		path string
		app  func(flow *stubMultimediaFlow, adminFlow *stubMultimediaAdminFlow, botFlow *stubMultimediaBotFlow) *fiber.App
	}{
		{
			name: "customer",
			path: "/media/" + downloadMediaUUID,
			app: func(flow *stubMultimediaFlow, _ *stubMultimediaAdminFlow, _ *stubMultimediaBotFlow) *fiber.App {
				handler := NewMultimediaHandler(flow)
				app := fiber.New()
				app.Get("/media/:uuid", func(c fiber.Ctx) error {
					c.Locals("customer_id", uint(11))
					return handler.Download(c)
				})
				return app
			},
		},
		{
			name: "admin",
			path: "/admin/media/" + downloadMediaUUID,
			app: func(_ *stubMultimediaFlow, adminFlow *stubMultimediaAdminFlow, _ *stubMultimediaBotFlow) *fiber.App {
				handler := NewMultimediaAdminHandler(adminFlow)
				app := fiber.New()
				app.Get("/admin/media/:uuid", handler.Download)
				return app
			},
		},
		{
			name: "bot",
			path: "/bot/media/" + downloadMediaUUID,
			app: func(_ *stubMultimediaFlow, _ *stubMultimediaAdminFlow, botFlow *stubMultimediaBotFlow) *fiber.App {
				handler := NewMultimediaBotHandler(botFlow)
				app := fiber.New()
				app.Get("/bot/media/:uuid", handler.Download)
				return app
			},
		},
	}

	for _, endpoint := range endpoints {
		for _, tc := range tests {
			t.Run(endpoint.name+"/"+tc.name, func(t *testing.T) {
				flow := &stubMultimediaFlow{filename: tc.filename, contentType: "application/pdf", data: payload}
				adminFlow := &stubMultimediaAdminFlow{filename: tc.filename, contentType: "application/pdf", data: payload}
				botFlow := &stubMultimediaBotFlow{filename: tc.filename, contentType: "application/pdf", data: payload}

				resp, err := endpoint.app(flow, adminFlow, botFlow).Test(httptest.NewRequest("GET", endpoint.path, nil))
				if err != nil {
					t.Fatal(err)
				}
				defer resp.Body.Close()

				if resp.StatusCode != 200 {
					t.Fatalf("status = %d, want 200", resp.StatusCode)
				}
				if got := resp.Header.Get("Content-Disposition"); got != tc.disposition {
					t.Fatalf("Content-Disposition = %q, want %q", got, tc.disposition)
				}
				if got := resp.Header.Get("Content-Type"); !strings.Contains(got, "application/pdf") {
					t.Fatalf("Content-Type = %q, want application/pdf", got)
				}
				body, err := io.ReadAll(resp.Body)
				if err != nil {
					t.Fatal(err)
				}
				if string(body) != string(payload) {
					t.Fatalf("body = %q, want %q", body, payload)
				}
			})
		}
	}
}

func TestMultimediaDownloadErrorSkipsContentDisposition(t *testing.T) {
	flow := &stubMultimediaFlow{err: businessflow.NewBusinessError("FORBIDDEN", "access denied", nil)}
	handler := NewMultimediaHandler(flow)
	app := fiber.New()
	app.Get("/media/:uuid", func(c fiber.Ctx) error {
		c.Locals("customer_id", uint(11))
		return handler.Download(c)
	})

	resp, err := app.Test(httptest.NewRequest("GET", "/media/"+downloadMediaUUID, nil))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 403 {
		t.Fatalf("status = %d, want 403", resp.StatusCode)
	}
	if got := resp.Header.Get("Content-Disposition"); got != "" {
		t.Fatalf("Content-Disposition = %q, want empty", got)
	}
}
