package router

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/app/handlers"
	businessflow "github.com/amirphl/Yamata-no-Orochi/business_flow"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
	"github.com/gofiber/fiber/v3"
	"github.com/valyala/fasthttp"
)

func TestErrorHandlerLogsCompleteRequestTimeoutURL(t *testing.T) {
	var output bytes.Buffer
	restoreLogOutput(t, &output)

	app := fiber.New(fiber.Config{ErrorHandler: errorHandler})
	app.Get("/api/v1/campaigns", func(fiber.Ctx) error {
		return fiber.ErrRequestTimeout
	})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/campaigns?access_token=must-not-log", nil)
	req.Host = "api.example.test"
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("app test: %v", err)
	}
	if resp.StatusCode != fiber.StatusRequestTimeout {
		t.Fatalf("status = %d, want %d", resp.StatusCode, fiber.StatusRequestTimeout)
	}

	fields := decodeLogFields(t, output.Bytes())
	if fields["request_complete"] != true {
		t.Fatalf("request_complete = %v, want true", fields["request_complete"])
	}
	if fields["method"] != http.MethodGet {
		t.Fatalf("method = %v, want %s", fields["method"], http.MethodGet)
	}
	if fields["path"] != "/api/v1/campaigns" {
		t.Fatalf("path = %v", fields["path"])
	}
	if fields["url"] != "http://api.example.test/api/v1/campaigns" {
		t.Fatalf("url = %v", fields["url"])
	}
	if _, exists := fields["query"]; exists {
		t.Fatal("timeout log must not include query values")
	}
}

func TestLogRequestTimeoutMarksIncompleteRequestUnavailable(t *testing.T) {
	var output bytes.Buffer
	restoreLogOutput(t, &output)

	app := fiber.New()
	ctx := app.AcquireCtx(&fasthttp.RequestCtx{})
	t.Cleanup(func() { app.ReleaseCtx(ctx) })

	logRequestTimeout(ctx, fiber.ErrRequestTimeout)

	fields := decodeLogFields(t, output.Bytes())
	if fields["request_complete"] != false {
		t.Fatalf("request_complete = %v, want false", fields["request_complete"])
	}
	for _, key := range []string{"method", "path", "host", "url"} {
		if fields[key] != "<unavailable>" {
			t.Fatalf("%s = %v, want <unavailable>", key, fields[key])
		}
	}
}

func TestFiberUsesForwardedIPOnlyFromTrustedProxy(t *testing.T) {
	app := fiber.New(fiber.Config{
		TrustProxy:         true,
		TrustProxyConfig:   fiber.TrustProxyConfig{Proxies: []string{"172.30.0.30"}},
		ProxyHeader:        "X-Real-IP",
		EnableIPValidation: true,
	})
	requestContext := &fasthttp.RequestCtx{}
	requestContext.SetRemoteAddr(net.Addr(&net.TCPAddr{IP: net.ParseIP("172.30.0.30")}))
	requestContext.Request.Header.Set("X-Real-IP", "66.102.6.101")
	ctx := app.AcquireCtx(requestContext)
	t.Cleanup(func() { app.ReleaseCtx(ctx) })

	if got := ctx.IP(); got != "66.102.6.101" {
		t.Fatalf("trusted proxy client IP = %q, want forwarded IP", got)
	}

	requestContext.SetRemoteAddr(net.Addr(&net.TCPAddr{IP: net.ParseIP("172.30.0.31")}))
	if got := ctx.IP(); got != "172.30.0.31" {
		t.Fatalf("untrusted proxy client IP = %q, want remote peer", got)
	}
}

func restoreLogOutput(t *testing.T, output *bytes.Buffer) {
	t.Helper()
	previousWriter := log.Writer()
	previousFlags := log.Flags()
	previousPrefix := log.Prefix()
	log.SetOutput(output)
	log.SetFlags(0)
	log.SetPrefix("")
	t.Cleanup(func() {
		log.SetOutput(previousWriter)
		log.SetFlags(previousFlags)
		log.SetPrefix(previousPrefix)
	})
}

func decodeLogFields(t *testing.T, output []byte) map[string]any {
	t.Helper()
	var fields map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(output), &fields); err != nil {
		t.Fatalf("decode timeout log %q: %v", output, err)
	}
	return fields
}

type jo1nShortLinkRepository struct {
	repository.ShortLinkRepository
	uid string
}

func (r *jo1nShortLinkRepository) ByUID(_ context.Context, uid string) (*models.ShortLink, error) {
	r.uid = uid
	return &models.ShortLink{
		ID:        7,
		UID:       uid,
		LongLink:  "https://example.com/landing",
		ShortLink: "https://jo1n.ir/" + uid,
	}, nil
}

type jo1nClickBuffer struct {
	clicks []*models.ShortLinkClick
}

func (b *jo1nClickBuffer) Enqueue(click *models.ShortLinkClick) bool {
	b.clicks = append(b.clicks, click)
	return true
}

func TestJo1nShortLinkRoutesRedirectAndTrack(t *testing.T) {
	for _, tc := range []struct {
		path string
		uid  string
	}{
		{path: "/a", uid: "a"},
		{path: "/s/a", uid: "a"},
		{path: "/s/", uid: "s"},
		{path: "/abc1/", uid: "abc1"},
		{path: "/s/abc1/", uid: "abc1"},
		{path: "/tstabc1", uid: "abc1"},
		{path: "/s/tstabc1", uid: "abc1"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			repo := &jo1nShortLinkRepository{}
			clicks := &jo1nClickBuffer{}
			handler := handlers.NewShortLinkHandler(businessflow.NewShortLinkVisitFlow(repo, clicks))
			app := fiber.New()
			registerShortLinkRoutes(app, handler)
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			req.Host = "jo1n.ir"
			req.Header.Set("User-Agent", "Mozilla/5.0 Chrome/120")
			resp, err := app.Test(req)
			if err != nil {
				t.Fatalf("app test: %v", err)
			}
			resp.Body.Close()
			if resp.StatusCode != fiber.StatusFound || resp.Header.Get("Location") != "https://example.com/landing" {
				t.Fatalf("response = %d %v", resp.StatusCode, resp.Header)
			}
			if repo.uid != tc.uid {
				t.Fatalf("lookup UID = %q, want %q", repo.uid, tc.uid)
			}
			if len(clicks.clicks) != 1 || clicks.clicks[0].UID == nil || *clicks.clicks[0].UID != tc.uid {
				t.Fatalf("tracked clicks = %#v, want one click for %q", clicks.clicks, tc.uid)
			}
		})
	}
}

func TestJo1nNginxAcceptsAllLegacyShortLinkShapes(t *testing.T) {
	const pattern = `^/(s/)?[A-Za-z0-9_-]{1,64}/?$`
	content, err := os.ReadFile("../../docker/nginx/sites-available/yamata-beta.conf")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(content, []byte(`location ~ "`+pattern+`"`)) {
		t.Fatal("jo1n.ir Nginx location does not use the complete short-link pattern")
	}
	matcher := regexp.MustCompile(pattern)
	for _, path := range []string{"/a", "/s/a", "/s/", "/abc1/", "/s/abc1/", "/tstabc1", "/s/tstabc1"} {
		if !matcher.MatchString(path) {
			t.Errorf("valid short-link path %q rejected", path)
		}
	}
	for _, path := range []string{"/", "/abc!", "/abc/def", "/abc1//"} {
		if matcher.MatchString(path) {
			t.Errorf("invalid short-link path %q accepted", path)
		}
	}
}
