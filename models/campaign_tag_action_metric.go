package models

import "time"

// CampaignTagActionMetric is the campaign-scoped, tag-scoped action
// materialization used by the campaign tag performance report. Rows are
// rebuilt for one bundle by the action-file refresh transaction; the report
// never recalculates them.
//
// CampaignATR is a stored generated column and is read-only for GORM. A nil
// value means the metric is unavailable (no eligible deliveries), which is
// distinct from a measured zero.
type CampaignTagActionMetric struct {
	BundleID uint `gorm:"primaryKey" json:"bundle_id"`

	CampaignID uint `gorm:"primaryKey" json:"campaign_id"`

	TagID uint `gorm:"primaryKey" json:"tag_id"`

	ActionCount int64 `gorm:"not null" json:"action_count"`

	EligibleDeliveredCount int64 `gorm:"not null" json:"eligible_delivered_count"`

	CampaignATR *float64 `gorm:"->;column:campaign_atr" json:"campaign_atr"`

	UpdatedAt time.Time `json:"updated_at"`
}

func (CampaignTagActionMetric) TableName() string {
	return "campaign_tag_action_metrics"
}
