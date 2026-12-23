package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/amirphl/Yamata-no-Orochi/config"
)

const (
	// maxBaleAdminResponseBytes bounds how much of a Bale response body is
	// read before the remainder is discarded.
	maxBaleAdminResponseBytes = 1 << 20 // 1 MiB

	// maxBaleAdminMessageLength is Bale's documented 4,096-character limit for
	// the sendMessage text field.
	maxBaleAdminMessageLength = 4096
)

// ErrBaleAdminNotifierUnavailable identifies a notifier that is disabled or
// otherwise not configured for delivery. Callers can detect it with errors.Is.
var ErrBaleAdminNotifierUnavailable = errors.New("bale admin notifier is unavailable")

// BaleAdminNotifier delivers best-effort admin alerts to a configured Bale
// group through the Bot API sendMessage endpoint. It performs a single send
// attempt per message and never retries or falls back to another channel.
type BaleAdminNotifier struct {
	enabled  bool
	mock     bool
	baseURL  string
	botToken string
	chatID   string
	client   *http.Client
}

type baleAdminSendMessageRequest struct {
	ChatID string `json:"chat_id"`
	Text   string `json:"text"`
}

type baleAdminSendMessageResponse struct {
	OK          bool   `json:"ok"`
	ErrorCode   int    `json:"error_code"`
	Description string `json:"description"`
}

// NewBaleAdminNotifier constructs a live notifier. The configured timeout
// bounds a single HTTP send; the returned client is reused across sends.
func NewBaleAdminNotifier(cfg config.BaleAdminConfig) *BaleAdminNotifier {
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	client := &http.Client{Timeout: timeout}
	if cfg.ForceLive {
		// In mock mode http.DefaultTransport is replaced with an egress guard.
		// A dedicated transport lets an explicitly force-live notifier reach
		// Bale without weakening the guard for any other service.
		client.Transport = &http.Transport{}
	}
	return &BaleAdminNotifier{
		enabled:  cfg.Enabled,
		baseURL:  strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/"),
		botToken: strings.TrimSpace(cfg.BotToken),
		chatID:   strings.TrimSpace(cfg.ChatID),
		client:   client,
	}
}

// NewMockBaleAdminNotifier constructs a notifier that simulates sends without
// making a network request.
func NewMockBaleAdminNotifier(cfg config.BaleAdminConfig) *BaleAdminNotifier {
	return &BaleAdminNotifier{
		enabled: cfg.Enabled,
		mock:    true,
		chatID:  strings.TrimSpace(cfg.ChatID),
	}
}

// Available reports whether Bale delivery is enabled, including mock delivery.
func (n *BaleAdminNotifier) Available() bool {
	return n != nil && n.enabled
}

// NotifyAdmin sends one best-effort notification and returns nil on success.
func (n *BaleAdminNotifier) NotifyAdmin(ctx context.Context, message string) error {
	if !n.Available() {
		return ErrBaleAdminNotifierUnavailable
	}
	if err := validateBaleAdminMessage(message); err != nil {
		return err
	}
	if n.mock {
		log.Printf("mock provider=bale_admin action=send_simulated")
		return nil
	}
	return n.send(ctx, message)
}

func (n *BaleAdminNotifier) send(ctx context.Context, message string) error {
	payload, err := json.Marshal(baleAdminSendMessageRequest{ChatID: n.chatID, Text: message})
	if err != nil {
		return fmt.Errorf("bale admin notification: marshal request: %w", err)
	}

	endpoint := fmt.Sprintf("%s/bot%s/sendMessage", n.baseURL, n.botToken)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("bale admin notification: create request: %w", redactBaleAdminToken(err, n.botToken))
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := n.client.Do(req)
	if err != nil {
		return fmt.Errorf("bale admin notification: send failed: %w", redactBaleAdminToken(err, n.botToken))
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBaleAdminResponseBytes))
	if err != nil {
		return fmt.Errorf("bale admin notification: read response: %w", err)
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode > 299 {
		return fmt.Errorf("bale admin notification: unexpected HTTP status %d", resp.StatusCode)
	}

	var parsed baleAdminSendMessageResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return fmt.Errorf("bale admin notification: malformed response: %w", err)
	}
	if !parsed.OK {
		if parsed.Description != "" {
			return fmt.Errorf("bale admin notification: Bale rejected the message (code %d): %s", parsed.ErrorCode, parsed.Description)
		}
		return fmt.Errorf("bale admin notification: Bale rejected the message (code %d)", parsed.ErrorCode)
	}
	return nil
}

func validateBaleAdminMessage(message string) error {
	if message == "" {
		return errors.New("bale admin notification: message is empty")
	}
	if utf8.RuneCountInString(message) > maxBaleAdminMessageLength {
		return fmt.Errorf("bale admin notification: message exceeds %d characters", maxBaleAdminMessageLength)
	}
	return nil
}

// redactBaleAdminToken replaces any occurrence of the bot token in an error
// string so HTTP client errors, whose URL contains the token, never leak it.
func redactBaleAdminToken(err error, token string) error {
	if err == nil || token == "" {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), token, "[redacted]"))
}
