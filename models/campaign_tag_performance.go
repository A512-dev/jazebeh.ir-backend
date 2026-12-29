package models

import "time"

// CampaignTagPerformanceRow is one saved tag row in the campaign tag
// performance report. Nullable numeric and timestamp pointers preserve the
// distinction between an unavailable measurement (nil) and a measured zero (0).
type CampaignTagPerformanceRow struct {
	TagID uint `gorm:"column:tag_id"`

	TagDisplayTitle string `gorm:"column:tag_display_title"`

	TagCapacity *int64 `gorm:"column:tag_capacity"`

	BundlePersonaFitScore *float64 `gorm:"column:bundle_persona_fit_score"`

	AttributedAudienceCount int64 `gorm:"column:attributed_audience_count"`

	SelectedCount *int64 `gorm:"column:selected_count"`

	SentCount *int64 `gorm:"column:sent_count"`

	DeliveredCount *int64 `gorm:"column:delivered_count"`

	ClickCount *int64 `gorm:"column:click_count"`

	CampaignCTR *float64 `gorm:"column:campaign_ctr"`

	CTRUpdatedAt *time.Time `gorm:"column:ctr_updated_at"`

	ActionCount *int64 `gorm:"column:action_count"`

	EligibleDeliveredCount *int64 `gorm:"column:eligible_delivered_count"`

	CampaignATR *float64 `gorm:"column:campaign_atr"`

	ATRUpdatedAt *time.Time `gorm:"column:atr_updated_at"`
}
