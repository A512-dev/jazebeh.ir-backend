package businessflow

import (
	"context"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
)

// ShortLinkVisitFlow resolves a short link and tracks a click
// Returns the target URL to redirect
// Also updates last known user-agent and IP if provided
// Public flow, no authentication required
type ShortLinkVisitFlow interface {
	Visit(ctx context.Context, uid string, userAgent *string, ip *string) (string, error)
}

type ShortLinkVisitFlowImpl struct {
	repo        repository.ShortLinkRepository
	clickBuffer interface {
		Enqueue(*models.ShortLinkClick) bool
	}
}

func NewShortLinkVisitFlow(repo repository.ShortLinkRepository, clickBuffer interface {
	Enqueue(*models.ShortLinkClick) bool
}) ShortLinkVisitFlow {
	return &ShortLinkVisitFlowImpl{repo: repo, clickBuffer: clickBuffer}
}

func (f *ShortLinkVisitFlowImpl) Visit(ctx context.Context, uid string, userAgent *string, ip *string) (string, error) {
	row, err := f.repo.ByUID(ctx, uid)
	if err != nil {
		return "", NewBusinessError("SHORT_LINK_LOOKUP_FAILED", "Failed to lookup short link", err)
	}
	if row == nil {
		return "", ErrShortLinkNotFound
	}

	longLink := row.LongLink
	shortLink := row.ShortLink
	shortLinkCreatedAt := row.CreatedAt
	shortLinkUpdatedAt := row.UpdatedAt
	click := &models.ShortLinkClick{
		ShortLinkID:        row.ID,
		UID:                &row.UID,
		CampaignID:         row.CampaignID,
		ClientID:           row.ClientID,
		ScenarioID:         row.ScenarioID,
		ScenarioName:       row.ScenarioName,
		PhoneNumber:        row.PhoneNumber,
		LongLink:           &longLink,
		ShortLink:          &shortLink,
		IsTest:             row.IsTest,
		ShortLinkCreatedAt: &shortLinkCreatedAt,
		ShortLinkUpdatedAt: &shortLinkUpdatedAt,
		UserAgent:          userAgent,
		IP:                 ip,
		CreatedAt:          time.Now().UTC(),
	}
	if f.clickBuffer != nil {
		f.clickBuffer.Enqueue(click)
	}
	return row.LongLink, nil
}
