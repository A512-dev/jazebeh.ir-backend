package services

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/config"
)

func liveBaleAdminNotifierConfig(serverURL string) config.BaleAdminConfig {
	return config.BaleAdminConfig{
		Enabled:  true,
		BotToken: "secret-token",
		ChatID:   "@campaign-alerts",
		BaseURL:  serverURL,
		Timeout:  time.Second,
	}
}

func TestBaleAdminNotifierSendsCorrectRequest(t *testing.T) {
	var gotPath, gotBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()

	n := NewBaleAdminNotifier(liveBaleAdminNotifierConfig(server.URL))
	if err := n.NotifyAdmin(context.Background(), "hello world"); err != nil {
		t.Fatalf("NotifyAdmin() error = %v", err)
	}

	if gotPath != "/botsecret-token/sendMessage" {
		t.Fatalf("request path = %q, want /botsecret-token/sendMessage", gotPath)
	}

	var body map[string]any
	if err := json.Unmarshal([]byte(gotBody), &body); err != nil {
		t.Fatalf("request body is not JSON: %v", err)
	}
	if body["chat_id"] != "@campaign-alerts" {
		t.Fatalf("chat_id = %v, want @campaign-alerts", body["chat_id"])
	}
	if body["text"] != "hello world" {
		t.Fatalf("text = %v, want hello world", body["text"])
	}
	if _, ok := body["parse_mode"]; ok {
		t.Fatal("request must not include parse_mode")
	}
}

func TestBaleAdminNotifierRejectsHTTPFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer server.Close()

	n := NewBaleAdminNotifier(liveBaleAdminNotifierConfig(server.URL))
	if err := n.NotifyAdmin(context.Background(), "hello"); err == nil {
		t.Fatal("NotifyAdmin() error = nil, want HTTP failure error")
	}
}

func TestBaleAdminNotifierRejectsOKFalse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":false,"error_code":400,"description":"chat not found"}`))
	}))
	defer server.Close()

	n := NewBaleAdminNotifier(liveBaleAdminNotifierConfig(server.URL))
	err := n.NotifyAdmin(context.Background(), "hello")
	if err == nil {
		t.Fatal("NotifyAdmin() error = nil, want ok=false error")
	}
	if !strings.Contains(err.Error(), "chat not found") {
		t.Fatalf("NotifyAdmin() error = %v, want Bale description", err)
	}
}

func TestBaleAdminNotifierRejectsMalformedResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`not-json`))
	}))
	defer server.Close()

	n := NewBaleAdminNotifier(liveBaleAdminNotifierConfig(server.URL))
	if err := n.NotifyAdmin(context.Background(), "hello"); err == nil {
		t.Fatal("NotifyAdmin() error = nil, want malformed response error")
	}
}

func TestBaleAdminNotifierCancellationRedactsToken(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()

	n := NewBaleAdminNotifier(liveBaleAdminNotifierConfig(server.URL))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := n.NotifyAdmin(ctx, "hello")
	if err == nil {
		t.Fatal("NotifyAdmin() error = nil, want cancellation error")
	}
	if strings.Contains(err.Error(), "secret-token") {
		t.Fatalf("NotifyAdmin() error leaks token: %v", err)
	}
	if !strings.Contains(err.Error(), "[redacted]") {
		t.Fatalf("NotifyAdmin() error = %v, want redacted token marker", err)
	}
}

func TestBaleAdminNotifierHonorsTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(100 * time.Millisecond)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()

	cfg := liveBaleAdminNotifierConfig(server.URL)
	cfg.Timeout = 10 * time.Millisecond
	n := NewBaleAdminNotifier(cfg)
	if err := n.NotifyAdmin(context.Background(), "hello"); err == nil {
		t.Fatal("NotifyAdmin() error = nil, want timeout error")
	}
}

func TestBaleAdminNotifierValidatesMessage(t *testing.T) {
	mock := NewMockBaleAdminNotifier(config.BaleAdminConfig{Enabled: true})

	if err := mock.NotifyAdmin(context.Background(), ""); err == nil {
		t.Fatal("empty message accepted")
	}

	if err := mock.NotifyAdmin(context.Background(), strings.Repeat("a", 4097)); err == nil {
		t.Fatal("oversized message accepted")
	}

	if err := mock.NotifyAdmin(context.Background(), strings.Repeat("a", 4096)); err != nil {
		t.Fatalf("4096-character message rejected: %v", err)
	}
}

func TestBaleAdminNotifierDisabledReturnsUnavailable(t *testing.T) {
	n := NewBaleAdminNotifier(config.BaleAdminConfig{Enabled: false})
	if n.Available() {
		t.Fatal("disabled notifier must report unavailable")
	}
	err := n.NotifyAdmin(context.Background(), "hello")
	if !errors.Is(err, ErrBaleAdminNotifierUnavailable) {
		t.Fatalf("NotifyAdmin() error = %v, want ErrBaleAdminNotifierUnavailable", err)
	}
}

func TestBaleAdminNotifierMockSendsWithoutNetwork(t *testing.T) {
	mock := NewMockBaleAdminNotifier(config.BaleAdminConfig{Enabled: true, ChatID: "@group"})
	if !mock.Available() {
		t.Fatal("enabled mock notifier must report available")
	}
	if err := mock.NotifyAdmin(context.Background(), "hello"); err != nil {
		t.Fatalf("mock NotifyAdmin() error = %v, want nil", err)
	}
}

func TestBaleAdminNotifierForceLiveUsesDedicatedTransport(t *testing.T) {
	regular := NewBaleAdminNotifier(config.BaleAdminConfig{Enabled: true, Timeout: time.Second})
	if regular.client.Transport != nil {
		t.Fatal("regular notifier must rely on http.DefaultTransport")
	}

	forceLive := NewBaleAdminNotifier(config.BaleAdminConfig{Enabled: true, ForceLive: true, Timeout: time.Second})
	if forceLive.client.Transport == nil {
		t.Fatal("force-live notifier must use a dedicated transport")
	}
}

func TestExternalFactoryBaleAdminNotifier(t *testing.T) {
	cfg := config.BaleAdminConfig{
		Enabled: true, BotToken: "t", ChatID: "@group",
		BaseURL: "https://tapi.bale.ai", Timeout: time.Second,
	}

	if mock := (ExternalFactory{Mock: true}).BaleAdminNotifier(cfg); mock == nil || !mock.mock {
		t.Fatal("mock factory must return a mock notifier")
	}
	if live := (ExternalFactory{Mock: false}).BaleAdminNotifier(cfg); live == nil || live.mock {
		t.Fatal("live factory must return a live notifier")
	}

	forceLive := cfg
	forceLive.ForceLive = true
	if live := (ExternalFactory{Mock: true}).BaleAdminNotifier(forceLive); live == nil || live.mock {
		t.Fatal("mock factory with ForceLive must return a live notifier")
	}
}
