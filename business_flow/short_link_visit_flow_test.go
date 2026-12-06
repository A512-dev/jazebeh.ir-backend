package businessflow

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
	"github.com/amirphl/Yamata-no-Orochi/utils"
)

type visitLinkRepo struct {
	repository.ShortLinkRepository
	link *models.ShortLink
}

func (r visitLinkRepo) ByUID(context.Context, string) (*models.ShortLink, error) { return r.link, nil }

type visitClickRepo struct {
	accepted bool
	click    *models.ShortLinkClick
}

func (r *visitClickRepo) Enqueue(click *models.ShortLinkClick) bool {
	r.click = click
	return r.accepted
}

func TestShortLinkRedirectSurvivesTrackingFailure(t *testing.T) {
	for _, accepted := range []bool{true, false} {
		clicks := &visitClickRepo{accepted: accepted}
		flow := NewShortLinkVisitFlow(visitLinkRepo{link: &models.ShortLink{UID: "abc", LongLink: "https://example.test"}}, clicks)
		url, err := flow.Visit(context.Background(), "abc", nil, nil)
		if err != nil || url != "https://example.test" {
			t.Fatalf("redirect = %q, err = %v", url, err)
		}
		if clicks.click == nil || clicks.click.UID == nil || *clicks.click.UID != "abc" || clicks.click.CreatedAt.IsZero() {
			t.Fatalf("click = %#v", clicks.click)
		}
	}
}

func TestShortLinkClickEnqueueFailureLogsError(t *testing.T) {
	var output bytes.Buffer
	previousWriter := log.Writer()
	previousFlags := log.Flags()
	previousPrefix := log.Prefix()
	log.SetOutput(&output)
	log.SetFlags(0)
	log.SetPrefix("")
	t.Cleanup(func() {
		log.SetOutput(previousWriter)
		log.SetFlags(previousFlags)
		log.SetPrefix(previousPrefix)
	})

	clicks := &visitClickRepo{accepted: false}
	flow := NewShortLinkVisitFlow(visitLinkRepo{link: &models.ShortLink{ID: 7, UID: "abc", LongLink: "https://example.test"}}, clicks)
	ctx := context.WithValue(context.Background(), utils.RequestIDKey, "request-123")
	url, err := flow.Visit(ctx, "abc", nil, nil)
	if err != nil || url != "https://example.test" {
		t.Fatalf("redirect = %q, err = %v", url, err)
	}

	var fields map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(output.Bytes()), &fields); err != nil {
		t.Fatalf("decode log %q: %v", output.Bytes(), err)
	}
	for key, want := range map[string]any{
		"level":         "error",
		"component":     "short_link_redirect",
		"event":         "short_link_click_enqueue_failed",
		"request_id":    "request-123",
		"uid":           "abc",
		"short_link_id": float64(7),
	} {
		if fields[key] != want {
			t.Fatalf("%s = %v, want %v", key, fields[key], want)
		}
	}
}
