package models

import "time"

// CustomerLineNumberAssignment is a customer-to-line assignment joined with the
// line-number fields admins need when reviewing assignments.
type CustomerLineNumberAssignment struct {
	ID           uint                `gorm:"column:id" json:"id"`
	CustomerID   uint                `gorm:"column:customer_id" json:"customer_id"`
	LineNumberID uint                `gorm:"column:line_number_id" json:"line_number_id"`
	LineNumber   string              `gorm:"column:line_number" json:"line_number"`
	Name         *string             `gorm:"column:name" json:"name,omitempty"`
	Provider     SMSProvider         `gorm:"column:provider" json:"provider"`
	UsageType    LineNumberUsageType `gorm:"column:usage_type" json:"usage_type"`
	IsActive     *bool               `gorm:"column:is_active" json:"is_active"`
	CreatedAt    time.Time           `gorm:"column:created_at" json:"created_at"`
}

// CustomerLineNumberFilter narrows the admin assignment list query.
type CustomerLineNumberFilter struct {
	CustomerID   *uint
	LineNumberID *uint
	IsActive     *bool
}
