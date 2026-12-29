package businessflow

import (
	"context"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/repository"
)

func (s *SmartTargetingFlowImpl) ListCampaignTagPerformance(ctx context.Context, req *dto.CampaignTagPerformanceRequest) (*dto.CampaignTagPerformanceResponse, error) {
	offset, err := smartTargetingPageOffset(req.Page, req.PageSize)
	if err != nil {
		return nil, NewBusinessError("INVALID_PAGE", "Invalid pagination", err)
	}
	search := strings.TrimSpace(req.Search)
	if utf8.RuneCountInString(search) > 200 {
		return nil, NewBusinessError("INVALID_SEARCH", "Search is too long", ErrSmartTargetingSearchTooLong)
	}
	for _, v := range []struct {
		value *float64
		max   float64
	}{{req.MinBundlePersonaFitScore, 100}, {req.MinCampaignCTR, 1}, {req.MinCampaignATR, 1}} {
		if v.value != nil && (math.IsNaN(*v.value) || math.IsInf(*v.value, 0) || *v.value < 0 || *v.value > v.max) {
			return nil, NewBusinessError("INVALID_FILTER", "Invalid performance filter", ErrSmartTargetingMinimumInvalid)
		}
	}
	if req.Capacity != nil && *req.Capacity < 0 {
		return nil, NewBusinessError("INVALID_CAPACITY", "Invalid capacity", ErrSmartTargetingSortInvalid)
	}
	campaign, err := s.ownedCampaign(ctx, req.CustomerID, req.CampaignUUID)
	if err != nil {
		return nil, err
	}
	if !campaign.Spec.UsesSmartTargeting() {
		return nil, NewBusinessError("SMART_TARGETING_NOT_ENABLED", "Campaign does not use Smart Targeting", ErrCampaignAudienceTargetingMethodInvalid)
	}
	sortBy := strings.ToLower(strings.TrimSpace(req.SortBy))
	if sortBy == "" {
		sortBy = "tag_id"
	}
	direction := strings.ToLower(strings.TrimSpace(req.SortDirection))
	if direction == "" {
		direction = "asc"
	}
	rows, total, err := s.performanceRepo.ListCampaignTagPerformance(ctx, repository.CampaignTagPerformanceQuery{
		BundleID: *campaign.BundleID, CampaignID: campaign.ID, PhaseType: campaign.Phase,
		Search: search, Capacity: req.Capacity, MinBundlePersonaFitScore: req.MinBundlePersonaFitScore,
		MinCampaignCTR: req.MinCampaignCTR, MinCampaignATR: req.MinCampaignATR, SortBy: sortBy,
		SortDirection: direction, Limit: req.PageSize, Offset: offset,
	})
	if err != nil {
		if err == repository.ErrInvalidCampaignTagPerformanceSort {
			return nil, NewBusinessError("INVALID_SORT", "Invalid sort", ErrSmartTargetingSortInvalid)
		}
		return nil, NewBusinessError("CAMPAIGN_TAG_PERFORMANCE_FAILED", "Failed to load tag performance", err)
	}
	ids, summary, err := s.performanceRepo.SummarizeCampaignSelection(ctx, *campaign.BundleID, campaign.ID)
	if err != nil {
		return nil, NewBusinessError("CAMPAIGN_TAG_PERFORMANCE_FAILED", "Failed to load selection", err)
	}
	items := make([]dto.CampaignTagPerformanceItem, 0, len(rows))
	for _, r := range rows {
		items = append(items,
			dto.CampaignTagPerformanceItem{
				TagID:                   r.TagID,
				TagDisplayTitle:         r.TagDisplayTitle,
				TagCapacity:             r.TagCapacity,
				BundlePersonaFitScore:   r.BundlePersonaFitScore,
				AttributedAudienceCount: r.AttributedAudienceCount,
				SelectedCount:           r.SelectedCount,
				SentCount:               r.SentCount,
				DeliveredCount:          r.DeliveredCount,
				ClickCount:              r.ClickCount,
				CampaignCTR:             r.CampaignCTR,
				CTRUpdatedAt:            r.CTRUpdatedAt,
				ActionCount:             r.ActionCount,
				EligibleDeliveredCount:  r.EligibleDeliveredCount,
				CampaignATR:             r.CampaignATR,
				ATRUpdatedAt:            r.ATRUpdatedAt,
			})
	}
	pages := int(total / int64(req.PageSize))
	if total%int64(req.PageSize) != 0 {
		pages++
	}
	return &dto.CampaignTagPerformanceResponse{
		CampaignUUID:   strings.TrimSpace(req.CampaignUUID),
		BundleID:       *campaign.BundleID,
		Phase:          string(campaign.Phase),
		Items:          items,
		SelectedTagIDs: ids,
		Summary: dto.SmartTargetingSelectionSummary{
			SelectedTagCount:    summary.SelectedTagCount,
			SelectedRawCapacity: summary.SelectedRawCapacity,
		},
		Pagination:             dto.PaginationInfo{Total: total, Page: req.Page, Limit: req.PageSize, TotalPages: pages},
		EffectiveSortBy:        sortBy,
		EffectiveSortDirection: direction,
	}, nil
}
