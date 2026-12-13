package models

import "time"

// BlockedAudience identifies an audience profile that cannot be selected for any campaign.
type BlockedAudience struct {
	AudienceID int64     `gorm:"primaryKey;not null" json:"audience_id"`
	CreatedAt  time.Time `gorm:"not null;default:CURRENT_TIMESTAMP" json:"created_at"`
}

func (BlockedAudience) TableName() string {
	return "blocked_audiences"
}
