package router

import "github.com/gofiber/fiber/v3"

// @Summary Read admin campaign bundle
// @Tags Admin Campaigns
// @Security BearerAuth
// @Produce json
// @Param id path int true "Campaign ID"
// @Success 200 {object} dto.APIResponse{data=dto.GetBundleResponse}
// @Failure 400 {object} dto.APIResponse
// @Failure 401 {object} dto.APIResponse
// @Failure 403 {object} dto.APIResponse
// @Failure 404 {object} dto.APIResponse
// @Failure 500 {object} dto.APIResponse
// @Router /api/v1/admin/campaigns/{id}/bundle [get]
func (r *FiberRouter) adminCampaignBundle() fiber.Handler {
	return r.campaignAdminHandler.CampaignResource("bundle", r.bundleHandler.GetForAdmin)
}

// @Summary Read admin campaign action-metrics
// @Tags Admin Campaigns
// @Security BearerAuth
// @Produce json
// @Param id path int true "Campaign ID"
// @Success 200 {object} dto.APIResponse{data=dto.CampaignActionMetricResponse}
// @Failure 400 {object} dto.APIResponse
// @Failure 401 {object} dto.APIResponse
// @Failure 403 {object} dto.APIResponse
// @Failure 404 {object} dto.APIResponse
// @Failure 500 {object} dto.APIResponse
// @Router /api/v1/admin/campaigns/{id}/action-metrics [get]
func (r *FiberRouter) adminCampaignActionMetrics() fiber.Handler {
	return r.campaignAdminHandler.CampaignResource("metrics", r.campaignHandler.GetCampaignActionMetrics)
}

// @Summary Read admin campaign smart-targeting/tags
// @Tags Admin Campaigns
// @Security BearerAuth
// @Produce json
// @Param id path int true "Campaign ID"
// @Param selected_campaign_uuid query string false "Must match the campaign UUID in the resolved admin context" format(uuid)
// @Param used_in_campaign query boolean false "Return only tags saved in the selected campaign's selection; requires selected_campaign_uuid"
// @Param search query string false "Case-insensitive tag name or display-title search (maximum 200 characters)"
// @Param capacity query integer false "Return tags with capacity strictly greater than this value" minimum(0)
// @Param min_bundle_persona_fit_score query number false "Return tags with bundle persona fit score greater than or equal to this value" minimum(0) maximum(100)
// @Param min_test_phase_avg_ctr query number false "Return tags with Test phase average CTR greater than or equal to this value (ratio from 0 to 1)" minimum(0) maximum(1)
// @Param min_overall_avg_ctr query number false "Return tags with overall average CTR greater than or equal to this value (ratio from 0 to 1)" minimum(0) maximum(1)
// @Param sort_by query string false "Sort field. bundle_persona_fit_score requires a completed bundle evaluation." Enums(tag_capacity,bundle_persona_fit_score,test_phase_avg_ctr,overall_avg_ctr,test_phase_avg_atr,overall_avg_atr)
// @Param sort_direction query string false "Sort direction" Enums(asc,desc)
// @Param page query int false "Page number" default(1) minimum(1)
// @Param page_size query int false "Items per page; limit is accepted as a backward-compatible alias" default(20) minimum(1) maximum(100)
// @Param limit query int false "Backward-compatible alias for page_size; ignored when page_size is supplied" minimum(1) maximum(100)
// @Success 200 {object} dto.APIResponse{data=dto.ListSmartTargetingTagsResponse}
// @Failure 400 {object} dto.APIResponse
// @Failure 401 {object} dto.APIResponse
// @Failure 403 {object} dto.APIResponse
// @Failure 404 {object} dto.APIResponse
// @Failure 500 {object} dto.APIResponse
// @Router /api/v1/admin/campaigns/{id}/smart-targeting/tags [get]
func (r *FiberRouter) adminCampaignTags() fiber.Handler {
	return r.campaignAdminHandler.CampaignResource("tags", r.campaignHandler.ListBundleSmartTargetingTags)
}

// @Summary Read admin campaign export
// @Tags Admin Campaigns
// @Security BearerAuth
// @Produce application/vnd.openxmlformats-officedocument.spreadsheetml.sheet
// @Param id path int true "Campaign ID"
// @Success 200 {file} file "Report attachment"
// @Header 200 {string} Content-Disposition "Attachment filename"
// @Failure 400 {object} dto.APIResponse
// @Failure 401 {object} dto.APIResponse
// @Failure 403 {object} dto.APIResponse
// @Failure 404 {object} dto.APIResponse
// @Failure 500 {object} dto.APIResponse
// @Router /api/v1/admin/campaigns/{id}/export [get]
func (r *FiberRouter) adminCampaignExport() fiber.Handler {
	return r.campaignAdminHandler.CampaignResource("export", r.campaignHandler.ExportCampaignReport)
}

// @Summary Read admin campaign click-report
// @Tags Admin Campaigns
// @Security BearerAuth
// @Produce text/csv
// @Param id path int true "Campaign ID"
// @Success 200 {file} file "Report attachment"
// @Header 200 {string} Content-Disposition "Attachment filename"
// @Failure 400 {object} dto.APIResponse
// @Failure 401 {object} dto.APIResponse
// @Failure 403 {object} dto.APIResponse
// @Failure 404 {object} dto.APIResponse
// @Failure 500 {object} dto.APIResponse
// @Router /api/v1/admin/campaigns/{id}/click-report [get]
func (r *FiberRouter) adminCampaignClickReport() fiber.Handler {
	return r.campaignAdminHandler.CampaignResource("click-report", r.campaignHandler.ExportCampaignClickReport)
}
