package handlers

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/app/middleware"
	businessflow "github.com/amirphl/Yamata-no-Orochi/business_flow"
	"github.com/amirphl/Yamata-no-Orochi/utils"
	"github.com/go-playground/validator/v10"
	"github.com/gofiber/fiber/v3"
)

// AdminLineNumberAssignmentHandlerInterface defines the admin customer
// line-number assignment endpoints.
type AdminLineNumberAssignmentHandlerInterface interface {
	List(c fiber.Ctx) error
	Assign(c fiber.Ctx) error
	Deassign(c fiber.Ctx) error
	ClearForCustomer(c fiber.Ctx) error
}

// AdminLineNumberAssignmentHandler implements admin customer line-number
// assignment endpoints.
type AdminLineNumberAssignmentHandler struct {
	flow      businessflow.AdminLineNumberAssignmentFlow
	validator *validator.Validate
}

func NewAdminLineNumberAssignmentHandler(
	flow businessflow.AdminLineNumberAssignmentFlow,
) AdminLineNumberAssignmentHandlerInterface {
	return &AdminLineNumberAssignmentHandler{
		flow:      flow,
		validator: validator.New(),
	}
}

func (h *AdminLineNumberAssignmentHandler) ErrorResponse(
	c fiber.Ctx,
	statusCode int,
	message, errorCode string,
	details any,
) error {
	return errorResponse(c, statusCode, message, errorCode, details)
}

func (h *AdminLineNumberAssignmentHandler) SuccessResponse(
	c fiber.Ctx,
	statusCode int,
	message string,
	data any,
) error {
	return c.Status(statusCode).JSON(dto.APIResponse{Success: true, Message: message, Data: data})
}

// List returns customer line-number assignments with optional filters.
// @Summary Admin List Customer Line Number Assignments
// @Description Returns a paginated list of customer line-number assignments joined with line-number fields.
// @Tags Admin Line Number Assignments
// @Produce json
// @Param customer_id query int false "Filter by customer ID"
// @Param line_number_id query int false "Filter by line number ID"
// @Param is_active query bool false "Filter by line number active status"
// @Param page query int false "Page number (default 1)"
// @Param page_size query int false "Rows per page (default 50, maximum 100)"
// @Success 200 {object} dto.APIResponse{data=dto.AdminLineNumberAssignmentsResponse}
// @Failure 400 {object} dto.APIResponse
// @Failure 401 {object} dto.APIResponse
// @Failure 500 {object} dto.APIResponse
// @Router /api/v1/admin/line-number-assignments [get]
func (h *AdminLineNumberAssignmentHandler) List(c fiber.Ctx) error {
	var req dto.AdminLineNumberAssignmentsListRequest

	customerID, err := parseAdminAssignmentUintQuery(c, "customer_id")
	if err != nil {
		return h.ErrorResponse(c, fiber.StatusBadRequest, err.Error(), "VALIDATION_ERROR", nil)
	}
	req.CustomerID = customerID

	lineNumberID, err := parseAdminAssignmentUintQuery(c, "line_number_id")
	if err != nil {
		return h.ErrorResponse(c, fiber.StatusBadRequest, err.Error(), "VALIDATION_ERROR", nil)
	}
	req.LineNumberID = lineNumberID

	if raw := c.Query("is_active"); raw != "" {
		value, parseErr := strconv.ParseBool(raw)
		if parseErr != nil {
			return h.ErrorResponse(c, fiber.StatusBadRequest, "is_active must be a boolean", "VALIDATION_ERROR", nil)
		}
		req.IsActive = &value
	}
	if raw := c.Query("page"); raw != "" {
		page, parseErr := strconv.Atoi(raw)
		if parseErr != nil || page < 1 {
			return h.ErrorResponse(c, fiber.StatusBadRequest, "page must be at least 1", "VALIDATION_ERROR", nil)
		}
		req.Page = page
	}
	if raw := c.Query("page_size"); raw != "" {
		pageSize, parseErr := strconv.Atoi(raw)
		if parseErr != nil || pageSize < 1 || pageSize > 100 {
			return h.ErrorResponse(c, fiber.StatusBadRequest, "page_size must be between 1 and 100", "VALIDATION_ERROR", nil)
		}
		req.PageSize = pageSize
	}

	ctx, cancel := h.createRequestContextWithTimeout(c, "/api/v1/admin/line-number-assignments", 30*time.Second)
	defer cancel()
	res, err := h.flow.List(ctx, &req)
	if err != nil {
		return h.respondAdminLineNumberAssignmentError(
			c,
			err,
			"Failed to retrieve line number assignments",
			"LINE_NUMBER_ASSIGNMENT_LIST_FAILED",
			nil,
		)
	}
	return h.SuccessResponse(c, fiber.StatusOK, res.Message, res)
}

// Assign assigns customer line numbers in batch.
// @Summary Admin Assign Customer Line Numbers
// @Description Assigns each customer and line-number pair independently while preserving request order. A processed batch returns HTTP 200 with one result per item. Per-pair statuses are assigned, already_assigned, customer_not_found, line_number_not_found, or internal_error.
// @Tags Admin Line Number Assignments
// @Accept json
// @Produce json
// @Param request body dto.AdminLineNumberAssignmentRequest true "Assignment batch payload"
// @Success 200 {object} dto.APIResponse{data=dto.AdminLineNumberAssignmentBatchResponse}
// @Failure 400 {object} dto.APIResponse
// @Failure 401 {object} dto.APIResponse
// @Failure 500 {object} dto.APIResponse
// @Router /api/v1/admin/line-number-assignments [post]
func (h *AdminLineNumberAssignmentHandler) Assign(c fiber.Ctx) error {
	return h.processBatch(
		c,
		"/api/v1/admin/line-number-assignments",
		func(
			ctx context.Context,
			req *dto.AdminLineNumberAssignmentRequest,
		) (*dto.AdminLineNumberAssignmentBatchResponse, error) {
			return h.flow.Assign(ctx, req)
		},
		"LINE_NUMBER_ASSIGNMENT_FAILED",
	)
}

// Deassign removes customer line number assignments in batch.
// @Summary Admin Deassign Customer Line Numbers
// @Description Removes each customer and line-number pair independently while preserving request order. A processed batch returns HTTP 200 with one result per item. Per-pair statuses are deassigned, already_deassigned, customer_not_found, line_number_not_found, or internal_error.
// @Tags Admin Line Number Assignments
// @Accept json
// @Produce json
// @Param request body dto.AdminLineNumberAssignmentRequest true "Deassignment batch payload"
// @Success 200 {object} dto.APIResponse{data=dto.AdminLineNumberAssignmentBatchResponse}
// @Failure 400 {object} dto.APIResponse
// @Failure 401 {object} dto.APIResponse
// @Failure 500 {object} dto.APIResponse
// @Router /api/v1/admin/line-number-assignments [delete]
func (h *AdminLineNumberAssignmentHandler) Deassign(c fiber.Ctx) error {
	return h.processBatch(
		c,
		"/api/v1/admin/line-number-assignments",
		func(
			ctx context.Context,
			req *dto.AdminLineNumberAssignmentRequest,
		) (*dto.AdminLineNumberAssignmentBatchResponse, error) {
			return h.flow.Deassign(ctx, req)
		},
		"LINE_NUMBER_DEASSIGNMENT_FAILED",
	)
}

// ClearForCustomer removes every line-number assignment for one customer.
// @Summary Admin Clear Customer Line Number Assignments
// @Description Removes all line-number assignments owned by the given customer. A customer with no assignments succeeds with removed_count set to zero.
// @Tags Admin Line Number Assignments
// @Param customer_id path int true "Customer ID"
// @Produce json
// @Success 200 {object} dto.APIResponse{data=dto.AdminClearLineNumberAssignmentsResponse}
// @Failure 400 {object} dto.APIResponse
// @Failure 401 {object} dto.APIResponse
// @Failure 404 {object} dto.APIResponse
// @Failure 500 {object} dto.APIResponse
// @Router /api/v1/admin/line-number-assignments/{customer_id} [delete]
func (h *AdminLineNumberAssignmentHandler) ClearForCustomer(c fiber.Ctx) error {
	customerID, err := strconv.ParseUint(c.Params("customer_id"), 10, 64)
	if err != nil || customerID == 0 || customerID > uint64(^uint(0)) {
		return h.ErrorResponse(c, fiber.StatusBadRequest, "Invalid customer_id", "VALIDATION_ERROR", nil)
	}
	ctx, cancel := h.createRequestContextWithTimeout(
		c,
		"/api/v1/admin/line-number-assignments/"+strconv.FormatUint(customerID, 10),
		30*time.Second,
	)
	defer cancel()
	res, err := h.flow.ClearForCustomer(ctx, uint(customerID))
	if err != nil {
		return h.respondAdminLineNumberAssignmentError(
			c,
			err,
			"Failed to clear customer line number assignments",
			"LINE_NUMBER_ASSIGNMENT_CLEAR_FAILED",
			nil,
		)
	}
	return h.SuccessResponse(c, fiber.StatusOK, res.Message, res)
}

func (h *AdminLineNumberAssignmentHandler) processBatch(
	c fiber.Ctx,
	endpoint string,
	run func(
		ctx context.Context,
		req *dto.AdminLineNumberAssignmentRequest,
	) (*dto.AdminLineNumberAssignmentBatchResponse, error),
	defaultCode string,
) error {
	var req dto.AdminLineNumberAssignmentRequest
	if err := c.Bind().Body(&req); err != nil {
		return h.ErrorResponse(c, fiber.StatusBadRequest, "Invalid request body", "VALIDATION_ERROR", nil)
	}
	if err := h.validator.Struct(&req); err != nil {
		return h.ErrorResponse(c, fiber.StatusBadRequest, "Validation error", "VALIDATION_ERROR", err.Error())
	}

	ctx, cancel := h.createRequestContextWithTimeout(c, endpoint, 30*time.Second)
	defer cancel()
	res, err := run(ctx, &req)
	if res != nil {
		return h.SuccessResponse(c, fiber.StatusOK, res.Message, res)
	}
	if err != nil {
		return h.respondAdminLineNumberAssignmentError(
			c, err, "Failed to process line number assignment batch", defaultCode, nil,
		)
	}
	return h.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to process line number assignment batch", defaultCode, nil)
}

func (h *AdminLineNumberAssignmentHandler) respondAdminLineNumberAssignmentError(
	c fiber.Ctx,
	err error,
	defaultMessage string,
	defaultCode string,
	details any,
) error {
	if businessflow.IsCustomerNotFound(err) {
		return h.ErrorResponse(c, fiber.StatusNotFound, "Customer not found", "CUSTOMER_NOT_FOUND", nil)
	}

	var be *businessflow.BusinessError
	if errors.As(err, &be) {
		switch be.Code {
		case "VALIDATION_ERROR":
			return h.ErrorResponse(c, fiber.StatusBadRequest, be.Message, be.Code, details)
		case "CUSTOMER_NOT_FOUND":
			return h.ErrorResponse(c, fiber.StatusNotFound, "Customer not found", be.Code, nil)
		case "LINE_NUMBER_ASSIGNMENT_LIST_FAILED",
			"LINE_NUMBER_ASSIGNMENT_FAILED",
			"LINE_NUMBER_DEASSIGNMENT_FAILED",
			"LINE_NUMBER_ASSIGNMENT_CLEAR_FAILED":
			return errorResponse(c, fiber.StatusInternalServerError, be.Message, be.Code, details, be.Err)
		}
	}

	return h.ErrorResponse(c, fiber.StatusInternalServerError, defaultMessage, defaultCode, details)
}

func parseAdminAssignmentUintQuery(c fiber.Ctx, key string) (*uint, error) {
	raw := c.Query(key)
	if raw == "" {
		return nil, nil
	}
	parsed, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || parsed == 0 || parsed > uint64(^uint(0)) {
		return nil, errors.New(key + " must be a positive integer")
	}
	value := uint(parsed)
	return &value, nil
}

func (h *AdminLineNumberAssignmentHandler) createRequestContextWithTimeout(
	c fiber.Ctx,
	endpoint string,
	timeout time.Duration,
) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	ctx = context.WithValue(ctx, utils.RequestIDKey, c.Get("X-Request-ID"))
	ctx = context.WithValue(ctx, utils.UserAgentKey, c.Get("User-Agent"))
	ctx = context.WithValue(ctx, utils.IPAddressKey, c.IP())
	ctx = context.WithValue(ctx, utils.EndpointKey, endpoint)
	ctx = context.WithValue(ctx, utils.TimeoutKey, timeout)
	ctx = context.WithValue(ctx, utils.CancelFuncKey, cancel)
	if adminID, ok := middleware.GetAdminIDFromContext(c); ok {
		ctx = context.WithValue(ctx, utils.AdminIDKey, adminID)
	}
	return ctx, cancel
}
