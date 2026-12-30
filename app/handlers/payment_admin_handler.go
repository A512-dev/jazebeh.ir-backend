// Package handlers contains HTTP request handlers and presentation layer logic for the API endpoints
package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/app/middleware"
	businessflow "github.com/amirphl/Yamata-no-Orochi/business_flow"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/utils"
	"github.com/go-playground/validator/v10"
	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
)

// PaymentAdminHandlerInterface defines the contract for admin payment handlers.
type PaymentAdminHandlerInterface interface {
	DetachInvoiceFromTransaction(c fiber.Ctx) error
	ChargeWallet(c fiber.Ctx) error
	PreviewWalletChargeImpact(c fiber.Ctx) error
	ListDepositReceipts(c fiber.Ctx) error
	ListTransactions(c fiber.Ctx) error
	GetDepositReceiptFile(c fiber.Ctx) error
	UpdateDepositReceiptStatus(c fiber.Ctx) error
	AddInvoiceToTransaction(c fiber.Ctx) error
	CreateTransactionInvoice(c fiber.Ctx) error
	GetTransactionInvoice(c fiber.Ctx) error
	UpdateTransactionInvoice(c fiber.Ctx) error
	DeleteTransactionInvoice(c fiber.Ctx) error
	GetInvoiceAsset(c fiber.Ctx) error
}

// PaymentAdminHandler handles admin payment HTTP requests.
type PaymentAdminHandler struct {
	paymentAdminFlow       businessflow.PaymentAdminFlow
	transactionInvoiceFlow businessflow.TransactionInvoiceFlow
	validator              *validator.Validate
}

// NewPaymentAdminHandler creates a new admin payment handler.
func NewPaymentAdminHandler(paymentAdminFlow businessflow.PaymentAdminFlow, transactionInvoiceFlow businessflow.TransactionInvoiceFlow) PaymentAdminHandlerInterface {
	paymentValidator := validator.New()
	paymentValidator.RegisterAlias("max_payment_amount", "max="+strconv.FormatUint(utils.MaxPaymentAmountWithTax, 10))
	return &PaymentAdminHandler{
		paymentAdminFlow:       paymentAdminFlow,
		transactionInvoiceFlow: transactionInvoiceFlow,
		validator:              paymentValidator,
	}
}

func (h *PaymentAdminHandler) ErrorResponse(c fiber.Ctx, statusCode int, message, errorCode string, details any) error {
	return errorResponse(c, statusCode, message, errorCode, details)
}

func (h *PaymentAdminHandler) SuccessResponse(c fiber.Ctx, statusCode int, message string, data any) error {
	return c.Status(statusCode).JSON(dto.APIResponse{
		Success: true,
		Message: message,
		Data:    data,
	})
}

// ChargeWallet directly charges a customer's wallet without payment gateway redirect.
// @Summary Charge Wallet By Admin
// @Description Admin endpoint to directly charge a customer wallet (manual card-to-card/offline payment settlement)
// @Tags Payments Admin
// @Accept json
// @Produce json
// @Param request body dto.AdminChargeWalletRequest true "Admin wallet charge payload"
// @Success 200 {object} dto.APIResponse{data=dto.AdminChargeWalletResponse} "Wallet charged successfully by admin"
// @Failure 400 {object} dto.APIResponse "Validation error or invalid request"
// @Failure 401 {object} dto.APIResponse "Unauthorized admin"
// @Failure 404 {object} dto.APIResponse "Customer or wallet not found"
// @Failure 500 {object} dto.APIResponse "Internal server error"
// @Router /api/v1/admin/payments/charge-wallet [post]
func (h *PaymentAdminHandler) ChargeWallet(c fiber.Ctx) error {
	var req dto.AdminChargeWalletRequest
	if err := c.Bind().JSON(&req); err != nil {
		return h.ErrorResponse(c, fiber.StatusBadRequest, "Invalid request body", "INVALID_REQUEST", err.Error())
	}
	req.AdminNote = strings.TrimSpace(req.AdminNote)
	if strings.TrimSpace(req.IdempotencyKey) == "" {
		req.IdempotencyKey = strings.TrimSpace(c.Get("Idempotency-Key"))
	}
	if strings.TrimSpace(req.IdempotencyKey) == "" {
		req.IdempotencyKey = strings.TrimSpace(c.Get("X-Idempotency-Key"))
	}
	if err := h.validator.Struct(&req); err != nil {
		var validationErrors []string
		for _, err := range err.(validator.ValidationErrors) {
			validationErrors = append(validationErrors, getValidationErrorMessage(err))
		}
		return h.ErrorResponse(c, fiber.StatusBadRequest, "Validation failed", "VALIDATION_ERROR", validationErrors)
	}

	adminID, ok := c.Locals("admin_id").(uint)
	if !ok || adminID == 0 {
		return h.ErrorResponse(c, fiber.StatusUnauthorized, "Admin ID not found in context", "MISSING_ADMIN_ID", nil)
	}

	metadata := businessflow.NewClientMetadata(c.IP(), c.Get("User-Agent"))
	metadata.SetRequestID(strings.TrimSpace(c.Get("X-Request-ID")))
	ctx, cancel := h.createRequestContextWithTimeout(c, "/api/v1/admin/payments/charge-wallet", 30*time.Second)
	defer cancel()
	result, err := h.paymentAdminFlow.AdminChargeWallet(
		ctx,
		&req,
		metadata,
		adminID,
	)
	if err != nil {
		if businessErr, ok := err.(*businessflow.BusinessError); ok {
			if businessErr.Code == "IDEMPOTENCY_KEY_REQUIRED" {
				return h.ErrorResponse(c, fiber.StatusBadRequest, "Idempotency key is required", "IDEMPOTENCY_KEY_REQUIRED", nil)
			}
		}
		if businessflow.IsCustomerNotFound(err) {
			return h.ErrorResponse(c, fiber.StatusNotFound, "Customer not found", "CUSTOMER_NOT_FOUND", nil)
		}
		if businessflow.IsAccountInactive(err) {
			return h.ErrorResponse(c, fiber.StatusForbidden, "Customer account is inactive", "ACCOUNT_INACTIVE", nil)
		}
		if businessflow.IsWalletNotFound(err) {
			return h.ErrorResponse(c, fiber.StatusNotFound, "Wallet not found", "WALLET_NOT_FOUND", nil)
		}
		if businessflow.IsReferrerAgencyIDRequired(err) {
			return h.ErrorResponse(c, fiber.StatusBadRequest, "Referrer agency ID is required", "REFERRER_AGENCY_ID_REQUIRED", nil)
		}
		if businessflow.IsAgencyDiscountNotFound(err) {
			return h.ErrorResponse(c, fiber.StatusNotFound, "Agency discount not found", "AGENCY_DISCOUNT_NOT_FOUND", nil)
		}
		if businessflow.IsAmountTooLow(err) {
			return h.ErrorResponse(c, fiber.StatusBadRequest, "Amount is too low", "AMOUNT_TOO_LOW", nil)
		}
		if businessflow.IsAmountNotMultiple(err) {
			return h.ErrorResponse(
				c,
				fiber.StatusBadRequest,
				"Amount must be a multiple of the required increment",
				"AMOUNT_NOT_MULTIPLE",
				nil,
			)
		}
		if businessflow.IsTaxWalletNotFound(err) {
			return h.ErrorResponse(c, fiber.StatusNotFound, "Tax wallet not found", "TAX_WALLET_NOT_FOUND", nil)
		}
		if businessflow.IsSystemWalletNotFound(err) {
			return h.ErrorResponse(c, fiber.StatusNotFound, "System wallet not found", "SYSTEM_WALLET_NOT_FOUND", nil)
		}
		if businessflow.IsBalanceSnapshotNotFound(err) {
			return h.ErrorResponse(c, fiber.StatusNotFound, "Balance snapshot not found", "BALANCE_SNAPSHOT_NOT_FOUND", nil)
		}
		if businessflow.IsTaxWalletBalanceSnapshotNotFound(err) {
			return h.ErrorResponse(
				c,
				fiber.StatusNotFound,
				"Tax wallet balance snapshot not found",
				"TAX_WALLET_BALANCE_SNAPSHOT_NOT_FOUND",
				nil,
			)
		}
		if businessflow.IsSystemWalletBalanceSnapshotNotFound(err) {
			return h.ErrorResponse(
				c,
				fiber.StatusNotFound,
				"System wallet balance snapshot not found",
				"SYSTEM_WALLET_BALANCE_SNAPSHOT_NOT_FOUND",
				nil,
			)
		}

		log.Println("Admin wallet charging failed", err)
		return h.ErrorResponse(
			c,
			fiber.StatusInternalServerError,
			"Wallet charging by admin failed",
			"WALLET_CHARGING_BY_ADMIN_FAILED",
			nil,
		)
	}

	return h.SuccessResponse(c, fiber.StatusOK, "Wallet charged successfully by admin", result)
}

// PreviewWalletChargeImpact calculates the expected balance/share changes for an admin wallet charge.
// @Summary Preview Wallet Charge Impact
// @Description Admin endpoint to preview free balance, credit, and agency share changes before charging a customer wallet
// @Tags Payments Admin
// @Accept json
// @Produce json
// @Param request body dto.AdminPreviewWalletChargeImpactRequest true "Admin wallet charge preview payload"
// @Success 200 {object} dto.APIResponse{data=dto.AdminPreviewWalletChargeImpactResponse} "Wallet charge impact calculated successfully"
// @Failure 400 {object} dto.APIResponse "Validation error or invalid request"
// @Failure 401 {object} dto.APIResponse "Unauthorized admin"
// @Failure 404 {object} dto.APIResponse "Customer or discount not found"
// @Failure 500 {object} dto.APIResponse "Internal server error"
// @Router /api/v1/admin/payments/charge-wallet/preview [post]
func (h *PaymentAdminHandler) PreviewWalletChargeImpact(c fiber.Ctx) error {
	var req dto.AdminPreviewWalletChargeImpactRequest
	if err := c.Bind().JSON(&req); err != nil {
		return h.ErrorResponse(c, fiber.StatusBadRequest, "Invalid request body", "INVALID_REQUEST", err.Error())
	}
	if err := h.validator.Struct(&req); err != nil {
		var validationErrors []string
		for _, err := range err.(validator.ValidationErrors) {
			validationErrors = append(validationErrors, getValidationErrorMessage(err))
		}
		return h.ErrorResponse(c, fiber.StatusBadRequest, "Validation failed", "VALIDATION_ERROR", validationErrors)
	}

	adminID, ok := c.Locals("admin_id").(uint)
	if !ok || adminID == 0 {
		return h.ErrorResponse(c, fiber.StatusUnauthorized, "Admin ID not found in context", "MISSING_ADMIN_ID", nil)
	}

	metadata := businessflow.NewClientMetadata(c.IP(), c.Get("User-Agent"))
	metadata.SetRequestID(strings.TrimSpace(c.Get("X-Request-ID")))
	ctx, cancel := h.createRequestContextWithTimeout(c, "/api/v1/admin/payments/charge-wallet/preview", 30*time.Second)
	defer cancel()

	result, err := h.paymentAdminFlow.AdminPreviewWalletChargeImpact(ctx, &req, metadata, adminID)
	if err != nil {
		if businessflow.IsCustomerNotFound(err) {
			return h.ErrorResponse(c, fiber.StatusNotFound, "Customer not found", "CUSTOMER_NOT_FOUND", nil)
		}
		if businessflow.IsAccountInactive(err) {
			return h.ErrorResponse(c, fiber.StatusForbidden, "Customer account is inactive", "ACCOUNT_INACTIVE", nil)
		}
		if businessflow.IsReferrerAgencyIDRequired(err) {
			return h.ErrorResponse(c, fiber.StatusBadRequest, "Referrer agency ID is required", "REFERRER_AGENCY_ID_REQUIRED", nil)
		}
		if businessflow.IsAgencyDiscountNotFound(err) {
			return h.ErrorResponse(c, fiber.StatusNotFound, "Agency discount not found", "AGENCY_DISCOUNT_NOT_FOUND", nil)
		}
		if businessflow.IsAmountTooLow(err) {
			return h.ErrorResponse(c, fiber.StatusBadRequest, "Amount is too low", "AMOUNT_TOO_LOW", nil)
		}
		if businessflow.IsAmountNotMultiple(err) {
			return h.ErrorResponse(
				c,
				fiber.StatusBadRequest,
				"Amount must be a multiple of the required increment",
				"AMOUNT_NOT_MULTIPLE",
				nil,
			)
		}
		if businessflow.IsAgencyNotFound(err) {
			return h.ErrorResponse(c, fiber.StatusNotFound, "Agency not found", "AGENCY_NOT_FOUND", nil)
		}
		if businessflow.IsAgencyInactive(err) {
			return h.ErrorResponse(c, fiber.StatusForbidden, "Agency account is inactive", "AGENCY_INACTIVE", nil)
		}
		if businessflow.IsShebaNumberInvalid(err) {
			return h.ErrorResponse(c, fiber.StatusBadRequest, "Agency sheba number is invalid", "SHEBA_NUMBER_INVALID", nil)
		}
		if businessflow.IsSystemUserNotFound(err) {
			return h.ErrorResponse(c, fiber.StatusNotFound, "System user not found", "SYSTEM_USER_NOT_FOUND", nil)
		}
		if businessflow.IsSystemUserShebaNumberNotFound(err) {
			return h.ErrorResponse(c, fiber.StatusNotFound, "System user sheba number not found", "SYSTEM_USER_SHEBA_NUMBER_NOT_FOUND", nil)
		}
		if businessflow.IsSystemWalletNotFound(err) {
			return h.ErrorResponse(c, fiber.StatusNotFound, "System wallet not found", "SYSTEM_WALLET_NOT_FOUND", nil)
		}

		log.Println("Admin wallet charge impact preview failed", err)
		return h.ErrorResponse(
			c,
			fiber.StatusInternalServerError,
			"Wallet charge impact preview failed",
			"WALLET_CHARGE_IMPACT_PREVIEW_FAILED",
			nil,
		)
	}

	return h.SuccessResponse(c, fiber.StatusOK, "Wallet charge impact calculated successfully", result)
}

// ListDepositReceipts lists receipts with filters.
// @Summary Admin list deposit receipts
// @Description Lists deposit receipts with optional filters, previews, and note (including an empty note), with page metadata.
// @Tags Payments Admin
// @Produce json
// @Param status query string false "Receipt status (pending|approved|rejected)"
// @Param lang query string false "Language filter (FA or EN)"
// @Param customer_id query int false "Filter by customer ID"
// @Param customer_name query string false "Filter by customer representative/company name"
// @Param page query int false "Page number (default 1, minimum 1)"
// @Param page_size query int false "Page size (default 50, minimum 1)"
// @Param limit query int false "Legacy page size (default 50); use with offset"
// @Param offset query int false "Legacy zero-based offset; use with limit"
// @Param order query string false "Order by clause (default id DESC)"
// @Success 200 {object} dto.APIResponse{data=dto.ListDepositReceiptsResponse} "Receipts retrieved"
// @Failure 400 {object} dto.APIResponse "Invalid query parameter"
// @Failure 401 {object} dto.APIResponse "Unauthorized"
// @Failure 500 {object} dto.APIResponse "Internal server error"
// @Router /api/v1/admin/payments/deposit-receipts [get]
func (h *PaymentAdminHandler) ListDepositReceipts(c fiber.Ctx) error {
	status := c.Query("status")
	lang := c.Query("lang")
	page := 1
	if pageStr := c.Query("page"); pageStr != "" {
		parsed, err := strconv.Atoi(pageStr)
		if err != nil || parsed <= 0 {
			return h.ErrorResponse(c, fiber.StatusBadRequest, "page must be a positive integer", "INVALID_PAGE", nil)
		}
		page = parsed
	}
	pageSize := c.Query("page_size")
	if pageSize == "" {
		pageSize = c.Query("limit", "50")
	}
	limit, err := strconv.Atoi(pageSize)
	if err != nil || limit <= 0 {
		if c.Query("page_size") == "" {
			return h.ErrorResponse(c, fiber.StatusBadRequest, "limit must be a positive integer", "INVALID_LIMIT", nil)
		}
		return h.ErrorResponse(c, fiber.StatusBadRequest, "page_size must be a positive integer", "INVALID_PAGE_SIZE", nil)
	}
	offset := 0
	if c.Query("page") != "" || c.Query("page_size") != "" {
		if c.Query("offset") != "" || c.Query("limit") != "" {
			return h.ErrorResponse(c, fiber.StatusBadRequest, "Use page and page_size or limit and offset, not both", "MIXED_PAGINATION_PARAMETERS", nil)
		}
		if page-1 > int(^uint(0)>>1)/limit {
			return h.ErrorResponse(c, fiber.StatusBadRequest, "page is too large", "INVALID_PAGE", nil)
		}
		offset = (page - 1) * limit
	} else if offsetStr := c.Query("offset"); offsetStr != "" {
		offset, err = strconv.Atoi(offsetStr)
	}
	if err != nil || offset < 0 {
		return h.ErrorResponse(c, fiber.StatusBadRequest, "offset must be a non-negative integer", "INVALID_OFFSET", nil)
	}
	order := c.Query("order", "id DESC")
	var f models.DepositReceiptFilter
	if status != "" {
		s := models.DepositReceiptStatus(status)
		f.Status = &s
	}
	if lang != "" {
		l := strings.ToUpper(lang)
		f.Lang = &l
	}
	if customerStr := c.Query("customer_id"); customerStr != "" {
		cid, err := strconv.ParseUint(customerStr, 10, 64)
		if err != nil {
			return h.ErrorResponse(c, fiber.StatusBadRequest, "customer_id must be a positive integer", "INVALID_CUSTOMER_ID", nil)
		}
		cu := uint(cid)
		f.CustomerID = &cu
	}
	if customerName := strings.TrimSpace(c.Query("customer_name")); customerName != "" {
		f.CustomerName = &customerName
	}
	ctx, cancel := h.createRequestContextWithTimeout(c, "/api/v1/admin/payments/deposit-receipts", 30*time.Second)
	defer cancel()
	resp, err := h.paymentAdminFlow.AdminListDepositReceipts(ctx, f, limit, offset, order)
	if err != nil {
		if businessflow.IsInvalidLanguage(err) {
			return h.ErrorResponse(c, fiber.StatusBadRequest, "Invalid language", "INVALID_LANGUAGE", nil)
		}
		log.Println("Admin list deposit receipts failed", err)
		return h.ErrorResponse(
			c,
			fiber.StatusInternalServerError,
			"Failed to list deposit receipts",
			"ADMIN_LIST_DEPOSIT_RECEIPTS_FAILED",
			nil,
		)
	}
	return h.SuccessResponse(c, fiber.StatusOK, "Deposit receipts retrieved", resp)
}

// ListTransactions returns admin transaction list for customer credit increase operations.
// @Summary Admin list transactions
// @Description Lists filtered transactions where source=payment_callback_increase_customer_free_plus_credit and
// operation=increase_customer_free_plus_credit, including full customer details per transaction.
// @Tags Payments Admin
// @Produce json
// @Param page query int false "Page number (default 1)" minimum(1)
// @Param page_size query int false "Page size (default 20, max 100)" minimum(1) maximum(100)
// @Param start_date query string false "Start date (RFC3339)"
// @Param end_date query string false "End date (RFC3339)"
// @Param customer_id query int false "Optional customer filter"
// @Param customer_name query string false "Optional customer name/company filter"
// @Success 200 {object} dto.APIResponse{data=dto.AdminListTransactionsResponse} "Transactions retrieved"
// @Failure 400 {object} dto.APIResponse "Validation error"
// @Failure 401 {object} dto.APIResponse "Unauthorized"
// @Failure 500 {object} dto.APIResponse "Internal server error"
// @Router /api/v1/admin/payments/transactions [get]
func (h *PaymentAdminHandler) ListTransactions(c fiber.Ctx) error {
	page := uint(1)
	if pageStr := c.Query("page"); pageStr != "" {
		parsed, err := strconv.ParseUint(pageStr, 10, 32)
		if err != nil {
			return h.ErrorResponse(c, fiber.StatusBadRequest, "page must be a positive integer", "INVALID_PAGE", nil)
		}
		page = uint(parsed)
	}

	pageSize := uint(20)
	if pageSizeStr := c.Query("page_size"); pageSizeStr != "" {
		parsed, err := strconv.ParseUint(pageSizeStr, 10, 32)
		if err != nil {
			return h.ErrorResponse(c, fiber.StatusBadRequest, "page_size must be a positive integer", "INVALID_PAGE_SIZE", nil)
		}
		pageSize = uint(parsed)
	}

	var startDate, endDate *time.Time
	if startDateStr := c.Query("start_date"); startDateStr != "" {
		parsed, err := time.Parse(time.RFC3339, startDateStr)
		if err != nil {
			return h.ErrorResponse(c, fiber.StatusBadRequest, "start_date must be RFC3339 format", "INVALID_START_DATE", nil)
		}
		startDate = &parsed
	}
	if endDateStr := c.Query("end_date"); endDateStr != "" {
		parsed, err := time.Parse(time.RFC3339, endDateStr)
		if err != nil {
			return h.ErrorResponse(c, fiber.StatusBadRequest, "end_date must be RFC3339 format", "INVALID_END_DATE", nil)
		}
		endDate = &parsed
	}

	var customerID *uint
	if customerIDStr := c.Query("customer_id"); customerIDStr != "" {
		parsed, err := strconv.ParseUint(customerIDStr, 10, 64)
		if err != nil {
			return h.ErrorResponse(c, fiber.StatusBadRequest, "customer_id must be a positive integer", "INVALID_CUSTOMER_ID", nil)
		}
		cid := uint(parsed)
		customerID = &cid
	}
	var customerName *string
	if v := strings.TrimSpace(c.Query("customer_name")); v != "" {
		customerName = &v
	}

	req := &dto.AdminListTransactionsRequest{
		Page:         page,
		PageSize:     pageSize,
		StartDate:    startDate,
		EndDate:      endDate,
		CustomerID:   customerID,
		CustomerName: customerName,
	}

	metadata := businessflow.NewClientMetadata(c.IP(), c.Get("User-Agent"))
	metadata.SetRequestID(strings.TrimSpace(c.Get("X-Request-ID")))
	ctx, cancel := h.createRequestContextWithTimeout(c, "/api/v1/admin/payments/transactions", 30*time.Second)
	defer cancel()
	res, err := h.paymentAdminFlow.AdminListTransactions(
		ctx,
		req,
		metadata,
	)
	if err != nil {
		switch {
		case businessflow.IsInvalidPage(err):
			return h.ErrorResponse(c, fiber.StatusBadRequest, "Invalid page", "INVALID_PAGE", nil)
		case businessflow.IsInvalidPageSize(err):
			return h.ErrorResponse(c, fiber.StatusBadRequest, "Invalid page size", "INVALID_PAGE_SIZE", nil)
		case businessflow.IsStartDateAfterEndDate(err):
			return h.ErrorResponse(c, fiber.StatusBadRequest, "Start date must be before end date", "START_DATE_AFTER_END_DATE", nil)
		default:
			log.Println("Admin list transactions failed", err)
			return h.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to list transactions", "ADMIN_LIST_TRANSACTIONS_FAILED", nil)
		}
	}
	return h.SuccessResponse(c, fiber.StatusOK, "Transactions retrieved", res)
}

// GetDepositReceiptFile downloads the uploaded file.
// @Summary Admin download deposit receipt file
// @Description Downloads the receipt file by UUID (no ownership check).
// @Tags Payments Admin
// @Produce octet-stream
// @Param uuid path string true "Deposit receipt UUID"
// @Success 200 {file} binary "Receipt file"
// @Failure 404 {object} dto.APIResponse "Receipt not found"
// @Failure 401 {object} dto.APIResponse "Unauthorized"
// @Failure 500 {object} dto.APIResponse "Internal server error"
// @Router /api/v1/admin/payments/deposit-receipts/{uuid}/file [get]
func (h *PaymentAdminHandler) GetDepositReceiptFile(c fiber.Ctx) error {
	uuid := c.Params("uuid")
	ctx, cancel := h.createRequestContextWithTimeout(c, "/api/v1/admin/payments/deposit-receipts/"+uuid+"/file", 30*time.Second)
	defer cancel()
	data, filename, contentType, err := h.paymentAdminFlow.AdminGetDepositReceiptFile(ctx, uuid)
	if err != nil {
		if businessflow.IsDepositReceiptNotFound(err) {
			return h.ErrorResponse(c, fiber.StatusNotFound, "Receipt not found", "RECEIPT_NOT_FOUND", nil)
		}
		log.Println("Admin get receipt file failed", err)
		return h.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to download receipt file", "ADMIN_DOWNLOAD_RECEIPT_FAILED", nil)
	}
	// ext := ""
	// if dot := strings.LastIndex(filename, "."); dot == -1 {
	// 	if guessed := mimeFromContentType(contentType); guessed != "" {
	// 		ext = guessed
	// 	}
	// }
	// finalName := filename
	// if ext != "" && !strings.HasSuffix(strings.ToLower(filename), ext) {
	// 	finalName = filename + ext
	// }
	// // Ensure browser gets a filename with extension
	// c.Attachment(finalName)
	// if contentType != "" {
	// 	c.Type(contentType, "")
	// }
	// return c.Status(fiber.StatusOK).Send(data)
	c.Set("Content-Disposition", "attachment; filename=\""+filename+"\"")
	c.Type(contentType, "")
	return c.Status(fiber.StatusOK).Send(data)
}

// UpdateDepositReceiptStatus approves/rejects a receipt.
// @Summary Admin update deposit receipt status
// @Description Approve or reject a deposit receipt; on approval customer_invoice_uuid is required and is linked in payment metadata.
// @Tags Payments Admin
// @Accept json
// @Produce json
// @Param request body dto.AdminUpdateDepositReceiptStatusRequest true "Status update payload"
// @Success 200 {object} dto.APIResponse{data=dto.SubmitDepositReceiptResponse} "Status updated"
// @Failure 400 {object} dto.APIResponse "Validation error"
// @Failure 401 {object} dto.APIResponse "Unauthorized"
// @Failure 404 {object} dto.APIResponse "Receipt not found"
// @Failure 409 {object} dto.APIResponse "Receipt already finalized"
// @Failure 500 {object} dto.APIResponse "Internal server error"
// @Router /api/v1/admin/payments/deposit-receipts/status [post]
func (h *PaymentAdminHandler) UpdateDepositReceiptStatus(c fiber.Ctx) error {
	var req dto.AdminUpdateDepositReceiptStatusRequest
	if err := c.Bind().JSON(&req); err != nil {
		return h.ErrorResponse(c, fiber.StatusBadRequest, "Invalid request body", "INVALID_REQUEST", err.Error())
	}
	if err := h.validator.Struct(&req); err != nil {
		var validationErrors []string
		for _, err := range err.(validator.ValidationErrors) {
			validationErrors = append(validationErrors, getValidationErrorMessage(err))
		}
		return h.ErrorResponse(c, fiber.StatusBadRequest, "Validation failed", "VALIDATION_ERROR", validationErrors)
	}
	adminID, ok := c.Locals("admin_id").(uint)
	if !ok || adminID == 0 {
		return h.ErrorResponse(c, fiber.StatusUnauthorized, "Admin ID not found in context", "MISSING_ADMIN_ID", nil)
	}
	metadata := businessflow.NewClientMetadata(c.IP(), c.Get("User-Agent"))
	metadata.SetRequestID(strings.TrimSpace(c.Get("X-Request-ID")))

	ctx, cancel := h.createRequestContextWithTimeout(c, "/api/v1/admin/payments/deposit-receipts/status", 30*time.Second)
	defer cancel()
	res, err := h.paymentAdminFlow.AdminUpdateDepositReceiptStatus(
		ctx,
		&req,
		adminID,
		metadata,
	)
	if err != nil {
		switch {
		case businessflow.IsDepositReceiptNotFound(err):
			return h.ErrorResponse(c, fiber.StatusNotFound, "Receipt not found", "RECEIPT_NOT_FOUND", nil)
		case businessflow.IsDepositReceiptAlreadyApproved(err):
			return h.ErrorResponse(c, fiber.StatusConflict, "Receipt already approved", "RECEIPT_ALREADY_APPROVED", nil)
		case businessflow.IsDepositReceiptAlreadyRejected(err):
			return h.ErrorResponse(c, fiber.StatusConflict, "Receipt already rejected", "RECEIPT_ALREADY_REJECTED", nil)
		case businessflow.IsDepositReceiptInvalidStatus(err):
			return h.ErrorResponse(c, fiber.StatusBadRequest, "action must be either approve or reject", "INVALID_RECEIPT_ACTION", nil)
		case businessflow.IsDepositReceiptInvoiceRequired(err):
			return h.ErrorResponse(
				c,
				fiber.StatusBadRequest,
				"customer_invoice_uuid is required when approving a receipt",
				"INVOICE_UUID_REQUIRED",
				nil,
			)
		case businessflow.IsDepositReceiptInvoiceInvalid(err):
			return h.ErrorResponse(c, fiber.StatusBadRequest, "customer_invoice_uuid is invalid", "INVOICE_UUID_INVALID", nil)
		case businessflow.IsDepositReceiptInvoiceDuplicate(err):
			return h.ErrorResponse(
				c,
				fiber.StatusConflict,
				"customer_invoice_uuid is already linked to another payment",
				"INVOICE_UUID_ALREADY_USED",
				nil,
			)
		case businessflow.IsInvalidLanguage(err):
			return h.ErrorResponse(c, fiber.StatusBadRequest, "Invalid language", "INVALID_LANGUAGE", nil)
		default:
			log.Println("Admin update receipt status failed", err)
			return h.ErrorResponse(
				c,
				fiber.StatusInternalServerError,
				"Failed to update receipt status",
				"ADMIN_UPDATE_RECEIPT_FAILED",
				nil,
			)
		}
	}
	return h.SuccessResponse(c, fiber.StatusOK, "Receipt status updated", res)
}

// AddInvoiceToTransaction links invoice_uuid into metadata of a transaction resolved by transaction_id.
// @Summary Admin link invoice to transaction
// @Description Resolves transaction by transaction_uuid and merges customer_invoice_uuid into transaction metadata.
// @Tags Payments Admin
// @Accept json
// @Produce json
// @Param request body dto.AdminAddInvoiceToTransactionRequest true "Invoice linking payload"
// @Success 200 {object} dto.APIResponse{data=dto.AdminAddInvoiceToTransactionResponse} "Invoice linked"
// @Failure 400 {object} dto.APIResponse "Validation error"
// @Failure 401 {object} dto.APIResponse "Unauthorized"
// @Failure 404 {object} dto.APIResponse "Transaction not found"
// @Failure 409 {object} dto.APIResponse "Invoice mismatch with existing metadata"
// @Failure 500 {object} dto.APIResponse "Internal server error"
// @Router /api/v1/admin/payments/transactions/invoice [post]
func (h *PaymentAdminHandler) AddInvoiceToTransaction(c fiber.Ctx) error {
	var req dto.AdminAddInvoiceToTransactionRequest
	if err := c.Bind().JSON(&req); err != nil {
		return h.ErrorResponse(c, fiber.StatusBadRequest, "Invalid request body", "INVALID_REQUEST", err.Error())
	}
	if err := h.validator.Struct(&req); err != nil {
		var validationErrors []string
		for _, err := range err.(validator.ValidationErrors) {
			validationErrors = append(validationErrors, getValidationErrorMessage(err))
		}
		return h.ErrorResponse(c, fiber.StatusBadRequest, "Validation failed", "VALIDATION_ERROR", validationErrors)
	}
	adminID, ok := c.Locals("admin_id").(uint)
	if !ok || adminID == 0 {
		return h.ErrorResponse(c, fiber.StatusUnauthorized, "Admin ID not found in context", "MISSING_ADMIN_ID", nil)
	}

	metadata := businessflow.NewClientMetadata(c.IP(), c.Get("User-Agent"))
	metadata.SetRequestID(strings.TrimSpace(c.Get("X-Request-ID")))
	ctx, cancel := h.createRequestContextWithTimeout(c, "/api/v1/admin/payments/transactions/invoice", 30*time.Second)
	defer cancel()
	res, err := h.paymentAdminFlow.AddInvoiceToTransaction(
		ctx,
		&req,
		adminID,
		metadata,
	)
	if err != nil {
		switch {
		case businessflow.IsTransactionUUIDInvalid(err):
			return h.ErrorResponse(c, fiber.StatusBadRequest, "transaction_uuid is invalid", "TRANSACTION_UUID_INVALID", nil)
		case businessflow.IsTransactionNotFound(err):
			return h.ErrorResponse(c, fiber.StatusNotFound, "Transaction not found", "TRANSACTION_NOT_FOUND", nil)
		case businessflow.IsPaymentRequestNotFound(err):
			return h.ErrorResponse(c, fiber.StatusNotFound, "Payment request not found", "PAYMENT_REQUEST_NOT_FOUND", nil)
		case businessflow.IsInvoiceUUIDRequired(err):
			return h.ErrorResponse(c, fiber.StatusBadRequest, "customer_invoice_uuid is required", "INVOICE_UUID_REQUIRED", nil)
		case businessflow.IsInvoiceUUIDInvalid(err):
			return h.ErrorResponse(c, fiber.StatusBadRequest, "customer_invoice_uuid is invalid", "INVOICE_UUID_INVALID", nil)
		case businessflow.IsInvoiceUUIDMismatch(err):
			return h.ErrorResponse(
				c,
				fiber.StatusConflict,
				"customer_invoice_uuid conflicts with existing transaction metadata",
				"INVOICE_UUID_MISMATCH",
				nil,
			)
		case errors.Is(err, businessflow.ErrTransactionInvoiceAlreadyExists):
			return h.ErrorResponse(c, fiber.StatusConflict, "Transaction already has an active invoice", "TRANSACTION_INVOICE_ALREADY_EXISTS", nil)
		default:
			log.Println("Admin add invoice to transaction failed", err)
			return h.ErrorResponse(
				c,
				fiber.StatusInternalServerError,
				"Failed to add invoice to transaction",
				"ADMIN_ADD_INVOICE_FAILED",
				nil,
			)
		}
	}
	return h.SuccessResponse(c, fiber.StatusOK, "Invoice linked to transaction", res)
}

func (h *PaymentAdminHandler) createRequestContextWithTimeout(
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

// CreateTransactionInvoice creates an editable invoice for a transaction.
// @Summary Create transaction invoice
// @Description Creates an editable invoice for a transaction UUID. Optionally supply a positive invoice_number; if omitted, the server allocates a unique number starting at 1000 or above. Dates use Jalali YYYY-MM-DD; amounts are whole tomans. Line totals and service subtotal are calculated by the server; submitted values are ignored. Line total is editable total minus discount; omitted tax defaults to 10 percent of subtotal. Explicit totals override calculations. An active or external invoice, or an already-used invoice_number, causes a conflict. Returns the saved invoice including its final number.
// @Tags Payments Admin
// @Accept json
// @Produce json
// @Param request body dto.TransactionInvoiceCreateSwagger true "Invoice content"
// @Success 201 {object} dto.APIResponse{data=dto.TransactionInvoiceResponse}
// @Failure 400 {object} dto.APIResponse "Invalid invoice number, date, or content"
// @Failure 404 {object} dto.APIResponse "Transaction not found"
// @Failure 409 {object} dto.APIResponse "Active invoice, external invoice, or invoice number already in use"
// @Router /api/v1/admin/payments/transaction-invoices [post]
func (h *PaymentAdminHandler) CreateTransactionInvoice(c fiber.Ctx) error {
	var req dto.CreateTransactionInvoiceRequest
	if err := c.Bind().JSON(&req); err != nil {
		return h.ErrorResponse(c, fiber.StatusBadRequest, "Invalid request body", "INVALID_REQUEST", err.Error())
	}
	req.TransactionUUID = strings.TrimSpace(req.TransactionUUID)
	if _, err := uuid.Parse(req.TransactionUUID); err != nil {
		return h.ErrorResponse(c, fiber.StatusBadRequest, "transaction_uuid is invalid", "TRANSACTION_UUID_INVALID", nil)
	}
	if err := validateTransactionInvoiceContent(&req.TransactionInvoiceContentRequest); err != nil {
		return h.ErrorResponse(c, fiber.StatusBadRequest, err.Error(), "TRANSACTION_INVOICE_INVALID", nil)
	}
	ctx, cancel := h.createRequestContextWithTimeout(c, "/api/v1/admin/payments/transaction-invoices", 30*time.Second)
	defer cancel()
	invoice, err := h.transactionInvoiceFlow.Create(ctx, &req)
	if err != nil {
		return h.transactionInvoiceError(c, err)
	}
	return h.SuccessResponse(c, fiber.StatusCreated, "Transaction invoice created", invoice)
}

// GetTransactionInvoice returns the active invoice for a transaction.
// @Summary Get transaction invoice
// @Description Returns the active invoice; deleted invoices are hidden. Amounts are in tomans and dates use Jalali YYYY-MM-DD.
// @Tags Payments Admin
// @Produce json
// @Param transaction_uuid path string true "Transaction UUID"
// @Success 200 {object} dto.APIResponse{data=dto.TransactionInvoiceResponse}
// @Failure 404 {object} dto.APIResponse "Transaction or invoice not found"
// @Router /api/v1/admin/payments/transaction-invoices/{transaction_uuid} [get]
func (h *PaymentAdminHandler) GetTransactionInvoice(c fiber.Ctx) error {
	transactionUUID := strings.TrimSpace(c.Params("transaction_uuid"))
	if _, err := uuid.Parse(transactionUUID); err != nil {
		return h.ErrorResponse(c, fiber.StatusBadRequest, "transaction_uuid is invalid", "TRANSACTION_UUID_INVALID", nil)
	}
	ctx, cancel := h.createRequestContextWithTimeout(c, "/api/v1/admin/payments/transaction-invoices/:transaction_uuid", 30*time.Second)
	defer cancel()
	invoice, err := h.transactionInvoiceFlow.GetByTransactionUUID(ctx, transactionUUID)
	if err != nil {
		return h.transactionInvoiceError(c, err)
	}
	return h.SuccessResponse(c, fiber.StatusOK, "Transaction invoice retrieved", invoice)
}

// UpdateTransactionInvoice updates the active invoice content.
// @Summary Update transaction invoice
// @Description Omitted fields are preserved; null clears a field. invoice_date and invoice_number may be changed; invoice_number must be a positive unique number. Changing it preserves the invoice's internal ID and references. An items array replaces existing items in order. Submitted line totals and service subtotal are ignored; line totals and subtotal are recalculated from items, while default tax and payable recalculate when dependencies change unless explicitly supplied. Returns the saved invoice. A duplicate invoice_number returns 409.
// @Tags Payments Admin
// @Accept json
// @Produce json
// @Param transaction_uuid path string true "Transaction UUID"
// @Param request body dto.TransactionInvoiceUpdateSwagger true "Invoice content"
// @Success 200 {object} dto.APIResponse{data=dto.TransactionInvoiceResponse}
// @Failure 400 {object} dto.APIResponse "Invalid invoice number, date, or content"
// @Failure 404 {object} dto.APIResponse "Transaction or invoice not found"
// @Failure 409 {object} dto.APIResponse "Invoice number is already in use"
// @Router /api/v1/admin/payments/transaction-invoices/{transaction_uuid} [put]
func (h *PaymentAdminHandler) UpdateTransactionInvoice(c fiber.Ctx) error {
	transactionUUID := strings.TrimSpace(c.Params("transaction_uuid"))
	if _, err := uuid.Parse(transactionUUID); err != nil {
		return h.ErrorResponse(c, fiber.StatusBadRequest, "transaction_uuid is invalid", "TRANSACTION_UUID_INVALID", nil)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(c.Body(), &fields); err != nil || fields == nil {
		return h.ErrorResponse(c, fiber.StatusBadRequest, "Invalid request body", "INVALID_REQUEST", nil)
	}
	for field := range fields {
		if strings.EqualFold(field, "transaction_id") || strings.EqualFold(field, "transaction_uuid") {
			return h.ErrorResponse(c, fiber.StatusBadRequest, "Transaction association cannot be changed", "TRANSACTION_INVOICE_IMMUTABLE_FIELD", nil)
		}
	}
	var req dto.UpdateTransactionInvoiceRequest
	if err := c.Bind().JSON(&req); err != nil {
		return h.ErrorResponse(c, fiber.StatusBadRequest, "Invalid request body", "INVALID_REQUEST", err.Error())
	}
	if err := validateTransactionInvoiceContent(&req.TransactionInvoiceContentRequest); err != nil {
		return h.ErrorResponse(c, fiber.StatusBadRequest, err.Error(), "TRANSACTION_INVOICE_INVALID", nil)
	}
	ctx, cancel := h.createRequestContextWithTimeout(c, "/api/v1/admin/payments/transaction-invoices/:transaction_uuid", 30*time.Second)
	defer cancel()
	invoice, err := h.transactionInvoiceFlow.Update(ctx, transactionUUID, &req)
	if err != nil {
		return h.transactionInvoiceError(c, err)
	}
	return h.SuccessResponse(c, fiber.StatusOK, "Transaction invoice updated", invoice)
}

// DeleteTransactionInvoice soft-deletes the active invoice.
// @Summary Delete transaction invoice
// @Description Soft-deletes the active invoice, permitting a replacement invoice or external link.
// @Tags Payments Admin
// @Produce json
// @Param transaction_uuid path string true "Transaction UUID"
// @Success 200 {object} dto.APIResponse
// @Failure 404 {object} dto.APIResponse "Transaction or invoice not found"
// @Router /api/v1/admin/payments/transaction-invoices/{transaction_uuid} [delete]
func (h *PaymentAdminHandler) DeleteTransactionInvoice(c fiber.Ctx) error {
	transactionUUID := strings.TrimSpace(c.Params("transaction_uuid"))
	if _, err := uuid.Parse(transactionUUID); err != nil {
		return h.ErrorResponse(c, fiber.StatusBadRequest, "transaction_uuid is invalid", "TRANSACTION_UUID_INVALID", nil)
	}
	ctx, cancel := h.createRequestContextWithTimeout(c, "/api/v1/admin/payments/transaction-invoices/:transaction_uuid", 30*time.Second)
	defer cancel()
	if err := h.transactionInvoiceFlow.SoftDelete(ctx, transactionUUID); err != nil {
		return h.transactionInvoiceError(c, err)
	}
	return h.SuccessResponse(c, fiber.StatusOK, "Transaction invoice deleted", nil)
}

func (h *PaymentAdminHandler) transactionInvoiceError(c fiber.Ctx, err error) error {
	switch {
	case errors.Is(err, businessflow.ErrTransactionNotFound):
		return h.ErrorResponse(c, fiber.StatusNotFound, "Transaction not found", "TRANSACTION_NOT_FOUND", nil)
	case errors.Is(err, businessflow.ErrTransactionInvoiceNotFound):
		return h.ErrorResponse(c, fiber.StatusNotFound, "Transaction invoice not found", "TRANSACTION_INVOICE_NOT_FOUND", nil)
	case errors.Is(err, businessflow.ErrTransactionInvoiceAlreadyExists), errors.Is(err, businessflow.ErrTransactionExternalInvoiceExists):
		return h.ErrorResponse(c, fiber.StatusConflict, "Transaction already has an invoice", "TRANSACTION_INVOICE_CONFLICT", nil)
	case errors.Is(err, businessflow.ErrTransactionInvoiceAmountOverflow):
		return h.ErrorResponse(c, fiber.StatusBadRequest, "Invoice amount is out of range", "TRANSACTION_INVOICE_INVALID", nil)
	case errors.Is(err, businessflow.ErrTransactionInvoiceNumberInvalid):
		return h.ErrorResponse(c, fiber.StatusBadRequest, "Invoice number must be a positive 64-bit integer", "TRANSACTION_INVOICE_INVALID", nil)
	case errors.Is(err, businessflow.ErrTransactionInvoiceNumberConflict):
		return h.ErrorResponse(c, fiber.StatusConflict, "Invoice number is already in use", "TRANSACTION_INVOICE_NUMBER_CONFLICT", nil)
	default:
		log.Println("Transaction invoice operation failed", err)
		return h.ErrorResponse(c, fiber.StatusInternalServerError, "Transaction invoice operation failed", "TRANSACTION_INVOICE_FAILED", nil)
	}
}

var transactionInvoiceDecimal = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)$`)
var transactionInvoiceDate = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)

func validateTransactionInvoiceContent(content *dto.TransactionInvoiceContentRequest) error {
	if content.InvoiceNumber.Set && (content.InvoiceNumber.Value == nil || *content.InvoiceNumber.Value == 0 || *content.InvoiceNumber.Value > math.MaxInt64) {
		return businessflow.ErrTransactionInvoiceNumberInvalid
	}
	if content.InvoiceDate.Value != nil && !transactionInvoiceDate.MatchString(*content.InvoiceDate.Value) {
		return errors.New("invoice_date must use YYYY-MM-DD format")
	}
	if content.Items.Value != nil {
		for _, item := range *content.Items.Value {
			if item.Quantity.Value != nil && !transactionInvoiceDecimal.MatchString(*item.Quantity.Value) {
				return errors.New("item quantity must be a decimal string")
			}
		}
	}
	return nil
}

// DetachInvoiceFromTransaction removes the uploaded invoice association.
// @Summary Detach uploaded invoice from transaction
// @Tags Payments Admin
// @Produce json
// @Param transaction_uuid path string true "Transaction UUID"
// @Success 200 {object} dto.APIResponse{data=dto.AdminDetachInvoiceResponse}
// @Failure 400 {object} dto.APIResponse
// @Failure 401 {object} dto.APIResponse
// @Failure 403 {object} dto.APIResponse
// @Failure 404 {object} dto.APIResponse
// @Failure 409 {object} dto.APIResponse
// @Failure 500 {object} dto.APIResponse
// @Router /api/v1/admin/payments/transactions/{transaction_uuid}/invoice [delete]
func (h *PaymentAdminHandler) DetachInvoiceFromTransaction(c fiber.Ctx) error {
	transactionID, err := uuid.Parse(c.Params("transaction_uuid"))
	if err != nil || transactionID == uuid.Nil {
		return h.ErrorResponse(c, fiber.StatusBadRequest, "transaction_uuid is invalid", "TRANSACTION_UUID_INVALID", nil)
	}
	adminID, ok := c.Locals("admin_id").(uint)
	if !ok || adminID == 0 {
		return h.ErrorResponse(c, fiber.StatusUnauthorized, "Admin ID not found in context", "MISSING_ADMIN_ID", nil)
	}
	metadata := businessflow.NewClientMetadata(c.IP(), c.Get("User-Agent"))
	metadata.SetRequestID(strings.TrimSpace(c.Get("X-Request-ID")))
	ctx, cancel := h.createRequestContextWithTimeout(c, "/api/v1/admin/payments/transactions/:transaction_uuid/invoice", 30*time.Second)
	defer cancel()
	result, err := h.paymentAdminFlow.DetachInvoiceFromTransaction(ctx, transactionID, adminID, metadata)
	if err != nil {
		switch {
		case errors.Is(err, businessflow.ErrTransactionNotFound):
			return h.ErrorResponse(c, fiber.StatusNotFound, "Transaction not found", "TRANSACTION_NOT_FOUND", nil)
		case errors.Is(err, businessflow.ErrTransactionInvoiceAlreadyExists):
			return h.ErrorResponse(c, fiber.StatusConflict, "Transaction already has an active invoice", "TRANSACTION_INVOICE_ALREADY_EXISTS", nil)
		case errors.Is(err, businessflow.ErrTransactionInvoiceAssociationInvalid):
			return h.ErrorResponse(c, fiber.StatusConflict, "Stored invoice association is invalid", "TRANSACTION_INVOICE_ASSOCIATION_INVALID", nil)
		default:
			log.Println("Admin detach invoice failed", err)
			return h.ErrorResponse(c, fiber.StatusInternalServerError, "Failed to detach invoice", "ADMIN_DETACH_INVOICE_FAILED", nil)
		}
	}
	message := "Transaction has no attached invoice"
	if result.Detached {
		message = "Invoice detached from transaction"
	}
	return h.SuccessResponse(c, fiber.StatusOK, message, result)
}
