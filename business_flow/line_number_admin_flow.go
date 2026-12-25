// Package businessflow contains the core business logic and use cases for authentication workflows
package businessflow

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
	"github.com/amirphl/Yamata-no-Orochi/utils"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// AdminLineNumberFlow handles admin operations on line numbers
type AdminLineNumberFlow interface {
	Create(ctx context.Context, req *dto.AdminCreateLineNumberRequest, metadata *ClientMetadata) (*dto.AdminLineNumberDTO, error)
	ListAll(ctx context.Context, metadata *ClientMetadata) ([]*dto.AdminLineNumberDTO, error)
	ListRevisions(ctx context.Context, lineUUID string, metadata *ClientMetadata) ([]*dto.AdminLineNumberRevisionDTO, error)
	UpdateBatch(ctx context.Context, req *dto.AdminUpdateLineNumbersRequest, metadata *ClientMetadata) error
	UpdatePriceFactor(
		ctx context.Context,
		req *dto.AdminUpdateLineNumberPriceFactorRequest,
		metadata *ClientMetadata,
	) (*dto.AdminLineNumberDTO, error)
	GetReport(ctx context.Context, metadata *ClientMetadata) ([]*dto.AdminLineNumberReportItem, error)
}

// ListRevisions lists immutable past snapshots and the current revision.
func (f *AdminLineNumberFlowImpl) ListRevisions(ctx context.Context, lineUUID string, metadata *ClientMetadata) ([]*dto.AdminLineNumberRevisionDTO, error) {
	rows, err := f.lineRepo.ListRevisions(ctx, lineUUID)
	if err != nil {
		return nil, NewBusinessError("LINE_NUMBER_HISTORY_FAILED", "Failed to list line number revisions", err)
	}
	if rows == nil {
		return nil, NewBusinessError("LINE_NUMBER_NOT_FOUND", "Line number not found", ErrLineNumberNotFound)
	}
	result := make([]*dto.AdminLineNumberRevisionDTO, 0, len(rows))
	for _, r := range rows {
		result = append(result, &dto.AdminLineNumberRevisionDTO{UUID: lineUUID, Revision: r.Revision, Name: r.Name, LineNumber: r.LineNumber, Provider: string(r.Provider), UsageType: string(r.UsageType), SmartTargetingColorSelection: string(r.SmartTargetingColorSelection), PriceFactor: r.PriceFactor, Priority: r.Priority, IsActive: r.IsActive, CreatedAt: r.CreatedAt.Format(time.RFC3339Nano), UpdatedAt: r.UpdatedAt.Format(time.RFC3339Nano)})
	}
	return result, nil
}

type AdminLineNumberFlowImpl struct {
	lineRepo  repository.LineNumberRepository
	db        *gorm.DB
	auditRepo repository.AuditLogRepository
}

func NewAdminLineNumberFlow(
	lineRepo repository.LineNumberRepository,
	db *gorm.DB,
	auditRepo repository.AuditLogRepository,
) AdminLineNumberFlow {
	return &AdminLineNumberFlowImpl{
		lineRepo:  lineRepo,
		db:        db,
		auditRepo: auditRepo,
	}
}

func (f *AdminLineNumberFlowImpl) Create(
	ctx context.Context,
	req *dto.AdminCreateLineNumberRequest,
	metadata *ClientMetadata,
) (*dto.AdminLineNumberDTO, error) {
	// Validate
	if req == nil {
		return nil, NewBusinessError("LINE_NUMBER_VALIDATION_FAILED", "Create line number validation failed", ErrLineNumberValueRequired)
	}
	value := strings.TrimSpace(req.LineNumber)
	if value == "" {
		return nil, NewBusinessError("LINE_NUMBER_REQUIRED", "Line number is required", ErrLineNumberValueRequired)
	}
	if len(value) > 50 {
		value = value[:50]
	}
	if req.PriceFactor <= 0 {
		return nil, NewBusinessError("PRICE_FACTOR_INVALID", "Price factor must be greater than zero", ErrPriceFactorInvalid)
	}
	provider := models.SMSProvider(strings.ToLower(strings.TrimSpace(req.Provider)))
	if provider == "" {
		provider = models.SMSProviderPayamSMS
	}
	if !models.IsValidSMSProvider(provider) {
		return nil, NewBusinessError("LINE_NUMBER_PROVIDER_INVALID", "Line number provider is invalid", ErrLineNumberNotFound)
	}
	selection := models.SmartTargetingColorWhiteThenPink
	if req.SmartTargetingColorSelection != nil {
		selection = models.SmartTargetingColorSelection(*req.SmartTargetingColorSelection)
		if !models.IsValidSmartTargetingColorSelection(selection) {
			return nil, NewBusinessError("LINE_NUMBER_COLOR_SELECTION_INVALID", "Smart targeting color selection is invalid", ErrLineNumberNotFound)
		}
	}
	var requestedUsageType *models.LineNumberUsageType
	if req.UsageType != nil {
		usageType := models.LineNumberUsageType(strings.TrimSpace(*req.UsageType))
		if !models.IsValidLineNumberUsageType(usageType) {
			return nil, NewBusinessError("LINE_NUMBER_USAGE_TYPE_INVALID", "Line number usage type is invalid", ErrLineNumberUsageTypeInvalid)
		}
		requestedUsageType = &usageType
	}

	// Uniqueness check
	existing, err := f.lineRepo.ByValue(ctx, value)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		patch := &models.LineNumber{ID: existing.ID, Name: req.Name, Provider: provider, PriceFactor: req.PriceFactor, Priority: req.Priority, IsActive: req.IsActive}
		if requestedUsageType != nil {
			patch.UsageType = *requestedUsageType
		}
		if req.SmartTargetingColorSelection != nil {
			patch.SmartTargetingColorSelection = selection
		}

		if err := f.lineRepo.Update(ctx, patch); err != nil {
			logAdminAction(
				ctx,
				f.auditRepo,
				models.AuditActionAdminLineNumberUpdate,
				"Admin update existing line number",
				false,
				nil,
				map[string]any{
					"line_number": value,
					"id":          existing.ID,
				},
				err,
			)
			return nil, err
		}

		resp := ToLineNumberDTO(*patch)
		logAdminAction(
			ctx,
			f.auditRepo,
			models.AuditActionAdminLineNumberUpdate,
			"Admin update existing line number",
			true,
			nil,
			map[string]any{
				"line_number": value,
				"id":          existing.ID,
			},
			nil,
		)
		return &resp, nil
	}

	usageType := models.DefaultLineNumberUsageType(provider)
	if requestedUsageType != nil {
		usageType = *requestedUsageType
	}

	// Build entity
	ln := models.LineNumber{
		UUID:                         uuid.New(),
		Name:                         req.Name,
		LineNumber:                   value,
		Provider:                     provider,
		UsageType:                    usageType,
		SmartTargetingColorSelection: selection,
		PriceFactor:                  req.PriceFactor,
		Priority:                     req.Priority,
		IsActive:                     req.IsActive,
		CreatedAt:                    utils.UTCNow(),
		UpdatedAt:                    utils.UTCNow(),
	}

	// Save
	if err := f.lineRepo.Save(ctx, &ln); err != nil {
		if errors.Is(err, repository.ErrLineNumberAlreadyExists) {
			// Another request created this value after the initial lookup.
			return f.Create(ctx, req, metadata)
		}
		logAdminAction(ctx, f.auditRepo, models.AuditActionAdminLineNumberCreate, "Admin create line number", false, nil, map[string]any{
			"line_number": value,
		}, err)
		return nil, err
	}

	resp := ToLineNumberDTO(ln)
	logAdminAction(ctx, f.auditRepo, models.AuditActionAdminLineNumberCreate, "Admin create line number", true, nil, map[string]any{
		"line_number": value,
	}, nil)
	return &resp, nil
}

func (f *AdminLineNumberFlowImpl) ListAll(ctx context.Context, metadata *ClientMetadata) ([]*dto.AdminLineNumberDTO, error) {
	lines, err := f.lineRepo.ByFilter(ctx, models.LineNumberFilter{}, "id DESC", 0, 0)
	if err != nil {
		return nil, NewBusinessError("LINE_NUMBER_LIST_FAILED", "Failed to list line numbers", err)
	}
	result := make([]*dto.AdminLineNumberDTO, 0, len(lines))
	for _, ln := range lines {
		dtoItem := ToLineNumberDTO(*ln)
		result = append(result, &dtoItem)
	}
	logAdminAction(ctx, f.auditRepo, models.AuditActionAdminLineNumberList, "Admin list line numbers", true, nil, map[string]any{
		"count": len(result),
	}, nil)
	return result, nil
}

func (f *AdminLineNumberFlowImpl) UpdateBatch(ctx context.Context, req *dto.AdminUpdateLineNumbersRequest, metadata *ClientMetadata) error {
	if req == nil || len(req.Items) == 0 {
		return nil
	}
	// Validate and map
	updates := make([]*models.LineNumber, 0, len(req.Items))
	for _, item := range req.Items {
		if item.ID == 0 {
			return NewBusinessError("LINE_NUMBER_UPDATE_VALIDATION_FAILED", "Line number ID is required", ErrLineNumberValueRequired)
		}

		line := &models.LineNumber{
			ID:        item.ID,
			Priority:  item.Priority,
			IsActive:  item.IsActive,
			UpdatedAt: utils.UTCNow(),
		}
		if item.Provider != nil {
			provider := models.SMSProvider(strings.ToLower(strings.TrimSpace(*item.Provider)))
			if !models.IsValidSMSProvider(provider) {
				return NewBusinessError("LINE_NUMBER_PROVIDER_INVALID", "Line number provider is invalid", ErrLineNumberNotFound)
			}
			line.Provider = provider
		}
		if item.UsageType != nil {
			usageType := models.LineNumberUsageType(strings.TrimSpace(*item.UsageType))
			if !models.IsValidLineNumberUsageType(usageType) {
				return NewBusinessError("LINE_NUMBER_USAGE_TYPE_INVALID", "Line number usage type is invalid", ErrLineNumberUsageTypeInvalid)
			}
			line.UsageType = usageType
		}
		if item.SmartTargetingColorSelection != nil {
			selection := models.SmartTargetingColorSelection(*item.SmartTargetingColorSelection)
			if !models.IsValidSmartTargetingColorSelection(selection) {
				return NewBusinessError("LINE_NUMBER_COLOR_SELECTION_INVALID", "Smart targeting color selection is invalid", ErrLineNumberNotFound)
			}
			line.SmartTargetingColorSelection = selection
		}
		updates = append(updates, line)
	}
	// Persist
	if err := f.lineRepo.UpdateBatch(ctx, updates); err != nil {
		logAdminAction(
			ctx,
			f.auditRepo,
			models.AuditActionAdminLineNumberUpdate,
			"Admin batch update line numbers",
			false,
			nil,
			map[string]any{
				"updates": len(updates),
			},
			err,
		)
		return NewBusinessError("LINE_NUMBER_BATCH_UPDATE_FAILED", "Failed to update line numbers", err)
	}
	logAdminAction(ctx, f.auditRepo, models.AuditActionAdminLineNumberUpdate, "Admin batch update line numbers", true, nil, map[string]any{
		"updates": len(updates),
	}, nil)
	return nil
}

func (f *AdminLineNumberFlowImpl) UpdatePriceFactor(
	ctx context.Context,
	req *dto.AdminUpdateLineNumberPriceFactorRequest,
	metadata *ClientMetadata,
) (*dto.AdminLineNumberDTO, error) {
	if req == nil {
		return nil, NewBusinessError(
			"LINE_NUMBER_VALIDATION_FAILED",
			"Update line number price factor validation failed",
			ErrLineNumberValueRequired,
		)
	}

	value := strings.TrimSpace(req.LineNumber)
	if value == "" {
		return nil, NewBusinessError("LINE_NUMBER_REQUIRED", "Line number is required", ErrLineNumberValueRequired)
	}
	if req.PriceFactor <= 0 {
		return nil, NewBusinessError("PRICE_FACTOR_INVALID", "Price factor must be greater than zero", ErrPriceFactorInvalid)
	}

	existing, err := f.lineRepo.ByValue(ctx, value)
	if err != nil {
		return nil, NewBusinessError("LINE_NUMBER_FETCH_FAILED", "Failed to fetch line number", err)
	}
	if existing == nil {
		return nil, NewBusinessError("LINE_NUMBER_NOT_FOUND", "Line number not found", ErrLineNumberNotFound)
	}

	patch := &models.LineNumber{ID: existing.ID, PriceFactor: req.PriceFactor}

	if err := f.lineRepo.Update(ctx, patch); err != nil {
		logAdminAction(
			ctx,
			f.auditRepo,
			models.AuditActionAdminLineNumberUpdate,
			"Admin update line number price factor",
			false,
			nil,
			map[string]any{
				"line_number":  value,
				"price_factor": req.PriceFactor,
			},
			err,
		)
		return nil, NewBusinessError("LINE_NUMBER_UPDATE_FAILED", "Failed to update line number price factor", err)
	}

	resp := ToLineNumberDTO(*patch)
	logAdminAction(
		ctx,
		f.auditRepo,
		models.AuditActionAdminLineNumberUpdate,
		"Admin update line number price factor",
		true,
		nil,
		map[string]any{
			"line_number":  value,
			"price_factor": req.PriceFactor,
		},
		nil,
	)
	return &resp, nil
}

func (f *AdminLineNumberFlowImpl) GetReport(ctx context.Context, metadata *ClientMetadata) ([]*dto.AdminLineNumberReportItem, error) {
	// TODO: implement aggregation logic across messages/campaigns/transactions
	items := []*dto.AdminLineNumberReportItem{}
	logAdminAction(
		ctx,
		f.auditRepo,
		models.AuditActionAdminLineNumberReport,
		"Admin requested line number report",
		true,
		nil,
		map[string]any{
			"items": len(items),
		},
		nil,
	)
	return items, nil
}
