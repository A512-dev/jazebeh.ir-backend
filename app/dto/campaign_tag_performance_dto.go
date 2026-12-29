package dto

import "time"

type CampaignTagPerformanceRequest struct {
	CustomerID                                               uint
	CampaignUUID                                             string
	Search                                                   string
	Capacity                                                 *int64
	MinBundlePersonaFitScore, MinCampaignCTR, MinCampaignATR *float64
	SortBy, SortDirection                                    string
	Page, PageSize                                           int
}

type CampaignTagPerformanceItem struct {
	TagID                   uint       `json:"tag_id"`
	TagDisplayTitle         string     `json:"tag_display_title"`
	TagCapacity             *int64     `json:"tag_capacity"`
	BundlePersonaFitScore   *float64   `json:"bundle_persona_fit_score"`
	AttributedAudienceCount int64      `json:"attributed_audience_count"`
	SelectedCount           *int64     `json:"selected_count"`
	SentCount               *int64     `json:"sent_count"`
	DeliveredCount          *int64     `json:"delivered_count"`
	ClickCount              *int64     `json:"click_count"`
	CampaignCTR             *float64   `json:"campaign_ctr"`
	CTRUpdatedAt            *time.Time `json:"ctr_updated_at"`
	ActionCount             *int64     `json:"action_count"`
	EligibleDeliveredCount  *int64     `json:"eligible_delivered_count"`
	CampaignATR             *float64   `json:"campaign_atr"`
	ATRUpdatedAt            *time.Time `json:"atr_updated_at"`
}

type CampaignTagPerformanceResponse struct {
	CampaignUUID           string                         `json:"campaign_uuid"`
	BundleID               uint                           `json:"bundle_id"`
	Phase                  string                         `json:"phase"`
	Items                  []CampaignTagPerformanceItem   `json:"items"`
	SelectedTagIDs         []uint                         `json:"selected_tag_ids"`
	Summary                SmartTargetingSelectionSummary `json:"summary"`
	Pagination             PaginationInfo                 `json:"pagination"`
	EffectiveSortBy        string                         `json:"effective_sort_by"`
	EffectiveSortDirection string                         `json:"effective_sort_direction"`
}
