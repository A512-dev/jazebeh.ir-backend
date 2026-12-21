// Package models contains domain entities and business models for the authentication system
package models

import (
	"time"

	"github.com/google/uuid"
)

type SMSProvider string

type LineNumberUsageType string

type SmartTargetingColorSelection string

const (
	SmartTargetingColorBlack         SmartTargetingColorSelection = "black"
	SmartTargetingColorWhiteThenPink SmartTargetingColorSelection = "white-then-pink"
)

func IsValidSmartTargetingColorSelection(value SmartTargetingColorSelection) bool {
	return value == SmartTargetingColorBlack || value == SmartTargetingColorWhiteThenPink
}

const (
	SMSProviderPayamSMS   SMSProvider = "payamsms"
	SMSProviderCandoo     SMSProvider = "candoo"
	SMSProviderPersiaFava SMSProvider = "persiafava"
	//TODO: add more providers here as needed
)

func IsValidSMSProvider(provider SMSProvider) bool {
	switch provider {
	case SMSProviderPayamSMS, SMSProviderCandoo, SMSProviderPersiaFava:
		return true
	default:
		return false
	}
}

// Line usage categories exposed to admins and customers.
const (
	LineNumberUsageAdvertising LineNumberUsageType = "advertising"
	LineNumberUsageOwnUsers    LineNumberUsageType = "own_users"
)

func IsValidLineNumberUsageType(value LineNumberUsageType) bool {
	return value == LineNumberUsageAdvertising || value == LineNumberUsageOwnUsers
}

// DefaultLineNumberUsageType returns the usage type applied to new lines and
// used to backfill existing rows: Candoo and PersiaFava lines target the customer's own users,
// every other provider is treated as advertising.
func DefaultLineNumberUsageType(provider SMSProvider) LineNumberUsageType {
	if provider == SMSProviderCandoo || provider == SMSProviderPersiaFava {
		return LineNumberUsageOwnUsers
	}
	return LineNumberUsageAdvertising
}

// LineNumber represents a sender line with pricing factor and optional priority
// Used by campaign and messaging subsystems for cost calculation and selection
// Table: line_numbers
// Unique by LineNumber value
// Indices on uuid, is_active, created_at, priority
// Timestamps default to UTC at DB level
// PriceFactor is a multiplier applied to base price (e.g., 1.1000)
type LineNumber struct {
	ID   uint      `gorm:"primaryKey"                                                                      json:"id"`
	UUID uuid.UUID `gorm:"type:uuid;not null;uniqueIndex:uk_line_numbers_uuid;index:idx_line_numbers_uuid" json:"uuid"`

	Name                         *string                      `gorm:"size:255"                                                                        json:"name,omitempty"`
	LineNumber                   string                       `gorm:"size:20;not null;uniqueIndex:uk_line_numbers_value;index:idx_line_numbers_value" json:"line_number"`
	Provider                     SMSProvider                  `gorm:"size:32;not null;default:'payamsms'"                                             json:"provider"`
	UsageType                    LineNumberUsageType          `gorm:"size:32;not null;default:'advertising'"                                         json:"usage_type"`
	SmartTargetingColorSelection SmartTargetingColorSelection `gorm:"not null;default:'white-then-pink'" json:"smart_targeting_color_selection"`
	PriceFactor                  float64                      `gorm:"type:numeric(10,4);not null"                                                     json:"price_factor"`
	Priority                     *int                         `gorm:"index:idx_line_numbers_priority"                                                 json:"priority,omitempty"`

	IsActive  *bool     `gorm:"default:true;index:idx_line_numbers_is_active"                                    json:"is_active"`
	CreatedAt time.Time `gorm:"default:(CURRENT_TIMESTAMP AT TIME ZONE 'UTC');index:idx_line_numbers_created_at" json:"created_at"`
	UpdatedAt time.Time `gorm:"default:(CURRENT_TIMESTAMP AT TIME ZONE 'UTC')"                                   json:"updated_at"`
}

func (LineNumber) TableName() string {
	return "line_numbers"
}

// LineNumberFilter represents filter criteria for line number queries
type LineNumberFilter struct {
	ID            *uint
	UUID          *uuid.UUID
	Name          *string
	LineNumber    *string
	Provider      *SMSProvider
	IsActive      *bool
	Priority      *int
	CreatedAfter  *time.Time
	CreatedBefore *time.Time
}
