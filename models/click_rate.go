package models

import "time"

// ClickRateSchedulerState is the durable singleton cursor for the click-rate
// scheduler. It remembers the last short_link_clicks.id that has been folded
// into campaigns.click_count, so processing can resume in bounded batches
// after a crash, restart, or context deadline.
type ClickRateSchedulerState struct {
	ID               int64     `gorm:"primaryKey" json:"id"`
	LastClickID      int64     `gorm:"not null"   json:"last_click_id"`
	BackfillTargetID int64     `gorm:"not null" json:"backfill_target_id"`
	CreatedAt        time.Time `gorm:"not null"   json:"created_at"`
	UpdatedAt        time.Time `gorm:"not null"   json:"updated_at"`
}

func (ClickRateSchedulerState) TableName() string { return "click_rate_scheduler_state" }
