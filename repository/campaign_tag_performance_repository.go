package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/internal/querylog"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"gorm.io/gorm"
)

var (
	ErrInvalidCampaignTagPerformanceSort  = errors.New("invalid campaign tag performance sort")
	ErrInvalidCampaignTagPerformancePhase = errors.New("invalid campaign tag performance phase")
)

const (
	campaignTagPerformanceDisplayTitleExpr = `COALESCE(
		NULLIF(BTRIM(selected.tag_display_title_snapshot), ''),
		NULLIF(BTRIM(tag.display_title), ''),
		COALESCE(tag.name, '')
	)`
	campaignTagPerformanceFitExpr      = "COALESCE(scores.bundle_fit_score, selected.bundle_persona_fit_score_snapshot)"
	campaignTagPerformanceCapacityExpr = `COALESCE(
		selected.tag_audience_count_snapshot,
		tag.audience_count
	)`
)

// CampaignTagPerformanceQuery carries already validated and resolved campaign
// reporting filters. The repository never resolves campaign ownership or parses
// HTTP inputs.
type CampaignTagPerformanceQuery struct {
	BundleID uint

	CampaignID uint

	PhaseType models.CampaignPhase

	Search string

	Capacity *int64

	MinBundlePersonaFitScore *float64

	MinCampaignCTR *float64

	MinCampaignATR *float64

	SortBy string

	SortDirection string

	Limit int

	Offset int
}

// CampaignTagPerformanceRepository reads materialized campaign-specific CTR and
// ATR rows for every tag saved on a campaign. It is intentionally separate from
// CampaignSelectedTagRepository so historical reporting cannot affect live
// catalog filtering, recommendations or selection validation.
type CampaignTagPerformanceRepository interface {
	ListCampaignTagPerformance(
		ctx context.Context,
		query CampaignTagPerformanceQuery,
	) (
		[]*models.CampaignTagPerformanceRow,
		int64,
		error,
	)
	SummarizeCampaignSelection(
		ctx context.Context,
		bundleID, campaignID uint,
	) (
		[]uint,
		*models.CampaignSelectedTagSummary,
		error,
	)
}

type CampaignTagPerformanceRepositoryImpl struct {
	db *gorm.DB
}

var _ CampaignTagPerformanceRepository = (*CampaignTagPerformanceRepositoryImpl)(nil)

func NewCampaignTagPerformanceRepository(db *gorm.DB) CampaignTagPerformanceRepository {
	return &CampaignTagPerformanceRepositoryImpl{db: db}
}

func (r *CampaignTagPerformanceRepositoryImpl) getDB(ctx context.Context) *gorm.DB {
	if tx, ok := ctx.Value(TxContextKey).(*gorm.DB); ok && tx != nil {
		return tx.WithContext(ctx)
	}
	return r.db.WithContext(ctx)
}

func campaignTagPerformanceOrder(sortBy, direction string) (string, error) {
	sortBy = strings.ToLower(strings.TrimSpace(sortBy))
	if sortBy == "" {
		sortBy = "tag_id"
	}
	direction = strings.ToUpper(strings.TrimSpace(direction))
	if direction == "" {
		direction = "ASC"
	}
	if direction != "ASC" && direction != "DESC" {
		return "", ErrInvalidCampaignTagPerformanceSort
	}

	if sortBy == "tag_id" {
		return "selected.tag_id " + direction, nil
	}

	var expression string
	switch sortBy {
	case "tag_capacity":
		expression = campaignTagPerformanceCapacityExpr
	case "bundle_persona_fit_score":
		expression = campaignTagPerformanceFitExpr
	case "selected_count":
		expression = "ctr.selected_count"
	case "sent_count":
		expression = "ctr.sent_count"
	case "delivered_count":
		expression = "ctr.delivered_count"
	case "click_count":
		expression = "ctr.click_count"
	case "campaign_ctr":
		expression = "ctr.test_campaign_ctr"
	case "action_count":
		expression = "atr.action_count"
	case "eligible_delivered_count":
		expression = "atr.eligible_delivered_count"
	case "campaign_atr":
		expression = "atr.campaign_atr"
	default:
		return "", ErrInvalidCampaignTagPerformanceSort
	}
	return expression + " " + direction + " NULLS LAST, selected.tag_id ASC", nil
}

func applyCampaignTagPerformanceTagJoin(db *gorm.DB) *gorm.DB {
	return db.Joins(`LEFT JOIN tags AS tag ON tag.id = selected.tag_id`)
}

func applyCampaignTagPerformanceScoreJoin(db *gorm.DB) *gorm.DB {
	return db.Joins(`LEFT JOIN current_bundle_tag_scores AS scores
		ON scores.bundle_id = selected.bundle_id
		AND scores.tag_id = selected.tag_id`)
}

func applyCampaignTagPerformanceCTRJoin(db *gorm.DB, phase models.CampaignPhase) *gorm.DB {
	return db.Joins(`LEFT JOIN campaign_tag_test_performances AS ctr
		ON ctr.campaign_id = selected.campaign_id
		AND ctr.bundle_id = selected.bundle_id
		AND ctr.tag_id = selected.tag_id
		AND ctr.phase_type = ?`, phase)
}

func applyCampaignTagPerformanceATRJoin(db *gorm.DB) *gorm.DB {
	return db.Joins(`LEFT JOIN campaign_tag_action_metrics AS atr
		ON atr.bundle_id = selected.bundle_id
		AND atr.campaign_id = selected.campaign_id
		AND atr.tag_id = selected.tag_id`)
}

func applyCampaignTagPerformanceAttributionJoin(db *gorm.DB, campaignID, bundleID uint) *gorm.DB {
	return db.Joins(`LEFT JOIN (
		SELECT
			assigned_tag_id,
			COUNT(*) AS attributed_audience_count
		FROM campaign_audience_tag_attributions
		WHERE campaign_id = ?
			AND bundle_id = ?
		GROUP BY assigned_tag_id
	) AS attribution
		ON attribution.assigned_tag_id = selected.tag_id`, campaignID, bundleID)
}

func applyCampaignTagPerformanceFilters(db *gorm.DB, query CampaignTagPerformanceQuery) *gorm.DB {
	db = db.Where("selected.campaign_id = ? AND selected.bundle_id = ?", query.CampaignID, query.BundleID)
	if query.Search != "" {
		pattern := "%" + escapeLike(query.Search) + "%"
		db = db.Where(
			`(`+campaignTagPerformanceDisplayTitleExpr+` ILIKE ? ESCAPE '\'
			  OR COALESCE(tag.name, '') ILIKE ? ESCAPE '\')`,
			pattern,
			pattern,
		)
	}
	if query.Capacity != nil {
		db = db.Where(campaignTagPerformanceCapacityExpr+" > ?", *query.Capacity)
	}
	if query.MinBundlePersonaFitScore != nil {
		db = db.Where(campaignTagPerformanceFitExpr+" >= ?", *query.MinBundlePersonaFitScore)
	}
	if query.MinCampaignCTR != nil {
		db = db.Where("ctr.test_campaign_ctr >= ?", *query.MinCampaignCTR)
	}
	if query.MinCampaignATR != nil {
		db = db.Where("atr.campaign_atr >= ?", *query.MinCampaignATR)
	}
	return db
}

// countCampaignTagPerformanceQuery omits joins that cannot affect active
// filters. Every omitted join targets a primary or unique key on the right-hand
// table, so pruning it never changes the cardinality of campaign_selected_tags.
func (r *CampaignTagPerformanceRepositoryImpl) countCampaignTagPerformanceQuery(
	ctx context.Context,
	query CampaignTagPerformanceQuery,
) *gorm.DB {
	db := r.getDB(ctx).Table("campaign_selected_tags AS selected")
	if query.Search != "" || query.Capacity != nil {
		db = applyCampaignTagPerformanceTagJoin(db)
	}
	if query.MinBundlePersonaFitScore != nil {
		db = applyCampaignTagPerformanceScoreJoin(db)
	}
	if query.MinCampaignCTR != nil {
		db = applyCampaignTagPerformanceCTRJoin(db, query.PhaseType)
	}
	if query.MinCampaignATR != nil {
		db = applyCampaignTagPerformanceATRJoin(db)
	}
	return applyCampaignTagPerformanceFilters(db, query)
}

func (r *CampaignTagPerformanceRepositoryImpl) listCampaignTagPerformanceRowsQuery(
	ctx context.Context,
	query CampaignTagPerformanceQuery,
	order string,
) *gorm.DB {
	db := r.getDB(ctx).Table("campaign_selected_tags AS selected")
	db = applyCampaignTagPerformanceTagJoin(db)
	db = applyCampaignTagPerformanceScoreJoin(db)
	db = applyCampaignTagPerformanceCTRJoin(db, query.PhaseType)
	db = applyCampaignTagPerformanceATRJoin(db)
	db = applyCampaignTagPerformanceAttributionJoin(db, query.CampaignID, query.BundleID)
	db = applyCampaignTagPerformanceFilters(db, query)
	return db.Select(`selected.tag_id,
		` + campaignTagPerformanceDisplayTitleExpr + ` AS tag_display_title,
		` + campaignTagPerformanceCapacityExpr + ` AS tag_capacity,
		` + campaignTagPerformanceFitExpr + ` AS bundle_persona_fit_score,
		COALESCE(attribution.attributed_audience_count, 0) AS attributed_audience_count,
		ctr.selected_count,
		ctr.sent_count,
		ctr.delivered_count,
		ctr.click_count,
		ctr.test_campaign_ctr AS campaign_ctr,
		ctr.updated_at AS ctr_updated_at,
		atr.action_count,
		atr.eligible_delivered_count,
		atr.campaign_atr,
		atr.updated_at AS atr_updated_at`).
		Order(order)
}

func (r *CampaignTagPerformanceRepositoryImpl) ListCampaignTagPerformance(
	ctx context.Context,
	query CampaignTagPerformanceQuery,
) (rows []*models.CampaignTagPerformanceRow, total int64, err error) {
	if !query.PhaseType.Valid() {
		return nil, 0, fmt.Errorf("%w: %q", ErrInvalidCampaignTagPerformancePhase, query.PhaseType)
	}
	order, err := campaignTagPerformanceOrder(query.SortBy, query.SortDirection)
	if err != nil {
		return nil, 0, err
	}

	start := time.Now()
	defer func() {
		querylog.LogQuery("CampaignTagPerformance.ListCampaignTagPerformance", time.Since(start), err, "", "")
	}()

	if err = r.countCampaignTagPerformanceQuery(ctx, query).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows = make([]*models.CampaignTagPerformanceRow, 0)
	if total == 0 {
		return rows, 0, nil
	}

	rowsQuery := r.listCampaignTagPerformanceRowsQuery(ctx, query, order)
	if query.Limit > 0 {
		rowsQuery = rowsQuery.Limit(query.Limit)
	}
	if query.Offset > 0 {
		rowsQuery = rowsQuery.Offset(query.Offset)
	}
	if err = rowsQuery.Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

type campaignTagSelectionSummaryItem struct {
	TagID       uint  `gorm:"column:tag_id"`
	TagCapacity int64 `gorm:"column:tag_capacity"`
}

// campaignTagSelectionSummaryQuery projects each saved tag's snapshot-first
// capacity without filtering on tag activation or current bundle scores.
func campaignTagSelectionSummaryQuery(db *gorm.DB, bundleID, campaignID uint) *gorm.DB {
	return db.Table("campaign_selected_tags AS selected").
		Joins("LEFT JOIN tags AS tag ON tag.id = selected.tag_id").
		Select("selected.tag_id, COALESCE(selected.tag_audience_count_snapshot, tag.audience_count, 0) AS tag_capacity").
		Where("selected.campaign_id = ? AND selected.bundle_id = ?", campaignID, bundleID).
		Order("selected.selection_order ASC, selected.id ASC")
}

// SummarizeCampaignSelection returns every saved tag ID in persisted selection
// order together with the complete selection summary. Unlike the live catalog
// summary on CampaignSelectedTagRepository, it computes capacity from the same
// snapshot-first rule used by report rows so deactivated or unscored historical
// tags retain their recorded capacity.
func (r *CampaignTagPerformanceRepositoryImpl) SummarizeCampaignSelection(
	ctx context.Context,
	bundleID, campaignID uint,
) (selectedTagIDs []uint, summary *models.CampaignSelectedTagSummary, err error) {
	start := time.Now()
	defer func() {
		querylog.LogQuery("CampaignTagPerformance.SummarizeCampaignSelection", time.Since(start), err, "", "")
	}()

	items := make([]campaignTagSelectionSummaryItem, 0)
	err = campaignTagSelectionSummaryQuery(r.getDB(ctx), bundleID, campaignID).Scan(&items).Error
	if err != nil {
		return nil, nil, err
	}

	selectedTagIDs = make([]uint, 0, len(items))
	var rawCapacity int64
	for _, item := range items {
		selectedTagIDs = append(selectedTagIDs, item.TagID)
		rawCapacity += item.TagCapacity
	}
	summary = &models.CampaignSelectedTagSummary{
		SelectedTagCount:    int64(len(items)),
		SelectedRawCapacity: rawCapacity,
	}
	return selectedTagIDs, summary, nil
}
