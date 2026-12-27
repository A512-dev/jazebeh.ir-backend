package repository

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestSchedulerQueryPathsPostgres(t *testing.T) {
	dsn := os.Getenv("YAMATA_QUERY_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("YAMATA_QUERY_TEST_POSTGRES_DSN is not set")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	pool.SetMaxOpenConns(1)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	exec := func(sql string, args ...any) {
		t.Helper()
		if err := db.Exec(sql, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec("SET search_path TO pg_temp")
	exec("CREATE TEMP TABLE campaigns(id bigint PRIMARY KEY,status text,updated_at timestamptz,bundle_id bigint,phase text,spec jsonb)")
	exec("INSERT INTO campaigns VALUES(1,'running',?,1,'test','{\"audience_targeting_method\":\"smart_targeting\"}')", now)
	// No delivery tables exist yet. An idle poll must skip all writes.
	check := func(want CampaignExecutionRecoveryResult) {
		t.Helper()
		got, err := RecoverStaleCampaignRuns(ctx, db, now)
		if err != nil || got != want {
			t.Fatalf("recovery got %+v, %v expected %+v", got, err, want)
		}
	}
	check(CampaignExecutionRecoveryResult{})
	exec("CREATE TEMP TABLE processed_campaigns(id bigint PRIMARY KEY,campaign_id bigint,is_current boolean,updated_at timestamptz)")
	for _, name := range []string{"sent_sms", "sent_bale_messages", "sent_rubika_messages", "sent_splus_messages"} {
		exec("CREATE TEMP TABLE " + name + "(processed_campaign_id bigint,phone_number text)")
	}
	exec("INSERT INTO campaigns(id,status,updated_at) VALUES(2,'running',?),(3,'running',?)", now.Add(-time.Hour), now.Add(-time.Hour))
	exec("INSERT INTO processed_campaigns VALUES(2,2,true,NULL),(3,3,true,NULL)")
	exec("INSERT INTO sent_sms VALUES(3,'123')")
	check(CampaignExecutionRecoveryResult{Requeued: 1, Interrupted: 1})
	check(CampaignExecutionRecoveryResult{})
	exec("CREATE TEMP TABLE tag_test_performance_scheduler_state(id smallint PRIMARY KEY,last_click_id bigint,last_source_scan_at timestamptz,updated_at timestamptz)")
	exec("INSERT INTO tag_test_performance_scheduler_state VALUES(1,0,?,NULL)", now)
	exec("CREATE TEMP TABLE campaign_tag_test_reports(campaign_id bigint PRIMARY KEY,bundle_id bigint,status text,calculation_version integer,attempt_count integer,requested_at timestamptz,created_at timestamptz,updated_at timestamptz,started_at timestamptz,finished_at timestamptz,next_retry_at timestamptz,error_code text,error_message text)")
	exec("CREATE TEMP TABLE campaign_audience_tag_attributions(campaign_id bigint,bundle_id bigint,phase_type text)")
	exec("INSERT INTO campaign_audience_tag_attributions VALUES(1,1,'test'),(1,1,'test')")
	exec("CREATE TEMP TABLE short_link_clicks(id bigint,campaign_id bigint,is_test boolean,created_at timestamptz)")
	exec("CREATE TEMP TABLE campaign_status_jobs(processed_campaign_id bigint,updated_at timestamptz)")
	repo := NewTagTestPerformanceRepository(db)
	if err := repo.DiscoverPending(ctx, now); err != nil {
		t.Fatal(err)
	}
	exec("UPDATE campaign_tag_test_reports SET status='prepared'")
	exec("INSERT INTO processed_campaigns VALUES(1,1,true,?)", now.Add(-4*time.Minute))
	if err := repo.DiscoverPending(ctx, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	var report models.CampaignTagTestReport
	if err := db.First(&report, 1).Error; err != nil || report.Status != "not_prepared" {
		t.Fatalf("expected one requeued report after late update, got %v, %v", report.Status, err)
	}
}
