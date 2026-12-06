package scheduler

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
	"github.com/lib/pq"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Set YAMATA_PAYAM_STATUS_TEST_DSN to an isolated PostgreSQL database.
// All test tables are temporary and restricted to this connection.
func TestPayamStatusProgressPostgres(t *testing.T) {
	dsn := os.Getenv("YAMATA_PAYAM_STATUS_TEST_DSN")
	if dsn == "" {
		t.Skip("YAMATA_PAYAM_STATUS_TEST_DSN is not set")
	}
	for _, failCommit := range []bool{false, true} {
		t.Run(fmt.Sprintf("rollback=%t", failCommit), func(t *testing.T) {
			db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
			if err != nil {
				t.Fatal(err)
			}
			sqlDB, err := db.DB()
			if err != nil {
				t.Fatal(err)
			}
			sqlDB.SetMaxOpenConns(1)
			defer sqlDB.Close()
			constraint := ""
			if failCommit {
				constraint = ", CHECK (cardinality(tracking_ids) <> 1)"
			}
			statements := []string{
				`CREATE TEMP TABLE campaign_status_jobs (id bigint PRIMARY KEY, correlation_id text NOT NULL, processed_campaign_id bigint NOT NULL, platform text NOT NULL, provider text, tracking_ids text[] NOT NULL, retry_count int NOT NULL, scheduled_at timestamptz NOT NULL, executed_at timestamptz, error text, raw_provider_response text, created_at timestamptz NOT NULL, updated_at timestamptz NOT NULL` + constraint + `)`,
				`CREATE TEMP TABLE sms_status_results (id bigserial PRIMARY KEY, job_id bigint NOT NULL, processed_campaign_id bigint NOT NULL, tracking_id text NOT NULL, server_id text, provider text NOT NULL, provider_status_code text, provider_status_text text, internal_status text, total_parts bigint, total_delivered_parts bigint, total_undelivered_parts bigint, total_unknown_parts bigint, status text, metadata jsonb NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(processed_campaign_id, tracking_id))`,
			}
			for _, stmt := range statements {
				if err := db.Exec(stmt).Error; err != nil {
					t.Fatal(err)
				}
			}
			ids := make(pq.StringArray, 51)
			for i := range ids {
				ids[i] = fmt.Sprintf("id-%d", i)
			}
			now := time.Now()
			job := &models.CampaignStatusJob{ID: 10, CorrelationID: "test", ProcessedCampaignID: 77, Platform: models.CampaignPlatformSMS, TrackingIDs: ids, ScheduledAt: now, CreatedAt: now, UpdatedAt: now}
			if err := db.Create(job).Error; err != nil {
				t.Fatal(err)
			}
			calls := 0
			client := &stubSMSClient{fetchStatusFn: func(_ context.Context, _ string, ids []string) (PayamStatusFetchResult, error) {
				calls++
				if calls == 2 {
					return PayamStatusFetchResult{}, errors.New("provider unavailable")
				}
				items := make([]PayamStatusResponse, 0, len(ids))
				for _, id := range ids {
					items = append(items, PayamStatusResponse{TrackingID: id})
				}
				return PayamStatusFetchResult{Items: items}, nil
			}}
			jobs := repository.NewCampaignStatusJobRepository(db)
			s := &SMSCampaignScheduler{db: db, jobRepo: jobs, resRepo: repository.NewSMSStatusResultRepository(db), pcRepo: payamPublicationCampaigns{}, botClient: &payamPublicationBot{}, smsClient: client}
			if err := s.handleStatusJob(context.Background(), job, "token"); err == nil {
				t.Fatal("expected failure")
			}
			var saved models.CampaignStatusJob
			if err := db.First(&saved, 10).Error; err != nil {
				t.Fatal(err)
			}
			var count int64
			if err := db.Model(&models.SMSStatusResult{}).Count(&count).Error; err != nil {
				t.Fatal(err)
			}
			if failCommit {
				if len(saved.TrackingIDs) != 51 || count != 0 {
					t.Fatalf("rollback: remaining=%d rows=%d", len(saved.TrackingIDs), count)
				}
				return
			}
			if len(saved.TrackingIDs) != 1 || count != 50 || saved.ExecutedAt != nil {
				t.Fatalf("progress: remaining=%d rows=%d executed=%v", len(saved.TrackingIDs), count, saved.ExecutedAt)
			}
			if err := db.Exec(`UPDATE sms_status_results SET total_parts = 2, total_delivered_parts = 2 WHERE tracking_id = 'id-0'`).Error; err != nil {
				t.Fatal(err)
			}
			agg, err := s.resRepo.AggregateByCampaign(context.Background(), 77)
			if err != nil || agg.AggregatedTotalRecords != 50 || agg.AggregatedTotalSent != 1 {
				t.Fatalf("aggregate zero-part records: agg=%+v err=%v", agg, err)
			}
			finality := jobs.(interface {
				DeliveryStatusFinalExceptJob(context.Context, uint, uint) (bool, error)
			})
			other := saved
			other.ID = 11
			other.TrackingIDs = pq.StringArray{"other"}
			other.RetryCount = 0
			other.Error = nil
			if err := db.Create(&other).Error; err != nil {
				t.Fatal(err)
			}
			final, err := finality.DeliveryStatusFinalExceptJob(context.Background(), 77, 10)
			if err != nil || final {
				t.Fatalf("pending other job: final=%v err=%v", final, err)
			}
			if err := db.Model(&other).Updates(map[string]any{"executed_at": now, "error": "failed"}).Error; err != nil {
				t.Fatal(err)
			}
			final, err = finality.DeliveryStatusFinalExceptJob(context.Background(), 77, 10)
			if err != nil || final {
				t.Fatalf("failed other job: final=%v err=%v", final, err)
			}
			if err := db.Model(&other).Update("error", nil).Error; err != nil {
				t.Fatal(err)
			}
			final, err = finality.DeliveryStatusFinalExceptJob(context.Background(), 77, 10)
			if err != nil || !final {
				t.Fatalf("successful other job: final=%v err=%v", final, err)
			}
			if err := s.handleStatusJob(context.Background(), &saved, "token"); err != nil {
				t.Fatal(err)
			}
			if err := db.First(&saved, 10).Error; err != nil {
				t.Fatal(err)
			}
			if saved.ExecutedAt == nil || len(saved.TrackingIDs) != 0 {
				t.Fatalf("completion: %+v", saved)
			}
		})
	}
}
