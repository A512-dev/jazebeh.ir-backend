package businessflow

import (
	"context"
	"errors"
	"fmt"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
)

const (
	adminLineNumberAssignmentDefaultPageSize = 50
	adminLineNumberAssignmentMaxPageSize     = 100
)

// AdminLineNumberAssignmentFlow exposes admin customer line-number assignment
// use cases. Each batch item is processed independently while preserving the
// request order.
type AdminLineNumberAssignmentFlow interface {
	List(
		ctx context.Context,
		req *dto.AdminLineNumberAssignmentsListRequest,
	) (*dto.AdminLineNumberAssignmentsResponse, error)
	Assign(
		ctx context.Context,
		req *dto.AdminLineNumberAssignmentRequest,
	) (*dto.AdminLineNumberAssignmentBatchResponse, error)
	Deassign(
		ctx context.Context,
		req *dto.AdminLineNumberAssignmentRequest,
	) (*dto.AdminLineNumberAssignmentBatchResponse, error)
	ClearForCustomer(
		ctx context.Context,
		customerID uint,
	) (*dto.AdminClearLineNumberAssignmentsResponse, error)
}

// AdminLineNumberAssignmentFlowImpl implements AdminLineNumberAssignmentFlow.
type AdminLineNumberAssignmentFlowImpl struct {
	assignmentRepo repository.CustomerLineNumberRepository
}

// NewAdminLineNumberAssignmentFlow creates an admin assignment flow.
func NewAdminLineNumberAssignmentFlow(
	assignmentRepo repository.CustomerLineNumberRepository,
) AdminLineNumberAssignmentFlow {
	return &AdminLineNumberAssignmentFlowImpl{assignmentRepo: assignmentRepo}
}

// List returns one page of customer line-number assignments joined with their
// line-number fields.
func (f *AdminLineNumberAssignmentFlowImpl) List(
	ctx context.Context,
	req *dto.AdminLineNumberAssignmentsListRequest,
) (*dto.AdminLineNumberAssignmentsResponse, error) {
	if req == nil {
		req = &dto.AdminLineNumberAssignmentsListRequest{}
	}
	if req.CustomerID != nil && *req.CustomerID == 0 {
		return nil, NewBusinessError("VALIDATION_ERROR", "customer_id must be greater than zero", nil)
	}
	if req.LineNumberID != nil && *req.LineNumberID == 0 {
		return nil, NewBusinessError("VALIDATION_ERROR", "line_number_id must be greater than zero", nil)
	}

	page := req.Page
	if page == 0 {
		page = 1
	}
	pageSize := req.PageSize
	if pageSize == 0 {
		pageSize = adminLineNumberAssignmentDefaultPageSize
	}
	if page < 1 {
		return nil, NewBusinessError("VALIDATION_ERROR", ErrInvalidPage.Error(), ErrInvalidPage)
	}
	if pageSize < 1 || pageSize > adminLineNumberAssignmentMaxPageSize {
		return nil, NewBusinessError("VALIDATION_ERROR", ErrInvalidPageSize.Error(), ErrInvalidPageSize)
	}
	if page-1 > int(^uint(0)>>1)/pageSize {
		return nil, NewBusinessError("VALIDATION_ERROR", "page is too large", ErrInvalidPage)
	}
	offset := (page - 1) * pageSize

	filter := models.CustomerLineNumberFilter{
		CustomerID:   req.CustomerID,
		LineNumberID: req.LineNumberID,
		IsActive:     req.IsActive,
	}
	rows, hasMore, err := f.assignmentRepo.List(ctx, filter, offset, pageSize)
	if err != nil {
		return nil, NewBusinessError(
			"LINE_NUMBER_ASSIGNMENT_LIST_FAILED",
			"Failed to list line number assignments",
			fmt.Errorf("list customer line number assignments: %w", err),
		)
	}

	items := make([]dto.AdminLineNumberAssignmentDTO, 0, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		items = append(items, dto.AdminLineNumberAssignmentDTO{
			ID:           row.ID,
			CustomerID:   row.CustomerID,
			LineNumberID: row.LineNumberID,
			LineNumber:   row.LineNumber,
			Name:         row.Name,
			Provider:     string(row.Provider),
			UsageType:    string(row.UsageType),
			IsActive:     row.IsActive,
			CreatedAt:    row.CreatedAt,
		})
	}

	return &dto.AdminLineNumberAssignmentsResponse{
		Message:  "Line number assignments retrieved successfully",
		Items:    items,
		Page:     page,
		PageSize: pageSize,
		HasMore:  hasMore,
	}, nil
}

// Assign creates each requested assignment independently. Missing records and
// duplicate assignments are reported per item; storage failures are reported as
// internal_error and also propagated as an error for the batch.
func (f *AdminLineNumberAssignmentFlowImpl) Assign(
	ctx context.Context,
	req *dto.AdminLineNumberAssignmentRequest,
) (*dto.AdminLineNumberAssignmentBatchResponse, error) {
	if err := validateAdminLineNumberAssignmentRequest(req); err != nil {
		return nil, err
	}

	resp := &dto.AdminLineNumberAssignmentBatchResponse{
		Message: "Line number assignment batch processed",
		Results: make([]dto.AdminLineNumberAssignmentResult, 0, len(req.Items)),
	}
	var internalErrors []error
	for _, item := range req.Items {
		status, err := f.assignPair(ctx, item)
		if err != nil {
			internalErrors = append(internalErrors, fmt.Errorf(
				"assign customer %d line %d: %w",
				item.CustomerID,
				item.LineNumberID,
				err,
			))
		}
		resp.Results = append(resp.Results, dto.AdminLineNumberAssignmentResult{
			CustomerID:   item.CustomerID,
			LineNumberID: item.LineNumberID,
			Status:       status,
		})
	}
	if len(internalErrors) > 0 {
		return resp, NewBusinessError(
			"LINE_NUMBER_ASSIGNMENT_FAILED",
			"One or more line number assignments failed",
			errors.Join(internalErrors...),
		)
	}
	return resp, nil
}

func (f *AdminLineNumberAssignmentFlowImpl) assignPair(
	ctx context.Context,
	item dto.AdminLineNumberAssignmentPair,
) (string, error) {
	customerExists, err := f.assignmentRepo.CustomerExists(ctx, item.CustomerID)
	if err != nil {
		return dto.LineNumberAssignmentStatusInternalError, fmt.Errorf("check customer existence: %w", err)
	}
	if !customerExists {
		return dto.LineNumberAssignmentStatusCustomerNotFound, nil
	}

	lineNumberExists, err := f.assignmentRepo.LineNumberExists(ctx, item.LineNumberID)
	if err != nil {
		return dto.LineNumberAssignmentStatusInternalError, fmt.Errorf("check line number existence: %w", err)
	}
	if !lineNumberExists {
		return dto.LineNumberAssignmentStatusLineNumberNotFound, nil
	}

	if err := f.assignmentRepo.Create(ctx, item.CustomerID, item.LineNumberID); err != nil {
		if errors.Is(err, repository.ErrCustomerLineNumberAlreadyExists) {
			return dto.LineNumberAssignmentStatusAlreadyAssigned, nil
		}
		return dto.LineNumberAssignmentStatusInternalError, fmt.Errorf("create assignment: %w", err)
	}
	return dto.LineNumberAssignmentStatusAssigned, nil
}

// Deassign removes each requested assignment independently. Removing a pair
// that is not assigned reports already_deassigned rather than an error.
func (f *AdminLineNumberAssignmentFlowImpl) Deassign(
	ctx context.Context,
	req *dto.AdminLineNumberAssignmentRequest,
) (*dto.AdminLineNumberAssignmentBatchResponse, error) {
	if err := validateAdminLineNumberAssignmentRequest(req); err != nil {
		return nil, err
	}

	resp := &dto.AdminLineNumberAssignmentBatchResponse{
		Message: "Line number deassignment batch processed",
		Results: make([]dto.AdminLineNumberAssignmentResult, 0, len(req.Items)),
	}
	var internalErrors []error
	for _, item := range req.Items {
		status, err := f.deassignPair(ctx, item)
		if err != nil {
			internalErrors = append(internalErrors, fmt.Errorf(
				"deassign customer %d line %d: %w",
				item.CustomerID,
				item.LineNumberID,
				err,
			))
		}
		resp.Results = append(resp.Results, dto.AdminLineNumberAssignmentResult{
			CustomerID:   item.CustomerID,
			LineNumberID: item.LineNumberID,
			Status:       status,
		})
	}
	if len(internalErrors) > 0 {
		return resp, NewBusinessError(
			"LINE_NUMBER_DEASSIGNMENT_FAILED",
			"One or more line number deassignments failed",
			errors.Join(internalErrors...),
		)
	}
	return resp, nil
}

func (f *AdminLineNumberAssignmentFlowImpl) deassignPair(
	ctx context.Context,
	item dto.AdminLineNumberAssignmentPair,
) (string, error) {
	customerExists, err := f.assignmentRepo.CustomerExists(ctx, item.CustomerID)
	if err != nil {
		return dto.LineNumberAssignmentStatusInternalError, fmt.Errorf("check customer existence: %w", err)
	}
	if !customerExists {
		return dto.LineNumberAssignmentStatusCustomerNotFound, nil
	}

	lineNumberExists, err := f.assignmentRepo.LineNumberExists(ctx, item.LineNumberID)
	if err != nil {
		return dto.LineNumberAssignmentStatusInternalError, fmt.Errorf("check line number existence: %w", err)
	}
	if !lineNumberExists {
		return dto.LineNumberAssignmentStatusLineNumberNotFound, nil
	}

	removed, err := f.assignmentRepo.Delete(ctx, item.CustomerID, item.LineNumberID)
	if err != nil {
		return dto.LineNumberAssignmentStatusInternalError, fmt.Errorf("delete assignment: %w", err)
	}
	if removed {
		return dto.LineNumberAssignmentStatusDeassigned, nil
	}
	return dto.LineNumberAssignmentStatusAlreadyDeassigned, nil
}

// ClearForCustomer removes every assignment for a customer. A missing customer
// is reported as ErrCustomerNotFound; an existing customer with no assignments
// succeeds with removed set to zero.
func (f *AdminLineNumberAssignmentFlowImpl) ClearForCustomer(
	ctx context.Context,
	customerID uint,
) (*dto.AdminClearLineNumberAssignmentsResponse, error) {
	if customerID == 0 {
		return nil, NewBusinessError("VALIDATION_ERROR", "customer_id must be greater than zero", nil)
	}

	customerExists, err := f.assignmentRepo.CustomerExists(ctx, customerID)
	if err != nil {
		return nil, NewBusinessError(
			"LINE_NUMBER_ASSIGNMENT_CLEAR_FAILED",
			"Failed to clear customer line number assignments",
			fmt.Errorf("check customer %d existence: %w", customerID, err),
		)
	}
	if !customerExists {
		return nil, NewBusinessError("CUSTOMER_NOT_FOUND", "Customer not found", ErrCustomerNotFound)
	}

	removed, err := f.assignmentRepo.DeleteAllForCustomer(ctx, customerID)
	if err != nil {
		return nil, NewBusinessError(
			"LINE_NUMBER_ASSIGNMENT_CLEAR_FAILED",
			"Failed to clear customer line number assignments",
			fmt.Errorf("delete all assignments for customer %d: %w", customerID, err),
		)
	}

	return &dto.AdminClearLineNumberAssignmentsResponse{
		Message:    "Customer line number assignments cleared",
		CustomerID: customerID,
		Removed:    removed,
	}, nil
}

func validateAdminLineNumberAssignmentRequest(req *dto.AdminLineNumberAssignmentRequest) error {
	if req == nil || len(req.Items) == 0 {
		return NewBusinessError("VALIDATION_ERROR", "at least one assignment item is required", nil)
	}
	for i, item := range req.Items {
		if item.CustomerID == 0 || item.LineNumberID == 0 {
			return NewBusinessErrorf(
				"VALIDATION_ERROR",
				"item %d requires positive customer_id and line_number_id",
				nil,
				i+1,
			)
		}
	}
	return nil
}
