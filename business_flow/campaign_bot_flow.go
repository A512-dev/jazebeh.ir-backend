package businessflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/config"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
	"github.com/amirphl/Yamata-no-Orochi/utils"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

// BotCampaignFlow handles campaign listing logic accessible to bots
type BotCampaignFlow interface {
	ListReadyCampaigns(ctx context.Context, platform *string) (*dto.BotListCampaignsResponse, error)
	MoveCampaignToRunning(ctx context.Context, campaignID uint) error
	MoveCampaignToExecuted(ctx context.Context, campaignID uint) error
	DownloadTargetAudienceExcelFile(ctx context.Context, campaignID uint) (string, string, []byte, error)
	UpdateCampaignStatistics(
		ctx context.Context,
		campaignID uint,
		statistics map[string]any,
	) (*dto.BotUpdateCampaignStatisticsResponse, error)
	PushCampaignAudienceUIDs(ctx context.Context, campaignID uint, items []dto.BotAudienceUIDItem) error
}

type BotCampaignFlowImpl struct {
	campaignRepo         repository.CampaignRepository
	multimediaRepo       repository.MultimediaAssetRepository
	platformSettingsRepo repository.PlatformSettingsRepository
	transactionRepo      repository.TransactionRepository
	platformBaseRepo     repository.PlatformBasePriceRepository
	selectedTagRepo      repository.CampaignSelectedTagRepository
	lineNumberRepo       repository.LineNumberRepository
	cacheConfig          config.CacheConfig
	db                   *gorm.DB
	rc                   *redis.Client
}

// currentOrFrozenSmartTargetingTestSamplingIntent shares the campaign flow's
// immutable Test-selection validation with the bot readiness feed.
func (s *BotCampaignFlowImpl) currentOrFrozenSmartTargetingTestSamplingIntent(
	ctx context.Context,
	campaign *models.Campaign,
	requireSatisfied bool,
	selected []*models.CampaignSelectedTag,
) (*smartTargetingTestSamplingIntent, error) {
	resolver := &CampaignFlowImpl{
		db:                      s.db,
		selectedTagRepo:         readyCampaignSelectedTags{CampaignSelectedTagRepository: s.selectedTagRepo, rows: selected},
		lineNumberRepo:          s.lineNumberRepo,
		samplingCalculationRepo: repository.NewCampaignTargetingTestSamplingRepository(s.db),
	}
	return resolver.currentOrFrozenSmartTargetingTestSamplingIntent(ctx, campaign, requireSatisfied)
}

// The shared sampling intent resolver only reads ListSelected. Reuse the
// same ordered snapshots already loaded and validated for the readiness feed.
type readyCampaignSelectedTags struct {
	repository.CampaignSelectedTagRepository
	rows []*models.CampaignSelectedTag
}

func (r readyCampaignSelectedTags) ListSelected(context.Context, uint) ([]*models.CampaignSelectedTag, error) {
	return r.rows, nil
}

func NewBotCampaignFlow(
	campaignRepo repository.CampaignRepository,
	multimediaRepo repository.MultimediaAssetRepository,
	platformSettingsRepo repository.PlatformSettingsRepository,
	transactionRepo repository.TransactionRepository,
	platformBaseRepo repository.PlatformBasePriceRepository,
	selectedTagRepo repository.CampaignSelectedTagRepository,
	lineNumberRepo repository.LineNumberRepository,
	cacheConfig config.CacheConfig,
	db *gorm.DB,
	rc *redis.Client,
) BotCampaignFlow {
	return &BotCampaignFlowImpl{
		campaignRepo:         campaignRepo,
		multimediaRepo:       multimediaRepo,
		platformSettingsRepo: platformSettingsRepo,
		transactionRepo:      transactionRepo,
		platformBaseRepo:     platformBaseRepo,
		selectedTagRepo:      selectedTagRepo,
		lineNumberRepo:       lineNumberRepo,
		cacheConfig:          cacheConfig,
		db:                   db,
		rc:                   rc,
	}
}

// ListReadyCampaigns retrieves ready campaigns for bot
func (s *BotCampaignFlowImpl) ListReadyCampaigns(ctx context.Context, platform *string) (*dto.BotListCampaignsResponse, error) {
	cf := models.CampaignFilter{
		Status:         utils.ToPtr(models.CampaignStatusApproved),
		ScheduleBefore: utils.ToPtr(utils.UTCNow()),
		ScheduleAfter:  utils.ToPtr(utils.UTCNow().Add(-1 * time.Hour)),
	}
	if platform != nil {
		p := strings.ToLower(strings.TrimSpace(*platform))
		if p != "" {
			if !models.IsValidCampaignPlatform(p) {
				return nil, NewBusinessError(
					"BOT_LIST_READY_CAMPAIGNS_FAILED",
					"Failed to list ready campaigns",
					ErrCampaignPlatformInvalid,
				)
			}
			cf.Platform = &p
		}
	}

	readyCampaigns, err := s.campaignRepo.ByFilter(ctx, cf, "created_at DESC", 0, 0)
	if err != nil {
		return nil, NewBusinessError("BOT_LIST_READY_CAMPAIGNS_FAILED", "Failed to list ready campaigns", err)
	}

	platformSettingsByID, err := s.loadPlatformSettingsSpecs(ctx, readyCampaigns)
	if err != nil {
		return nil, err
	}

	campaignIDs := make([]uint, 0, len(readyCampaigns))
	smartIDs := make([]uint, 0, len(readyCampaigns))
	for _, c := range readyCampaigns {
		ensureCampaignSpecDefaults(&c.Spec)
		campaignIDs = append(campaignIDs, c.ID)
		if c.Spec.UsesSmartTargeting() {
			smartIDs = append(smartIDs, c.ID)
		}
	}
	var selectedByCampaign map[uint][]repository.SelectedTagAvailability
	if len(smartIDs) > 0 {
		selectedByCampaign, err = s.selectedTagRepo.ListSelectedWithAvailability(ctx, smartIDs)
	}
	if err != nil {
		return nil, NewBusinessError("BOT_LIST_READY_CAMPAIGNS_FAILED", "Failed to resolve campaign targeting tags", err)
	}
	var metadataByCampaign map[uint]json.RawMessage
	if len(campaignIDs) > 0 {
		metadataByCampaign, err = s.transactionRepo.LatestCampaignReservationMetadata(ctx, campaignIDs)
	}
	if err != nil {
		return nil, NewBusinessError("BOT_LIST_READY_CAMPAIGNS_FAILED", "Failed to list ready campaigns", err)
	}
	fallbackPrices := make(map[string]*uint64)

	items := make([]dto.BotGetCampaignResponse, 0, len(readyCampaigns))
	for _, c := range readyCampaigns {
		selectedTags, selected, err := readySelectedTags(c, selectedByCampaign[c.ID])
		if err != nil {
			return nil, NewBusinessError("BOT_LIST_READY_CAMPAIGNS_FAILED", "Failed to resolve campaign targeting tags", err)
		}
		var smartTestSatisfiedTagIDs []uint
		var smartTestSelectionID *int64
		numAudiences := c.NumAudience
		if c.Spec.UsesSmartTargeting() && c.Phase == models.CampaignPhaseTest {
			intent, intentErr := s.currentOrFrozenSmartTargetingTestSamplingIntent(ctx, c, true, selected)
			if intentErr != nil {
				return nil, NewBusinessError(
					"BOT_LIST_READY_CAMPAIGNS_FAILED",
					"Smart Targeting Test sampling intent is invalid",
					intentErr,
				)
			}
			smartTestSatisfiedTagIDs = append([]uint(nil), intent.satisfied...)
			smartTestSelectionID = c.ActiveSmartTargetingTestSelectionID
			numAudiences = utils.ToPtr(intent.effective)
		}

		platformBasePrice, err := s.readyPlatformBasePrice(ctx, metadataByCampaign[c.ID], c.Spec.Platform, fallbackPrices)
		if err != nil {
			return nil, NewBusinessError("BOT_LIST_READY_CAMPAIGNS_FAILED", "Failed to list ready campaigns", err)
		}

		var platformSettings *dto.BotCampaignPlatformSettingsSpec
		if c.Spec.PlatformSettingsID != nil && *c.Spec.PlatformSettingsID != 0 {
			platformSettings = platformSettingsByID[*c.Spec.PlatformSettingsID]
		}

		items = append(items, dto.BotGetCampaignResponse{
			ID:                                c.ID,
			CustomerID:                        c.CustomerID,
			Hidden:                            c.Hidden,
			Status:                            c.Status.String(),
			CreatedAt:                         c.CreatedAt,
			UpdatedAt:                         c.UpdatedAt,
			Title:                             c.Spec.Title,
			Level1:                            c.Spec.Level1,
			Level2s:                           c.Spec.Level2s,
			Level3s:                           c.Spec.Level3s,
			Tags:                              c.Spec.Tags,
			SelectedTags:                      selectedTags,
			TargetingMethod:                   campaignAudienceTargetingMethod(c.Spec),
			Sex:                               c.Spec.Sex,
			City:                              c.Spec.City,
			AdLink:                            c.Spec.AdLink,
			Content:                           c.Spec.Content,
			ShortLinkDomain:                   c.Spec.ShortLinkDomain,
			Category:                          c.Spec.Category,
			Job:                               c.Spec.Job,
			ScheduleAt:                        c.Spec.ScheduleAt,
			LineNumber:                        c.Spec.LineNumber,
			MediaUUID:                         c.Spec.MediaUUID,
			PlatformSettingsID:                c.Spec.PlatformSettingsID,
			PlatformSettings:                  platformSettings,
			Platform:                          c.Spec.Platform,
			PlatformBasePrice:                 platformBasePrice,
			Budget:                            c.Spec.Budget,
			Comment:                           c.Comment,
			NumAudiences:                      numAudiences,
			SampleSizePerTag:                  c.SampleSizePerTag,
			SmartTargetingTestSatisfiedTagIDs: smartTestSatisfiedTagIDs,
			SmartTargetingTestSelectionID:     smartTestSelectionID,
			SmartTargetingExecutionReservationVersion: utils.ToPtr(c.SmartTargetingExecutionReservationVersion),

			BundleID: c.BundleID,
			Phase:    campaignPhasePtr(c.Phase),

			AudienceGrades: campaignAudienceGradesOrDefault(c.Spec.AudienceGrades),

			TargetAudienceExcelFileUUID: executionExcelFileUUID(c.Spec),
		})
	}

	return &dto.BotListCampaignsResponse{
		Message: "Ready campaigns retrieved successfully",
		Items:   items,
	}, nil
}

func readySelectedTags(campaign *models.Campaign, rows []repository.SelectedTagAvailability) ([]string, []*models.CampaignSelectedTag, error) {
	if campaign == nil {
		return nil, nil, ErrCampaignNotFound
	}
	if !campaign.Spec.UsesSmartTargeting() {
		return nil, nil, nil
	}
	if campaign.BundleID == nil {
		return nil, nil, ErrBundleNotFound
	}
	tags := make([]string, 0, len(rows))
	selected := make([]*models.CampaignSelectedTag, 0, len(rows))
	for _, row := range rows {
		if row.BundleID != *campaign.BundleID || !row.Available {
			return nil, nil, repository.ErrInvalidCampaignSelectedTags
		}
		item := row.CampaignSelectedTag
		selected = append(selected, &item)
		if item.TagID > 0 {
			tags = append(tags, fmt.Sprint(item.TagID))
		}
	}
	if len(tags) == 0 {
		return nil, nil, ErrSmartTargetingTagsRequired
	}
	return tags, selected, nil
}

func executionExcelFileUUID(spec models.CampaignSpec) *string {
	if !spec.UsesExcelTargeting() {
		return nil
	}
	return spec.TargetAudienceExcelFileUUID
}

func (s *BotCampaignFlowImpl) readyPlatformBasePrice(ctx context.Context, metadata json.RawMessage, platform string, fallback map[string]*uint64) (*uint64, error) {
	var meta map[string]any
	if len(metadata) > 0 && json.Unmarshal(metadata, &meta) == nil {
		if price, ok := parseMetadataUint64(meta["base_price"]); ok {
			return &price, nil
		}
	}
	if price, ok := fallback[platform]; ok {
		return price, nil
	}
	pbp, err := s.platformBaseRepo.LatestByPlatform(ctx, platform)
	if err != nil {
		return nil, err
	}
	var price *uint64
	if pbp != nil {
		price = &pbp.Price
	}
	fallback[platform] = price
	return price, nil
}

func (s *BotCampaignFlowImpl) loadPlatformSettingsSpecs(
	ctx context.Context,
	campaigns []*models.Campaign,
) (map[uint]*dto.BotCampaignPlatformSettingsSpec, error) {
	ids := make(map[uint]struct{})
	for _, campaign := range campaigns {
		if campaign.Spec.PlatformSettingsID == nil || *campaign.Spec.PlatformSettingsID == 0 {
			continue
		}
		ids[*campaign.Spec.PlatformSettingsID] = struct{}{}
	}
	if len(ids) == 0 {
		return map[uint]*dto.BotCampaignPlatformSettingsSpec{}, nil
	}

	result := make(map[uint]*dto.BotCampaignPlatformSettingsSpec, len(ids))
	for id := range ids {
		row, err := s.platformSettingsRepo.ByID(ctx, id)
		if err != nil {
			return nil, NewBusinessError("BOT_LIST_READY_CAMPAIGNS_FAILED", "Failed to fetch platform settings", err)
		}
		if row == nil {
			err := fmt.Errorf("platform settings not found: id=%d", id)
			return nil, NewBusinessError("BOT_LIST_READY_CAMPAIGNS_FAILED", "Campaign references missing platform settings", err)
		}
		result[id] = &dto.BotCampaignPlatformSettingsSpec{
			ID:           row.ID,
			Platform:     row.Platform,
			Name:         row.Name,
			Description:  row.Description,
			MultimediaID: row.MultimediaID,
			Metadata:     row.Metadata,
			Status:       string(row.Status),
		}
	}

	return result, nil
}

// MoveCampaignToRunning moves campaign status to running
func (s *BotCampaignFlowImpl) MoveCampaignToRunning(ctx context.Context, campaignID uint) error {
	err := repository.WithTransaction(ctx, s.db, func(txCtx context.Context) error {
		if err := repository.LockCampaignForUpdate(txCtx, campaignID); err != nil {
			return err
		}
		campaign, err := s.campaignRepo.ByID(txCtx, campaignID)
		if err != nil {
			return err
		}
		if campaign == nil {
			return ErrCampaignNotFound
		}
		if campaign.Status != models.CampaignStatusApproved {
			return ErrCampaignNotApproved
		}
		campaign.Status = models.CampaignStatusRunning
		err = s.campaignRepo.Update(txCtx, *campaign)
		if err != nil {
			return err
		}
		return nil
	})

	if err != nil {
		return NewBusinessError("BOT_MOVE_CAMPAIGN_TO_RUNNING_FAILED", "Failed to move campaign to running", err)
	}
	return nil
}

// MoveCampaignToExecuted moves campaign status to executed
func (s *BotCampaignFlowImpl) MoveCampaignToExecuted(ctx context.Context, campaignID uint) error {
	err := repository.WithTransaction(ctx, s.db, func(txCtx context.Context) error {
		if err := repository.LockCampaignForUpdate(txCtx, campaignID); err != nil {
			return err
		}
		campaign, err := s.campaignRepo.ByID(txCtx, campaignID)
		if err != nil {
			return err
		}
		if campaign == nil {
			return ErrCampaignNotFound
		}
		if campaign.Status != models.CampaignStatusRunning {
			return ErrCampaignNotRunning
		}
		campaign.Status = models.CampaignStatusExecuted
		err = s.campaignRepo.Update(txCtx, *campaign)
		if err != nil {
			return err
		}
		// The database trigger installed with the refund queue creates its durable
		// job in this same transaction. Keeping this invariant in PostgreSQL also
		// covers older application instances during a rolling deployment.
		return nil
	})

	if err != nil {
		return NewBusinessError("BOT_MOVE_CAMPAIGN_TO_EXECUTED_FAILED", "Failed to move campaign to executed", err)
	}
	return nil
}

// DownloadTargetAudienceExcelFile downloads campaign target-audience Excel file when available.
func (s *BotCampaignFlowImpl) DownloadTargetAudienceExcelFile(ctx context.Context, campaignID uint) (string, string, []byte, error) {
	if campaignID == 0 {
		return "", "", nil, NewBusinessError("INVALID_CAMPAIGN_ID", "campaign id must be greater than 0", nil)
	}

	campaign, err := s.campaignRepo.ByID(ctx, campaignID)
	if err != nil {
		return "", "", nil, NewBusinessError("BOT_DOWNLOAD_TARGET_AUDIENCE_EXCEL_FILE_FAILED", "Failed to fetch campaign", err)
	}
	if campaign == nil {
		return "", "", nil, ErrCampaignNotFound
	}

	if !campaign.Spec.UsesExcelTargeting() ||
		campaign.Spec.TargetAudienceExcelFileUUID == nil ||
		strings.TrimSpace(*campaign.Spec.TargetAudienceExcelFileUUID) == "" {
		return "", "", nil, NewBusinessError(
			"TARGET_AUDIENCE_EXCEL_FILE_NOT_FOUND",
			"Campaign has no target audience excel file",
			ErrCampaignTargetAudienceExcelMediaNotFound,
		)
	}

	excelFileUUID := strings.TrimSpace(*campaign.Spec.TargetAudienceExcelFileUUID)
	asset, err := s.multimediaRepo.ByUUID(ctx, excelFileUUID)
	if err != nil {
		return "", "", nil, NewBusinessError(
			"BOT_DOWNLOAD_TARGET_AUDIENCE_EXCEL_FILE_FAILED",
			"Failed to fetch target audience excel file",
			err,
		)
	}
	if asset == nil {
		return "", "", nil, NewBusinessError(
			"TARGET_AUDIENCE_EXCEL_FILE_NOT_FOUND",
			"Target audience excel file not found",
			ErrCampaignTargetAudienceExcelMediaNotFound,
		)
	}

	cleanPath, err := sanitizeMultimediaPath(asset.StoredPath)
	if err != nil {
		return "", "", nil, NewBusinessError(
			"BOT_DOWNLOAD_TARGET_AUDIENCE_EXCEL_FILE_FAILED",
			"Failed to resolve target audience excel path",
			err,
		)
	}

	data, err := os.ReadFile(cleanPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", "", nil, NewBusinessError(
				"TARGET_AUDIENCE_EXCEL_FILE_NOT_FOUND",
				"Target audience excel file not found",
				ErrCampaignTargetAudienceExcelMediaNotFound,
			)
		}
		return "", "", nil, NewBusinessError(
			"BOT_DOWNLOAD_TARGET_AUDIENCE_EXCEL_FILE_FAILED",
			"Failed to read target audience excel file",
			err,
		)
	}

	filename := strings.TrimSpace(asset.OriginalFilename)
	if filename == "" {
		filename = filepath.Base(cleanPath)
	}
	contentType := mime.TypeByExtension(strings.ToLower(filepath.Ext(filename)))
	if contentType == "" {
		contentType = strings.TrimSpace(asset.MimeType)
	}

	return filename, contentType, data, nil
}

// UpdateCampaignStatistics updates the statistics JSON field of a campaign
func (s *BotCampaignFlowImpl) UpdateCampaignStatistics(
	ctx context.Context,
	campaignID uint,
	statistics map[string]any,
) (*dto.BotUpdateCampaignStatisticsResponse, error) {
	if campaignID == 0 {
		return nil, NewBusinessError("VALIDATION_ERROR", "campaign_id must be greater than 0", nil)
	}
	data, err := json.Marshal(statistics)
	if err != nil {
		return nil, NewBusinessError("STATISTICS_MARSHAL_FAILED", "Failed to marshal statistics", err)
	}
	if err := repository.WithTransaction(ctx, s.db, func(txCtx context.Context) error {
		if err := repository.LockCampaignForUpdate(txCtx, campaignID); err != nil {
			return err
		}
		campaign, err := s.campaignRepo.ByID(txCtx, campaignID)
		if err != nil {
			return err
		}
		if campaign == nil {
			return ErrCampaignNotFound
		}
		// Delivery reporters supply a patch. Merging it retains immutable refund
		// evidence written by the financial transaction and serializes the sent
		// count used by reconciliation with this campaign-row lock.
		return s.campaignRepo.MergeStatistics(txCtx, campaignID, data)
	}); err != nil {
		return nil, NewBusinessError("CAMPAIGN_STATISTICS_UPDATE_FAILED", "Failed to update campaign statistics", err)
	}

	return &dto.BotUpdateCampaignStatisticsResponse{Message: "Campaign statistics updated"}, nil
}

// PushCampaignAudienceUIDs appends a batch of audience uid/code pairs to the campaign's
// file-backed store. Called repeatedly for large campaigns (one call per scheduler chunk).
// These files are durable report inputs and are intentionally retained indefinitely.
func (s *BotCampaignFlowImpl) PushCampaignAudienceUIDs(ctx context.Context, campaignID uint, items []dto.BotAudienceUIDItem) error {
	if campaignID == 0 {
		return NewBusinessError("VALIDATION_ERROR", "campaign_id must be greater than 0", nil)
	}
	if len(items) == 0 {
		return nil
	}

	if err := appendCampaignAudienceUIDs(campaignID, items); err != nil {
		return NewBusinessError("AUDIENCE_UIDS_STORE_FAILED", "Failed to store audience UIDs", err)
	}
	return nil
}
