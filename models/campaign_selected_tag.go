package models

import "time"

// CampaignSelectedTag is an immutable snapshot of a tag selected for one
// campaign. Replacing a selection set deletes the old rows and inserts a new
// complete set in one transaction.
type CampaignSelectedTag struct {
	ID                            uint64   `gorm:"primaryKey"                                                                                                                                                                       json:"id"`
	CampaignID                    uint     `gorm:"not null;uniqueIndex:uk_campaign_selected_tags_campaign_tag,priority:1;uniqueIndex:uk_campaign_selected_tags_campaign_order,priority:1;index:idx_campaign_selected_tags_campaign" json:"campaign_id"`
	BundleID                      uint     `gorm:"not null;index:idx_campaign_selected_tags_bundle_tag,priority:1"                                                                                                                  json:"bundle_id"`
	TagID                         uint     `gorm:"not null;uniqueIndex:uk_campaign_selected_tags_campaign_tag,priority:2;index:idx_campaign_selected_tags_bundle_tag,priority:2"                                                    json:"tag_id"`
	SelectionOrder                int      `gorm:"not null;check:campaign_selected_tags_selection_order_nonnegative,selection_order >= 0;uniqueIndex:uk_campaign_selected_tags_campaign_order,priority:2"                           json:"selection_order"`
	BundlePersonaFitScoreSnapshot *float64 `gorm:"type:numeric(5,2)"                                                                                                                                                                json:"bundle_persona_fit_score_snapshot"`
	TagDisplayTitleSnapshot       *string  `gorm:"type:text"                                                                                                                                                                        json:"tag_display_title_snapshot"`
	TagAudienceCountSnapshot      *int64   `gorm:"type:bigint"                                                                                                                                                                      json:"tag_audience_count_snapshot"`
	// CTR snapshots capture the latest materialized metrics at selection time.
	// Nil means "not measured" and must not be replaced with numeric zero.
	TestPhaseAvgCTRSnapshot *float64  `gorm:"type:numeric"                                                                                                                                                                     json:"test_phase_avg_ctr_snapshot"`
	OverallAvgCTRSnapshot   *float64  `gorm:"type:numeric"                                                                                                                                                                     json:"overall_avg_ctr_snapshot"`
	TestPhaseAvgATRSnapshot *float64  `gorm:"type:numeric"                                                                                                                                                                     json:"test_phase_avg_atr_snapshot"`
	OverallAvgATRSnapshot   *float64  `gorm:"type:numeric"                                                                                                                                                                     json:"overall_avg_atr_snapshot"`
	SelectedByCustomerID    uint      `gorm:"not null;index:idx_campaign_selected_tags_selected_by_customer"                                                                                                                   json:"selected_by_customer_id"`
	CreatedAt               time.Time `gorm:"default:(CURRENT_TIMESTAMP AT TIME ZONE 'UTC')"                                                                                                                                   json:"created_at"`
	UpdatedAt               time.Time `gorm:"default:(CURRENT_TIMESTAMP AT TIME ZONE 'UTC')"                                                                                                                                   json:"updated_at"`
}

func (CampaignSelectedTag) TableName() string { return "campaign_selected_tags" }

type SmartTargetingTagRow struct {
	TagID                         uint     `gorm:"column:tag_id"`
	TagName                       string   `gorm:"column:tag_name"`
	TagDisplayTitle               *string  `gorm:"column:tag_display_title"`
	TagAudiencePersona            *string  `gorm:"column:tag_audience_persona"`
	TagAudienceCount              *int64   `gorm:"column:tag_audience_count"`
	BundlePersonaFitScore         *float64 `gorm:"column:bundle_persona_fit_score"`
	EvaluationRunID               *int64   `gorm:"column:evaluation_run_id"`
	FitLevel                      *string  `gorm:"column:fit_level"`
	RelationType                  *string  `gorm:"column:relation_type"`
	Reason                        *string  `gorm:"column:reason"`
	TestPhaseAvgCTR               *float64 `gorm:"column:test_phase_avg_ctr"`
	TotalTestSelectedCount        *int64   `gorm:"column:total_test_selected_count"`
	TotalTestSentCount            *int64   `gorm:"column:total_test_sent_count"`
	TotalTestDeliveredCount       *int64   `gorm:"column:total_test_delivered_count"`
	TotalTestClickCount           *int64   `gorm:"column:total_test_click_count"`
	SelectedCount                 *int64   `gorm:"column:selected_count"`
	SentCount                     *int64   `gorm:"column:sent_count"`
	DeliveredCount                *int64   `gorm:"column:delivered_count"`
	ClickCount                    *int64   `gorm:"column:click_count"`
	TestCampaignCTR               *float64 `gorm:"column:test_campaign_ctr"`
	OverallAvgCTR                 *float64 `gorm:"column:overall_avg_ctr"`
	TestPhaseAvgATR               *float64 `gorm:"column:test_phase_avg_atr"`
	OverallAvgATR                 *float64 `gorm:"column:overall_avg_atr"`
	TotalOverallSelectedCount     *int64   `gorm:"column:total_overall_selected_count"`
	TotalOverallDeliveredCount    *int64   `gorm:"column:total_overall_delivered_count"`
	TotalOverallClickCount        *int64   `gorm:"column:total_overall_click_count"`
	TestActionCount               *int64   `gorm:"column:test_action_count"`
	TestEligibleDeliveredCount    *int64   `gorm:"column:test_eligible_delivered_count"`
	OverallActionCount            *int64   `gorm:"column:overall_action_count"`
	OverallEligibleDeliveredCount *int64   `gorm:"column:overall_eligible_delivered_count"`
	// UsedInBundle is true only when the scheduler has persistently attributed
	// at least one audience to this tag in an operational campaign for the
	// same bundle. It deliberately does not treat an editable selection as use.
	UsedInBundle bool `gorm:"column:used_in_bundle"`
	// Selected reports saved membership in the campaign supplied as the
	// current list context. It is false when the read has no campaign context.
	Selected bool `gorm:"column:selected"`
	// UsedInCampaign derives from the same saved selection membership as
	// Selected. Selection and scheduler attribution are separate facts: a tag
	// can be selected here while AttributedAudienceCount remains zero.
	UsedInCampaign bool `gorm:"column:used_in_campaign"`
	// AttributedAudienceCount counts persisted scheduler attributions for the
	// same campaign, bundle, and tag across Test and Execution records. It is
	// zero without campaign context or when no attribution exists.
	AttributedAudienceCount int64 `gorm:"column:attributed_audience_count"`
}

type CampaignSelectedTagSummary struct {
	SelectedTagCount    int64 `gorm:"column:selected_tag_count"`
	SelectedRawCapacity int64 `gorm:"column:selected_raw_capacity"`
}
