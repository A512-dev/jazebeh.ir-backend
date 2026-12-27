package models

import "time"

// LineNumberRevision stores a snapshot of a line's configuration.
type LineNumberRevision struct {
	ID                           uint `gorm:"primaryKey"`
	LineNumberID                 uint
	Revision                     int
	Name                         *string
	LineNumber                   string
	Provider                     SMSProvider
	UsageType                    LineNumberUsageType
	SmartTargetingColorSelection SmartTargetingColorSelection
	PriceFactor                  float64
	Priority                     *int
	IsActive                     *bool
	CreatedAt                    time.Time
	UpdatedAt                    time.Time
}
