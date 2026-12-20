package dto

import "time"

// Per-pair outcomes returned by the admin assignment and deassignment batch
// endpoints. They are ordered exactly like the request items.
const (
	LineNumberAssignmentStatusAssigned           = "assigned"
	LineNumberAssignmentStatusAlreadyAssigned    = "already_assigned"
	LineNumberAssignmentStatusDeassigned         = "deassigned"
	LineNumberAssignmentStatusAlreadyDeassigned  = "already_deassigned"
	LineNumberAssignmentStatusCustomerNotFound   = "customer_not_found"
	LineNumberAssignmentStatusLineNumberNotFound = "line_number_not_found"
	LineNumberAssignmentStatusInternalError      = "internal_error"
)

// AdminLineNumberAssignmentPair identifies one customer-to-line pair.
type AdminLineNumberAssignmentPair struct {
	CustomerID   uint `json:"customer_id"    validate:"required,min=1"`
	LineNumberID uint `json:"line_number_id" validate:"required,min=1"`
}

// AdminLineNumberAssignmentRequest is the batch payload for assigning or
// deassigning customer line numbers. Items are processed independently and in
// the submitted order.
type AdminLineNumberAssignmentRequest struct {
	Items []AdminLineNumberAssignmentPair `json:"items" validate:"required,min=1,dive"`
}

// AdminLineNumberAssignmentsListRequest narrows and paginates the assignment
// list. Zero page values fall back to page 1 and page_size 50.
type AdminLineNumberAssignmentsListRequest struct {
	CustomerID   *uint
	LineNumberID *uint
	IsActive     *bool
	Page         int
	PageSize     int
}

// AdminLineNumberAssignmentDTO is one joined customer line-number assignment.
type AdminLineNumberAssignmentDTO struct {
	ID           uint      `json:"id"`
	CustomerID   uint      `json:"customer_id"`
	LineNumberID uint      `json:"line_number_id"`
	LineNumber   string    `json:"line_number"`
	Name         *string   `json:"name,omitempty"`
	Provider     string    `json:"provider"`
	UsageType    string    `json:"usage_type"`
	IsActive     *bool     `json:"is_active"`
	CreatedAt    time.Time `json:"created_at"`
}

// AdminLineNumberAssignmentsResponse is the paginated assignment list payload.
type AdminLineNumberAssignmentsResponse struct {
	Message  string                         `json:"message"`
	Items    []AdminLineNumberAssignmentDTO `json:"items"`
	Page     int                            `json:"page"`
	PageSize int                            `json:"page_size"`
	HasMore  bool                           `json:"has_more"`
}

// AdminLineNumberAssignmentResult reports the outcome of one requested pair.
type AdminLineNumberAssignmentResult struct {
	CustomerID   uint   `json:"customer_id"`
	LineNumberID uint   `json:"line_number_id"`
	Status       string `json:"status"`
}

// AdminLineNumberAssignmentBatchResponse contains one ordered result per
// requested pair.
type AdminLineNumberAssignmentBatchResponse struct {
	Message string                            `json:"message"`
	Results []AdminLineNumberAssignmentResult `json:"results"`
}

// AdminClearLineNumberAssignmentsResponse reports how many assignments were
// removed for a customer. Zero is a successful result when nothing was assigned.
type AdminClearLineNumberAssignmentsResponse struct {
	Message    string `json:"message"`
	CustomerID uint   `json:"customer_id"`
	Removed    int64  `json:"removed_count"`
}
