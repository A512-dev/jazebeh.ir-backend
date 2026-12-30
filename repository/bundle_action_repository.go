package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/internal/querylog"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/utils"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// BundleActionRepository owns action-file state and the Bundle-scoped ATR
// read models. All expensive work is claimed by a worker; handlers never
// parse spreadsheets or aggregate delivery histories.
type BundleActionRepository interface {
	Create(context.Context, *models.BundleActionFile) error
	ByID(context.Context, int64) (*models.BundleActionFile, error)
	List(context.Context, uint, int, int) ([]*models.BundleActionFile, int64, error)
	RequestDelete(context.Context, int64, uint, time.Time) error
	PromotePending(context.Context, int64, string, time.Time) error
	DiscardStaged(context.Context, int64) (bool, error)
	ClaimPending(context.Context, int, time.Time, time.Time) ([]*models.BundleActionFile, error)
	StoreUIDsAndResult(context.Context, int64, uint, time.Time, []string, int64, int64, int64, time.Time) error
	Complete(context.Context, int64, time.Time, time.Time) error
	Fail(context.Context, int64, time.Time, time.Time, string, string) error
	Summary(context.Context, uint) (*models.BundleActionSummary, error)
	SummariesByBundleIDs(context.Context, []uint) ([]*models.BundleActionSummary, error)
	CampaignMetric(context.Context, uint, uint) (*models.BundleActionCampaignMetric, error)
	TagMetrics(context.Context, uint) ([]*models.BundleActionTagMetric, error)
	ActiveUIDSet(context.Context, uint, []string) (map[string]bool, error)
}

// ErrBundleActionFileLeaseLost means that the worker no longer owns the action
// file. Callers must not publish any more work for that claim.
var ErrBundleActionFileLeaseLost = errors.New("bundle action file lease lost")

// ErrBundleActionFileNotStaged means an upload could not be promoted or
// discarded because it is no longer in the non-claimable staging state.
var ErrBundleActionFileNotStaged = errors.New("bundle action file is not staged")

type BundleActionRepositoryImpl struct{ db *gorm.DB }

func NewBundleActionRepository(db *gorm.DB) BundleActionRepository {
	return &BundleActionRepositoryImpl{db: db}
}
func (r *BundleActionRepositoryImpl) getDB(ctx context.Context) *gorm.DB {
	if tx, ok := ctx.Value(TxContextKey).(*gorm.DB); ok && tx != nil {
		return tx.WithContext(ctx)
	}
	return r.db.WithContext(ctx)
}

func (r *BundleActionRepositoryImpl) Create(ctx context.Context, row *models.BundleActionFile) error {
	return r.getDB(ctx).Create(row).Error
}
func (r *BundleActionRepositoryImpl) ByID(ctx context.Context, id int64) (*models.BundleActionFile, error) {
	var row models.BundleActionFile
	if err := r.getDB(ctx).First(&row, id).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *BundleActionRepositoryImpl) List(
	ctx context.Context,
	bundleID uint,
	limit, offset int,
) ([]*models.BundleActionFile, int64, error) {
	db := r.getDB(ctx).Where("bundle_id = ?", bundleID)
	var n int64
	if err := db.Model(&models.BundleActionFile{}).Count(&n).Error; err != nil {
		return nil, 0, err
	}
	var rows []*models.BundleActionFile
	// The API contract is newest uploaded file first. Keep ID as a tie-breaker
	// so offset pagination remains deterministic when uploads share a timestamp.
	err := db.Order("created_at DESC, id DESC").Limit(limit).Offset(offset).Find(&rows).Error
	return rows, n, err
}
func (r *BundleActionRepositoryImpl) RequestDelete(ctx context.Context, id int64, customerID uint, at time.Time) error {
	return r.getDB(ctx).
		Model(&models.BundleActionFile{}).
		Where("id = ? AND status = ?", id, models.BundleActionFileProcessed).
		Updates(map[string]any{"status": models.BundleActionFileDeletePending, "deleted_by_customer_id": customerID, "updated_at": at}).
		Error
}

// PromotePending makes an action file claimable only after its storage path is
// durable. Updating the status and path in one statement prevents a worker from
// ever claiming a placeholder path.
func (r *BundleActionRepositoryImpl) PromotePending(ctx context.Context, id int64, storagePath string, at time.Time) error {
	result := r.getDB(ctx).
		Model(&models.BundleActionFile{}).
		Where("id = ? AND status = ?", id, models.BundleActionFileStaging).
		Updates(map[string]any{"status": models.BundleActionFilePending, "storage_path": storagePath, "updated_at": at})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrBundleActionFileNotStaged
	}
	return nil
}

// DiscardStaged removes an upload row only while it remains non-claimable. The
// boolean reports whether the caller may safely remove its corresponding file.
func (r *BundleActionRepositoryImpl) DiscardStaged(ctx context.Context, id int64) (bool, error) {
	result := r.getDB(ctx).
		Where("id = ? AND status = ?", id, models.BundleActionFileStaging).
		Delete(&models.BundleActionFile{})
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

func (r *BundleActionRepositoryImpl) ClaimPending(ctx context.Context, limit int, stale, at time.Time) ([]*models.BundleActionFile, error) {
	if limit < 1 {
		limit = 1
	}
	// PostgreSQL stores timestamps at microsecond precision. The worker uses
	// this timestamp to verify that it still owns the persisted lease.
	at = at.Truncate(time.Microsecond)
	var out []*models.BundleActionFile
	start := time.Now()
	err := r.getDB(ctx).Transaction(func(tx *gorm.DB) error {
		var rows []*models.BundleActionFile
		// Only one file per Bundle may be claimed at a time. Completion locks the
		// Bundle while publishing its metrics, so parallel same-Bundle workers
		// otherwise spend their deadline waiting and then retry as stale work.
		if err := tx.Raw(`
WITH candidates AS MATERIALIZED (
    SELECT DISTINCT ON (bundle_id) id
    FROM bundle_action_files
    WHERE status IN ? OR (status = ? AND started_at < ?)
    ORDER BY bundle_id, created_at, id
)
SELECT f.*
FROM bundle_action_files AS f
JOIN candidates AS c ON c.id = f.id
ORDER BY f.created_at, f.id
LIMIT ?
FOR UPDATE OF f SKIP LOCKED`, []models.BundleActionFileStatus{models.BundleActionFilePending, models.BundleActionFileDeletePending}, models.BundleActionFileProcessing, stale, limit).Scan(&rows).Error; err != nil {
			return err
		}
		for _, row := range rows {
			next := models.BundleActionFileProcessing
			if row.Status == models.BundleActionFileDeletePending {
				next = models.BundleActionFileDeletePending
			}
			if err := tx.Model(&models.BundleActionFile{}).Where("id=?", row.ID).Updates(map[string]any{"status": next, "started_at": at, "updated_at": at, "error_code": nil, "error_message": nil}).Error; err != nil {
				return err
			}
			row.Status = next
			row.StartedAt = &at
			out = append(out, row)
		}
		return nil
	})
	querylog.LogQuery("BundleAction.ClaimPending", time.Since(start), err, "", "")
	return out, err
}

// StoreUIDsAndResult persists the syntactically valid UID set and resolves its
// per-file diagnostics in the same transaction.  These snapshots explain the
// result of this upload; live ATRs continue to be derived from current source
// data when the file is completed.
//
// It first replaces this file's stored UIDs, inserting the supplied unique,
// syntactically valid UIDs in batches of 1,000 with a pending validation status.
// It then executes two SQL statements: resolveUIDs classifies each UID, and
// updateResult saves the file-level summary counts.
//
// The resolveUIDs statement uses WITH resolved AS (...) to build an intermediate
// result for every UID belonging to this file. For each UID, it finds audience
// membership within the same Bundle, follows that membership to its audience
// selection and campaign, finds its assigned tag, and checks for a fully
// delivered message. LEFT JOIN LATERAL performs the membership lookup using the
// current UID row; the LEFT JOINs preserve UIDs with missing membership, campaign,
// or tag data so those failures can be classified.
//
// The CASE expression assigns the first matching status, in this order:
//   - outside_bundle: no campaign can be resolved through membership in this Bundle.
//   - unassigned_tag: a campaign was found, but no assigned tag exists.
//   - missing_delivery: a campaign and tag exist, but no qualifying fully delivered
//     message exists.
//   - eligible: all checks passed.
//
// The delivery check searches SMS, Bale, Rubika, and Splus. A qualifying delivery
// must belong to a current processed campaign (p.is_current), the resolved
// campaign and audience selection, and the audience's phone number. Its status
// must have total_parts > 0 and total_parts = total_delivered_parts, meaning every
// part was delivered. UNION ALL combines matches across channels; NOT EXISTS
// means none of the four channels has a qualifying delivery. One qualifying
// delivery on any channel is sufficient. UPDATE ... FROM resolved then writes
// the campaign, assigned tag, phase, and validation status back to each UID row.
//
// The updateResult statement saves the parser counts (total rows, unique valid
// UIDs, duplicates within the upload, and invalid UIDs), new and duplicate UID
// counts across files, and counts for each of the four validation statuses.
// A UID is new when it is absent from every other processed file in the same
// Bundle; it is a duplicate across files when it appears in at least one such
// file. These checks exclude this file and consider only files with processed
// status. Newness and eligibility are independent: a new UID may be outside the
// Bundle, and an eligible UID may already appear in another file. The new and
// duplicate counts do not filter by validation status.
//
// Before changing any UIDs, this function locks and verifies the file's exact
// processing lease (started_at). Any worker whose lease was reclaimed returns
// ErrBundleActionFileLeaseLost without touching the UID snapshot. Complete is
// called afterward by the business flow to mark the file complete and publish
// live metrics.
func (r *BundleActionRepositoryImpl) StoreUIDsAndResult(
	ctx context.Context,
	fileID int64,
	bundleID uint,
	leaseStartedAt time.Time,
	uids []string,
	total, duplicates, invalid int64,
	at time.Time,
) (err error) {
	start := time.Now()
	defer func() { querylog.LogQuery("BundleAction.StoreUIDsAndResult", time.Since(start), err, "", "") }()
	return r.getDB(ctx).Transaction(func(tx *gorm.DB) error {
		var file models.BundleActionFile
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND status = ? AND started_at = ?", fileID, models.BundleActionFileProcessing, leaseStartedAt).
			First(&file).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrBundleActionFileLeaseLost
		}
		if err != nil {
			return err
		}
		if err := tx.Where("bundle_action_file_id = ?", fileID).Delete(&models.BundleActionFileUID{}).Error; err != nil {
			return err
		}
		for start := 0; start < len(uids); start += 1000 {
			end := start + 1000
			if end > len(uids) {
				end = len(uids)
			}
			rows := make([]models.BundleActionFileUID, 0, end-start)
			for _, uid := range uids[start:end] {
				rows = append(rows, models.BundleActionFileUID{
					BundleActionFileID: fileID,
					BundleID:           bundleID,
					UID:                uid,
					ValidationStatus:   "pending",
					CreatedAt:          at,
				})
			}
			if len(rows) > 0 {
				if err := tx.Create(&rows).Error; err != nil {
					return err
				}
			}
		}

		// The lateral lookup ensures that a UID is resolved only inside this
		// Bundle.  The bundle-member uniqueness constraint makes this one row.
		const resolveUIDs = `
WITH resolved AS (
    SELECT u.id,
           c.id AS campaign_id,
           attr.assigned_tag_id,
           c.phase AS phase_type,
           CASE
             WHEN c.id IS NULL THEN 'outside_bundle'
             WHEN attr.assigned_tag_id IS NULL THEN 'unassigned_tag'
             WHEN NOT EXISTS (
                 SELECT 1
                 FROM processed_campaigns p
                 JOIN sent_sms x ON x.processed_campaign_id=p.id
                 JOIN sms_status_results st ON st.processed_campaign_id=x.processed_campaign_id AND st.tracking_id=x.tracking_id
                 WHERE p.is_current AND p.campaign_id=c.id AND p.bundle_audience_selection_id=s.id
                   AND x.phone_number=a.phone_number AND st.total_parts>0 AND st.total_parts=st.total_delivered_parts
                 UNION ALL
                 SELECT 1 FROM processed_campaigns p JOIN sent_bale_messages x ON x.processed_campaign_id=p.id JOIN bale_status_results st ON st.processed_campaign_id=x.processed_campaign_id AND st.tracking_id=x.tracking_id
                 WHERE p.is_current AND p.campaign_id=c.id AND p.bundle_audience_selection_id=s.id
                   AND x.phone_number=a.phone_number AND st.total_parts>0 AND st.total_parts=st.total_delivered_parts
                 UNION ALL
                 SELECT 1 FROM processed_campaigns p JOIN sent_rubika_messages x ON x.processed_campaign_id=p.id JOIN rubika_status_results st ON st.processed_campaign_id=x.processed_campaign_id AND st.tracking_id=x.tracking_id
                 WHERE p.is_current AND p.campaign_id=c.id AND p.bundle_audience_selection_id=s.id
                   AND x.phone_number=a.phone_number AND st.total_parts>0 AND st.total_parts=st.total_delivered_parts
                 UNION ALL
                 SELECT 1 FROM processed_campaigns p JOIN sent_splus_messages x ON x.processed_campaign_id=p.id JOIN splus_status_results st ON st.processed_campaign_id=x.processed_campaign_id AND st.tracking_id=x.tracking_id
                 WHERE p.is_current AND p.campaign_id=c.id AND p.bundle_audience_selection_id=s.id
                   AND x.phone_number=a.phone_number AND st.total_parts>0 AND st.total_parts=st.total_delivered_parts
             ) THEN 'missing_delivery'
             ELSE 'eligible'
           END AS validation_status
    FROM bundle_action_file_uids u
    LEFT JOIN LATERAL (
        SELECT m.selection_id, m.audience_id
        FROM bundle_audience_selection_members m
        JOIN audience_profiles a0 ON a0.id=m.audience_id
        WHERE m.bundle_id=u.bundle_id AND a0.uid=u.uid
        LIMIT 1
    ) member ON TRUE
    LEFT JOIN bundle_audience_selections s ON s.id=member.selection_id AND s.bundle_id=u.bundle_id
    LEFT JOIN campaigns c ON c.id=s.campaign_id AND c.bundle_id=u.bundle_id
    LEFT JOIN audience_profiles a ON a.id=member.audience_id
    LEFT JOIN campaign_audience_tag_attributions attr
      ON attr.campaign_id=c.id AND attr.bundle_id=u.bundle_id AND attr.audience_id=a.id
    WHERE u.bundle_action_file_id=?
)
UPDATE bundle_action_file_uids u
SET campaign_id=resolved.campaign_id,
    assigned_tag_id=resolved.assigned_tag_id,
    phase_type=resolved.phase_type,
    validation_status=resolved.validation_status
FROM resolved
WHERE u.id=resolved.id`
		if err := tx.Exec(resolveUIDs, fileID).Error; err != nil {
			return err
		}

		const updateResult = `
UPDATE bundle_action_files f
SET total_row_count=?,
    unique_uid_count=?,
    duplicate_in_file_count=?,
    invalid_uid_count=?,
    new_action_uid_count=(
      SELECT COUNT(*) FROM bundle_action_file_uids u
      WHERE u.bundle_action_file_id=f.id
        AND NOT EXISTS (
          SELECT 1 FROM bundle_action_file_uids other_u
          JOIN bundle_action_files other_f ON other_f.id=other_u.bundle_action_file_id
          WHERE other_f.bundle_id=f.bundle_id AND other_f.status='processed'
            AND other_f.id<>f.id AND other_u.uid=u.uid
        )
    ),
    duplicate_in_other_files_count=(
      SELECT COUNT(*) FROM bundle_action_file_uids u
      WHERE u.bundle_action_file_id=f.id
        AND EXISTS (
          SELECT 1 FROM bundle_action_file_uids other_u
          JOIN bundle_action_files other_f ON other_f.id=other_u.bundle_action_file_id
          WHERE other_f.bundle_id=f.bundle_id AND other_f.status='processed'
            AND other_f.id<>f.id AND other_u.uid=u.uid
        )
    ),
    outside_bundle_count=(SELECT COUNT(*) FROM bundle_action_file_uids WHERE bundle_action_file_id=f.id AND validation_status='outside_bundle'),
    unassigned_tag_count=(SELECT COUNT(*) FROM bundle_action_file_uids WHERE bundle_action_file_id=f.id AND validation_status='unassigned_tag'),
    missing_delivery_count=(SELECT COUNT(*) FROM bundle_action_file_uids WHERE bundle_action_file_id=f.id AND validation_status='missing_delivery'),
    eligible_action_uid_count=(SELECT COUNT(*) FROM bundle_action_file_uids WHERE bundle_action_file_id=f.id AND validation_status='eligible'),
    updated_at=?
WHERE f.id=? AND f.status='processing' AND f.started_at=?`
		queryStart := time.Now()
		result := tx.Exec(updateResult, total, len(uids), duplicates, invalid, at, fileID, leaseStartedAt)
		querylog.LogQuery("BundleAction.UpdateUploadCounts", time.Since(queryStart), result.Error, "", updateResult)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrBundleActionFileLeaseLost
		}
		return nil
	})
}
func (r *BundleActionRepositoryImpl) Fail(ctx context.Context, id int64, leaseStartedAt, at time.Time, code, message string) error {
	if len(code) > 64 {
		code = code[:64]
	}
	if len(message) > 255 {
		message = message[:255]
	}
	result := r.getDB(ctx).
		Model(&models.BundleActionFile{}).
		Where("id=? AND status=? AND started_at=?", id, models.BundleActionFileProcessing, leaseStartedAt).
		Updates(map[string]any{"status": models.BundleActionFileFailed, "processed_at": at, "error_code": code, "error_message": message, "updated_at": at})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrBundleActionFileLeaseLost
	}
	return nil
}

func (r *BundleActionRepositoryImpl) Complete(ctx context.Context, id int64, leaseStartedAt, at time.Time) (err error) {
	start := time.Now()
	defer func() { querylog.LogQuery("BundleAction.Complete", time.Since(start), err, "", "") }()
	return r.getDB(ctx).Transaction(func(tx *gorm.DB) error {
		var file models.BundleActionFile
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND started_at = ? AND status IN ?", id, leaseStartedAt, []models.BundleActionFileStatus{models.BundleActionFileProcessing, models.BundleActionFileDeletePending}).
			First(&file).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrBundleActionFileLeaseLost
		}
		if err != nil {
			return err
		}
		// Refresh replaces every metric row for this Bundle.  Two files in the
		// same Bundle may finish concurrently, so serialize the whole transition
		// on the Bundle row; a file-row lock alone cannot prevent one refresh from
		// publishing a snapshot that omits the other's uncommitted completion.
		if err := tx.Exec("SELECT id FROM bundles WHERE id = ? FOR UPDATE", file.BundleID).Error; err != nil {
			return err
		}
		if file.Status == models.BundleActionFileDeletePending {
			result := tx.Model(&models.BundleActionFile{}).Where("id=? AND status=? AND started_at=?", id, models.BundleActionFileDeletePending, leaseStartedAt).Updates(map[string]any{"status": models.BundleActionFileDeleted, "deleted_at": at, "processed_at": at, "updated_at": at})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return ErrBundleActionFileLeaseLost
			}
		} else if file.Status == models.BundleActionFileProcessing {
			result := tx.Model(&models.BundleActionFile{}).Where("id=? AND status=? AND started_at=?", id, models.BundleActionFileProcessing, leaseStartedAt).Updates(map[string]any{"status": models.BundleActionFileProcessed, "processed_at": at, "updated_at": at})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return ErrBundleActionFileLeaseLost
			}
		} else {
			return ErrBundleActionFileLeaseLost
		}
		if err := refreshBundleActionMetrics(tx, file.BundleID, at); err != nil {
			return err
		}
		return tx.Model(&models.Bundle{}).
			Where("id=?", file.BundleID).
			Updates(map[string]any{"action_data_updated_at": at, "updated_at": at}).
			Error
	})
}

// bundleActionEligibleAudienceSQL intentionally joins immutable selection and tag
// attribution rows. It never consults audience_profiles.tags, which are live
// mutable profile metadata rather than historical campaign attribution.
const bundleActionEligibleAudienceSQL = `
WITH active_actions AS (
 SELECT DISTINCT uid FROM bundle_action_file_uids u JOIN bundle_action_files f ON f.id=u.bundle_action_file_id WHERE f.bundle_id=? AND f.status='processed'
), eligible AS (
 SELECT DISTINCT c.id campaign_id, a.id audience_id, a.uid, attr.assigned_tag_id tag_id, c.phase
 FROM bundle_audience_selection_members m
 JOIN bundle_audience_selections s ON s.id=m.selection_id AND s.bundle_id=m.bundle_id
 JOIN campaigns c ON c.id=s.campaign_id AND c.bundle_id=m.bundle_id
 JOIN audience_profiles a ON a.id=m.audience_id
 JOIN campaign_audience_tag_attributions attr ON attr.campaign_id=c.id AND attr.bundle_id=m.bundle_id AND attr.audience_id=a.id
 WHERE m.bundle_id=? AND EXISTS (
   SELECT 1 FROM processed_campaigns p JOIN sent_sms x ON x.processed_campaign_id=p.id JOIN sms_status_results st ON st.processed_campaign_id=x.processed_campaign_id AND st.tracking_id=x.tracking_id WHERE p.is_current AND p.campaign_id=c.id AND p.bundle_audience_selection_id=s.id AND x.phone_number=a.phone_number AND st.total_parts>0 AND st.total_parts=st.total_delivered_parts
   UNION ALL SELECT 1 FROM processed_campaigns p JOIN sent_bale_messages x ON x.processed_campaign_id=p.id JOIN bale_status_results st ON st.processed_campaign_id=x.processed_campaign_id AND st.tracking_id=x.tracking_id WHERE p.is_current AND p.campaign_id=c.id AND p.bundle_audience_selection_id=s.id AND x.phone_number=a.phone_number AND st.total_parts>0 AND st.total_parts=st.total_delivered_parts
   UNION ALL SELECT 1 FROM processed_campaigns p JOIN sent_rubika_messages x ON x.processed_campaign_id=p.id JOIN rubika_status_results st ON st.processed_campaign_id=x.processed_campaign_id AND st.tracking_id=x.tracking_id WHERE p.is_current AND p.campaign_id=c.id AND p.bundle_audience_selection_id=s.id AND x.phone_number=a.phone_number AND st.total_parts>0 AND st.total_parts=st.total_delivered_parts
   UNION ALL SELECT 1 FROM processed_campaigns p JOIN sent_splus_messages x ON x.processed_campaign_id=p.id JOIN splus_status_results st ON st.processed_campaign_id=x.processed_campaign_id AND st.tracking_id=x.tracking_id WHERE p.is_current AND p.campaign_id=c.id AND p.bundle_audience_selection_id=s.id AND x.phone_number=a.phone_number AND st.total_parts>0 AND st.total_parts=st.total_delivered_parts
 )
), marked AS (SELECT e.*, EXISTS(SELECT 1 FROM active_actions ac WHERE ac.uid=e.uid) action FROM eligible e)`

func refreshBundleActionMetrics(tx *gorm.DB, bundleID uint, at time.Time) error {
	start := time.Now()
	active, err := queryExists(tx.Model(&models.BundleActionFile{}).
		Where("bundle_id=? AND status=?", bundleID, models.BundleActionFileProcessed))
	querylog.LogQuery("BundleAction.HasProcessedFiles", time.Since(start), err, "", "")
	if err != nil {
		return err
	}
	if err := tx.Where("bundle_id=?", bundleID).Delete(&models.BundleActionCampaignMetric{}).Error; err != nil {
		return err
	}
	if err := tx.Where("bundle_id=?", bundleID).Delete(&models.BundleActionTagMetric{}).Error; err != nil {
		return err
	}
	// Campaign-tag metrics are published by the same refresh, so they must be
	// cleared before the no-active-files branch. Otherwise deleting or replacing
	// the last processed file would leave stale campaign-tag rows behind.
	if err := deleteCampaignTagActionMetrics(tx, bundleID); err != nil {
		return err
	}
	if !active {
		return tx.Exec(
			`INSERT INTO bundle_action_summaries(bundle_id,has_active_action_files,action_count,eligible_delivered_count,updated_at) VALUES (?,false,0,0,?) ON CONFLICT(bundle_id) DO UPDATE SET has_active_action_files=false,action_count=0,eligible_delivered_count=0,updated_at=EXCLUDED.updated_at`,
			bundleID,
			at,
		).Error
	}
	// Group eligible recipients once, before publishing any of the four reports.
	// The temporary table contains one row per campaign, tag and phase.
	if err := tx.Exec(`CREATE TEMP TABLE bundle_action_eligible_counts ON COMMIT DROP AS `+bundleActionEligibleAudienceSQL+`
SELECT campaign_id, tag_id, phase, COUNT(*) FILTER (WHERE action) AS action_count,
       COUNT(*) AS eligible_delivered_count
FROM marked GROUP BY campaign_id, tag_id, phase`, bundleID, bundleID).Error; err != nil {
		return fmt.Errorf("aggregate eligible action audience: %w", err)
	}
	if err := tx.Exec(`INSERT INTO bundle_action_campaign_metrics(bundle_id,campaign_id,action_count,eligible_delivered_count,updated_at) SELECT ?,campaign_id,SUM(action_count),SUM(eligible_delivered_count),? FROM bundle_action_eligible_counts GROUP BY campaign_id`, bundleID, at).Error; err != nil {
		return fmt.Errorf("refresh campaign atr: %w", err)
	}
	if err := tx.Exec(`INSERT INTO bundle_action_tag_metrics(bundle_id,tag_id,test_action_count,test_eligible_delivered_count,overall_action_count,overall_eligible_delivered_count,updated_at) SELECT ?,tag_id,COALESCE(SUM(action_count) FILTER(WHERE phase='test'),0),COALESCE(SUM(eligible_delivered_count) FILTER(WHERE phase='test'),0),SUM(action_count),SUM(eligible_delivered_count),? FROM bundle_action_eligible_counts GROUP BY tag_id`, bundleID, at).Error; err != nil {
		return fmt.Errorf("refresh tag atr: %w", err)
	}
	if err := insertCampaignTagActionMetrics(tx, bundleID, at); err != nil {
		return err
	}
	return tx.Exec(
		`INSERT INTO bundle_action_summaries(bundle_id,has_active_action_files,action_count,eligible_delivered_count,updated_at) SELECT ?,true,COALESCE(SUM(action_count),0),COALESCE(SUM(eligible_delivered_count),0),? FROM bundle_action_eligible_counts ON CONFLICT(bundle_id) DO UPDATE SET has_active_action_files=true,action_count=EXCLUDED.action_count,eligible_delivered_count=EXCLUDED.eligible_delivered_count,updated_at=EXCLUDED.updated_at`,
		bundleID,
		at,
	).Error
}

// deleteCampaignTagActionMetrics removes every campaign-tag row of one bundle.
// The refresh rebuilds the complete bundle snapshot, so a partial delete would
// publish a mixture of two refreshes.
func deleteCampaignTagActionMetrics(tx *gorm.DB, bundleID uint) error {
	if err := tx.Where("bundle_id=?", bundleID).Delete(&models.CampaignTagActionMetric{}).Error; err != nil {
		return fmt.Errorf("clear campaign tag atr: %w", err)
	}
	return nil
}

// insertCampaignTagActionMetrics rolls up the grouped eligible counts for
// smart-targeting campaigns. campaign_atr is a
// stored generated column and is never written here.
func insertCampaignTagActionMetrics(tx *gorm.DB, bundleID uint, at time.Time) error {
	if err := tx.Exec(
		`INSERT INTO campaign_tag_action_metrics(bundle_id,campaign_id,tag_id,action_count,eligible_delivered_count,updated_at) SELECT ?,eligible.campaign_id,eligible.tag_id,SUM(eligible.action_count),SUM(eligible.eligible_delivered_count),? FROM bundle_action_eligible_counts eligible JOIN campaigns c ON c.id=eligible.campaign_id WHERE LOWER(BTRIM(COALESCE(c.spec->>'audience_targeting_method', ''))) = 'smart_targeting' GROUP BY eligible.campaign_id,eligible.tag_id`,
		bundleID,
		at,
	).Error; err != nil {
		return fmt.Errorf("refresh campaign tag atr: %w", err)
	}
	return nil
}

// SummariesByBundleIDs reads the stored action summaries for a page of bundles.
func (r *BundleActionRepositoryImpl) SummariesByBundleIDs(ctx context.Context, bundleIDs []uint) ([]*models.BundleActionSummary, error) {
	if len(bundleIDs) == 0 {
		return nil, nil
	}
	var rows []*models.BundleActionSummary
	start := time.Now()
	err := r.getDB(ctx).Where("bundle_id IN ?", bundleIDs).Find(&rows).Error
	querylog.LogQuery("BundleAction.SummariesByBundleIDs", time.Since(start), err, "", "")
	return rows, err
}

func (r *BundleActionRepositoryImpl) Summary(ctx context.Context, bundleID uint) (*models.BundleActionSummary, error) {
	var x models.BundleActionSummary
	err := r.getDB(ctx).Where("bundle_id=?", bundleID).First(&x).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &models.BundleActionSummary{BundleID: bundleID}, nil
	}
	return &x, err
}

func (r *BundleActionRepositoryImpl) CampaignMetric(
	ctx context.Context,
	bundleID, campaignID uint,
) (*models.BundleActionCampaignMetric, error) {
	var x models.BundleActionCampaignMetric
	err := r.getDB(ctx).Where("bundle_id=? AND campaign_id=?", bundleID, campaignID).First(&x).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &models.BundleActionCampaignMetric{BundleID: bundleID, CampaignID: campaignID}, nil
	}
	return &x, err
}
func (r *BundleActionRepositoryImpl) TagMetrics(ctx context.Context, bundleID uint) ([]*models.BundleActionTagMetric, error) {
	var x []*models.BundleActionTagMetric
	return x, r.getDB(ctx).
		Table("bundle_action_tag_metrics AS metric").
		Select("metric.*, tags.display_title AS tag_display_name").
		Joins("JOIN tags ON tags.id = metric.tag_id").
		Where("metric.bundle_id=?", bundleID).
		Order("metric.tag_id").
		Find(&x).Error
}
func (r *BundleActionRepositoryImpl) ActiveUIDSet(ctx context.Context, bundleID uint, uids []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(uids) == 0 {
		return out, nil
	}
	var found []string
	start := time.Now()
	err := r.getDB(ctx).
		Table("bundle_action_file_uids u").
		Select("DISTINCT u.uid").
		Joins("JOIN bundle_action_files f ON f.id=u.bundle_action_file_id").
		Where("u.bundle_id=? AND f.status=? AND u.uid IN ?", bundleID, models.BundleActionFileProcessed, uids).
		Scan(&found).
		Error
	querylog.LogQuery("BundleAction.ActiveUIDSet", time.Since(start), err, "", "")
	for _, uid := range found {
		out[uid] = true
	}
	return out, err
}

var _ = utils.UTCNow
