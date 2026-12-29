//go:build campaign_demo

package repository

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// CampaignSimulation targets one existing campaign. Nil percentages vary per tag.
type CampaignSimulation struct {
	ID                 uint
	UUID               uuid.UUID
	Sends              int
	Delivery, CTR, ATR *float64
}

type SimulationResult struct {
	Source, Bundle, ID                     uint
	UUID                                   uuid.UUID
	Title, Platform                        string
	Phase                                  models.CampaignPhase
	Tags, Sent, Delivered, Clicks, Actions int
}

//go:embed campaign_simulation.sql
var simulationEvents string

// RequireCampaignSimulationEnvironment also protects direct callers of the demo build.
func RequireCampaignSimulationEnvironment() error {
	if os.Getenv("APP_ENV") != "development" || os.Getenv("EXTERNAL_SERVICES_MODE") != "mock" {
		return errors.New("campaign simulation requires APP_ENV=development and EXTERNAL_SERVICES_MODE=mock")
	}
	return nil
}

// SimulateCampaign creates reporting data only in the local demo build.
func SimulateCampaign(ctx context.Context, db *gorm.DB, opts CampaignSimulation, preview bool) (SimulationResult, error) {
	var result SimulationResult
	if err := RequireCampaignSimulationEnvironment(); err != nil {
		return result, err
	}
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var local bool
		if err := tx.Raw(`SELECT current_database() ~ '_development$'
            AND to_regclass('public.yamata_development_migrations') IS NOT NULL
            AND (inet_server_addr() IS NULL OR inet_server_addr() IN ('127.0.0.1','::1'))`).Scan(&local).Error; err != nil {
			return err
		}
		if !local {
			return errors.New("simulation requires a local _development database initialized by scripts/setup-development.sh")
		}
		if err := tx.Exec("SET LOCAL lock_timeout='5s'").Error; err != nil {
			return err
		}
		var source models.Campaign
		query := tx.Model(&models.Campaign{}).Select("id, bundle_id, phase, spec, num_audience, sample_size_per_tag")
		if !preview {
			query = query.Clauses(clause.Locking{Strength: "SHARE"})
		}
		if opts.ID != 0 {
			query = query.Where("id = ?", opts.ID)
		} else {
			query = query.Where("uuid = ?", opts.UUID)
		}
		if err := query.Take(&source).Error; err != nil {
			return fmt.Errorf("load campaign: %w", err)
		}
		if source.BundleID == nil || !source.Spec.UsesSmartTargeting() {
			return errors.New("select a Smart Targeting campaign with a bundle")
		}
		result.Source, result.Bundle, result.Phase = source.ID, *source.BundleID, source.Phase
		result.Platform = strings.ToLower(strings.TrimSpace(source.Spec.Platform))
		if result.Platform == "" {
			result.Platform = models.CampaignPlatformSMS
		}
		if !models.IsValidCampaignPlatform(result.Platform) {
			return errors.New("unsupported campaign platform")
		}
		if err := tx.Raw("SELECT count(*) FROM campaign_selected_tags WHERE campaign_id=? AND bundle_id=?", source.ID, result.Bundle).Scan(&result.Tags).Error; err != nil {
			return err
		}
		if result.Tags == 0 {
			return errors.New("save the campaign's tag selection before simulation")
		}
		result.Sent = opts.Sends
		if result.Sent == 0 {
			result.Sent = result.Tags * 100
			if source.NumAudience != nil && *source.NumAudience > 0 {
				result.Sent = int(*source.NumAudience)
			} else if source.Phase == models.CampaignPhaseTest && source.SampleSizePerTag != nil && *source.SampleSizePerTag > 0 {
				result.Sent = int(*source.SampleSizePerTag) * result.Tags
			}
		}
		if result.Sent < 1 || result.Sent > 1000000 {
			return errors.New("choose --sends between 1 and 1000000 for this local simulation")
		}
		if preview {
			return nil
		}

		if err := tx.Exec("SELECT id FROM bundles WHERE id=? FOR UPDATE", result.Bundle).Error; err != nil {
			return err
		}
		result.UUID = uuid.New()
		title := "Campaign"
		if source.Spec.Title != nil {
			title = *source.Spec.Title
		}
		result.Title = fmt.Sprintf("Demo %s | %.220s", result.UUID.String()[:8], title)
		row := tx.Raw(`INSERT INTO campaigns (uuid, customer_id, status, spec, bundle_id, phase, num_audience, sample_size_per_tag, created_at)
            SELECT ?,customer_id,'executed',spec || jsonb_build_object('title',?::text,'platform',?::text,
                'schedule_at',now()-interval '1 hour','adlink','https://example.invalid/simulation'),
                bundle_id,phase,?,sample_size_per_tag,now()-interval '1 hour'
            FROM campaigns WHERE id=?
            RETURNING id`, result.UUID, result.Title, result.Platform, result.Sent, source.ID)
		if err := row.Row().Scan(&result.ID); err != nil {
			return fmt.Errorf("copy campaign: %w", err)
		}
		copied := tx.Exec(`INSERT INTO campaign_selected_tags (campaign_id,bundle_id,tag_id,selection_order,
                bundle_persona_fit_score_snapshot,tag_display_title_snapshot,tag_audience_count_snapshot,selected_by_customer_id)
            SELECT ?,bundle_id,tag_id,selection_order,bundle_persona_fit_score_snapshot,
                tag_display_title_snapshot,tag_audience_count_snapshot,selected_by_customer_id
            FROM campaign_selected_tags WHERE campaign_id=? AND bundle_id=?`, result.ID, source.ID, result.Bundle)
		if copied.Error != nil {
			return copied.Error
		}
		if copied.RowsAffected != int64(result.Tags) {
			return errors.New("selection changed during simulation, retry")
		}
		params, err := json.Marshal(map[string]any{"id": result.ID, "delivery": opts.Delivery, "ctr": opts.CTR, "atr": opts.ATR})
		if err != nil {
			return err
		}
		if err := tx.Exec("SELECT set_config('demo.simulation', ?, true)", string(params)).Error; err != nil {
			return err
		}
		if err := tx.Exec(simulationEvents).Error; err != nil {
			return fmt.Errorf("simulate events: %w", err)
		}
		if err := refreshSimulationReports(tx, result); err != nil {
			return err
		}
		return tx.Raw(`SELECT sum(ctr.delivered_count), sum(ctr.click_count), coalesce(sum(atr.action_count),0)
            FROM campaign_tag_test_performances ctr
            LEFT JOIN campaign_tag_action_metrics atr USING (campaign_id, bundle_id, tag_id)
            WHERE ctr.campaign_id = ?`, result.ID).Row().Scan(&result.Delivered, &result.Clicks, &result.Actions)
	})
	return result, err
}

func refreshSimulationReports(tx *gorm.DB, result SimulationResult) error {
	at := time.Now().UTC()
	query, err := recomputeCampaignTagPerformanceSQLForPlatform(result.Platform)
	if err != nil {
		return err
	}
	if err := tx.Exec(query, recomputeCampaignTagPerformanceArgs(result.ID, result.Phase, at)...).Error; err != nil {
		return err
	}
	if err := tx.Exec(`INSERT INTO campaign_tag_test_reports
        (campaign_id,bundle_id,status,calculation_version,attempt_count,started_at,finished_at,last_calculated_click_id)
        SELECT ?,?,'prepared',?,1,?,?,COALESCE(max(id),0) FROM short_link_clicks WHERE campaign_id=?`,
		result.ID, result.Bundle, models.TagTestPerformanceCalculationVersion, at, at, result.ID).Error; err != nil {
		return err
	}
	if err := tx.Exec("SELECT pg_advisory_xact_lock(845171, ?::integer)", result.Bundle).Error; err != nil {
		return err
	}
	if err := refreshTagTestPhaseSummary(tx, result.Bundle, at); err != nil {
		return err
	}
	if err := refreshTagOverallPerformanceSummary(tx, result.Bundle, at); err != nil {
		return err
	}
	if err := refreshBundleActionMetrics(tx, result.Bundle, at); err != nil {
		return err
	}
	return tx.Exec("UPDATE bundles SET action_data_updated_at=?, updated_at=? WHERE id=?", at, at, result.Bundle).Error
}
