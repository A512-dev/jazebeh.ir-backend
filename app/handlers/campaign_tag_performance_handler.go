package handlers

import (
	"time"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/gofiber/fiber/v3"
)

// GetCampaignTagPerformance lists campaign-specific tag metrics.
// @Summary Get campaign tag performance
// @Tags Campaigns
// @Produce json
// @Security BearerAuth
// @Param uuid path string true "Campaign UUID"
// @Param page query int false "Page" default(1)
// @Param page_size query int false "Page size" default(20)
// @Param limit query int false "Page size alias"
// @Param search query string false "Tag search"
// @Param capacity query int false "Minimum exclusive capacity"
// @Param min_bundle_persona_fit_score query number false "Minimum persona fit"
// @Param min_campaign_ctr query number false "Minimum CTR ratio"
// @Param min_campaign_atr query number false "Minimum ATR ratio"
// @Param sort_by query string false "Sort field"
// @Param sort_direction query string false "Sort direction" Enums(asc,desc)
// @Success 200 {object} dto.APIResponse{data=dto.CampaignTagPerformanceResponse}
// @Failure 400 {object} dto.APIResponse
// @Failure 401 {object} dto.APIResponse
// @Failure 403 {object} dto.APIResponse
// @Failure 404 {object} dto.APIResponse
// @Failure 500 {object} dto.APIResponse
// @Router /api/v1/campaigns/{uuid}/smart-targeting/tag-performance [get]
func (h *CampaignHandler) GetCampaignTagPerformance(c fiber.Ctx) error {
	customerID, ok := c.Locals("customer_id").(uint)
	if !ok {
		return h.ErrorResponse(c, fiber.StatusUnauthorized, "Customer ID not found in context", "MISSING_CUSTOMER_ID", nil)
	}
	pageSizeValue := c.Query("page_size")
	if pageSizeValue == "" {
		pageSizeValue = c.Query("limit")
	}
	pageSize, err := parseBoundedPositiveQuery(pageSizeValue, 20, 100)
	if err != nil {
		return h.ErrorResponse(c, 400, "Invalid page size", "INVALID_PAGE_SIZE", nil)
	}
	page, err := parseBoundedPositiveQuery(c.Query("page"), 1, maxPageForSmartTargetingOffset(pageSize))
	if err != nil {
		return h.ErrorResponse(c, 400, "Invalid page", "INVALID_PAGE", nil)
	}
	capacity, err := parseOptionalNonNegativeInt64Query(c.Query("capacity"))
	if err != nil {
		return h.ErrorResponse(c, 400, "Invalid capacity", "INVALID_CAPACITY", nil)
	}
	fit, err := parseOptionalFloat64Query(c.Query("min_bundle_persona_fit_score"))
	if err != nil {
		return h.ErrorResponse(c, 400, "Invalid persona fit", "INVALID_FILTER", nil)
	}
	ctr, err := parseOptionalFloat64Query(c.Query("min_campaign_ctr"))
	if err != nil {
		return h.ErrorResponse(c, 400, "Invalid CTR", "INVALID_FILTER", nil)
	}
	atr, err := parseOptionalFloat64Query(c.Query("min_campaign_atr"))
	if err != nil {
		return h.ErrorResponse(c, 400, "Invalid ATR", "INVALID_FILTER", nil)
	}
	ctx, cancel := h.createRequestContextWithTimeout(c, c.Path(), 30*time.Second)
	defer cancel()
	result, err := h.smartTargetingFlow.ListCampaignTagPerformance(ctx, &dto.CampaignTagPerformanceRequest{
		CustomerID: customerID, CampaignUUID: c.Params("uuid"), Search: c.Query("search"),
		Capacity: capacity, MinBundlePersonaFitScore: fit, MinCampaignCTR: ctr, MinCampaignATR: atr,
		SortBy: c.Query("sort_by"), SortDirection: c.Query("sort_direction"), Page: page, PageSize: pageSize,
	})
	if err != nil {
		return h.handleCampaignFlowError(c, err, 500, "Failed to load campaign tag performance", "CAMPAIGN_TAG_PERFORMANCE_FAILED")
	}
	return h.SuccessResponse(c, fiber.StatusOK, "Campaign tag performance retrieved", result)
}
