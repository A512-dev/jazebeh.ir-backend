package businessflow

import (
	"context"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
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
