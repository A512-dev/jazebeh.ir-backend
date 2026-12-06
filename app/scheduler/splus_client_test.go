package scheduler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/config"
)

func TestHTTPSplusClientSendMessageNormalizesPhoneNumber(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages/send" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "bot-token" {
			t.Fatalf("Authorization = %q, want bot-token", got)
		}

		var payload SplusSendMessageRequest
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if payload.PhoneNumber != "989211852811" {
			t.Errorf("phone_number = %q, want %q", payload.PhoneNumber, "989211852811")
		}
		if payload.Text != "سلام" {
			t.Errorf("text = %q, want سلام", payload.Text)
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"result_code":200,"result_message":"Success","message_id":"message-1"}`))
	}))
	defer srv.Close()

	client := newHTTPSplusClientWithClient(config.SplusConfig{BaseURL: srv.URL}, srv.Client())
	response, err := client.SendMessage(context.Background(), "bot-token", &SplusSendMessageRequest{
		PhoneNumber: "+989211852811",
		Text:        "سلام",
	})
	if err != nil {
		t.Fatalf("SendMessage() error = %v", err)
	}
	if response.ResultCode != 200 || response.MessageID == nil || *response.MessageID != "message-1" {
		t.Fatalf("SendMessage() response = %+v", response)
	}
}
