package models

import (
	"encoding/json"
	"time"
)

const (
	CampaignMonitorDeliveryRate   = "delivery_rate"
	CampaignMonitorClickIntegrity = "click_integrity"

	CampaignMonitorEvaluationPending            = "pending"
	CampaignMonitorEvaluationSucceeded          = "succeeded"
	CampaignMonitorEvaluationNotificationFailed = "notification_failed"
	CampaignMonitorEvaluationNotifying          = "notifying"
)

// CampaignMonitorCandidate is the provider and click snapshot for one current
// processed campaign. Statistics originate from provider status aggregation.
type CampaignMonitorCandidate struct {
	ProcessedCampaignID uint
	CampaignID          uint
	Platform            string
	ExecutedAt          time.Time
	Statistics          json.RawMessage
	TotalClicks         int64
	AudienceCount       int64
}

// CampaignMonitorEvaluation stores one immutable monitoring decision per
// processed campaign and monitor. Notification state is tracked separately so
// a failed warning never turns into a successful evaluation.
type CampaignMonitorEvaluation struct {
	ID                   uint            `gorm:"primaryKey" json:"id"`
	MonitorType          string          `gorm:"size:32;not null;uniqueIndex:uk_campaign_monitor_evaluation,priority:1" json:"monitor_type"`
	ProcessedCampaignID  uint            `gorm:"not null;uniqueIndex:uk_campaign_monitor_evaluation,priority:2" json:"processed_campaign_id"`
	CampaignID           uint            `gorm:"not null;index" json:"campaign_id"`
	Platform             string          `gorm:"size:32;not null" json:"platform"`
	Status               string          `gorm:"size:32;not null;index" json:"status"`
	TotalSent            int64           `gorm:"not null" json:"total_sent"`
	TotalParts           int64           `gorm:"not null" json:"total_parts"`
	TotalDeliveredParts  int64           `gorm:"not null" json:"total_delivered_parts"`
	DeliveryRate         *float64        `json:"delivery_rate,omitempty"`
	TotalClicks          int64           `gorm:"not null" json:"total_clicks"`
	DiscrepancyCount     int64           `gorm:"not null" json:"discrepancy_count"`
	Details              json.RawMessage `gorm:"type:jsonb;not null;default:'{}'" json:"details"`
	NotificationRequired bool            `gorm:"not null" json:"notification_required"`
	NotificationAttempts int             `gorm:"not null" json:"notification_attempts"`
	NotificationSentAt   *time.Time      `json:"notification_sent_at,omitempty"`
	LastError            *string         `gorm:"type:text" json:"last_error,omitempty"`
	EvaluatedAt          time.Time       `gorm:"not null" json:"evaluated_at"`
	CompletedAt          *time.Time      `json:"completed_at,omitempty"`
	CreatedAt            time.Time       `gorm:"not null" json:"created_at"`
	UpdatedAt            time.Time       `gorm:"not null;index" json:"updated_at"`
}

func (CampaignMonitorEvaluation) TableName() string { return "campaign_monitor_evaluations" }

// CampaignClickIntegrityDiscrepancy preserves every untraceable click without
// placing unbounded diagnostic arrays in the administrator notification.
type CampaignClickIntegrityDiscrepancy struct {
	ID                  uint      `gorm:"primaryKey" json:"id"`
	EvaluationID        uint      `gorm:"not null;uniqueIndex:uk_campaign_click_discrepancy,priority:1;index" json:"evaluation_id"`
	ClickID             uint      `gorm:"not null;uniqueIndex:uk_campaign_click_discrepancy,priority:2" json:"click_id"`
	CampaignID          uint      `gorm:"not null;index" json:"campaign_id"`
	PhoneNumber         string    `gorm:"size:20;not null" json:"phone_number"`
	Reason              string    `gorm:"size:64;not null" json:"reason"`
	SentCount           int64     `gorm:"not null" json:"sent_count"`
	SuccessfulSentCount int64     `gorm:"not null" json:"successful_sent_count"`
	DeliveredParts      int64     `gorm:"not null" json:"delivered_parts"`
	ClickedAt           time.Time `gorm:"not null" json:"clicked_at"`
	CreatedAt           time.Time `gorm:"not null" json:"created_at"`
}

func (CampaignClickIntegrityDiscrepancy) TableName() string {
	return "campaign_click_integrity_discrepancies"
}
