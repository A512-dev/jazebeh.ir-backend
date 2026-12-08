package repository

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Uses temporary tables on a single connection, so an existing database is not modified.
func TestClickRateDistinctRecipientsIntegration(t *testing.T) {
	dsn := os.Getenv("YAMATA_CLICK_RATE_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("YAMATA_CLICK_RATE_TEST_POSTGRES_DSN is not set")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	for _, query := range []string{
		`CREATE TEMP TABLE campaigns (id bigint PRIMARY KEY, click_count bigint NOT NULL DEFAULT 0)`,
		`CREATE TEMP TABLE short_link_clicks (id bigint PRIMARY KEY, campaign_id bigint, uid varchar(64), is_test boolean, ip text, user_agent text)`,
		`CREATE TEMP TABLE campaign_click_rate_recipients (campaign_id bigint NOT NULL, uid varchar(64) NOT NULL, PRIMARY KEY (campaign_id, uid))`,
		`CREATE TEMP TABLE click_rate_scheduler_state (id smallint PRIMARY KEY, last_click_id bigint NOT NULL, backfill_target_id bigint NOT NULL DEFAULT 0, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now())`,
		`INSERT INTO click_rate_scheduler_state (id, last_click_id) VALUES (1, 0)`,
		`INSERT INTO campaigns (id) VALUES (1), (2)`,
		`INSERT INTO short_link_clicks (id, campaign_id, uid, is_test, ip, user_agent) VALUES (1,1,'a',false,NULL,NULL),(2,1,'a',false,NULL,NULL),(3,1,NULL,false,NULL,NULL),(4,1,'a',false,NULL,NULL),(5,1,'b',false,NULL,NULL),(6,2,'a',false,NULL,NULL),(7,1,'test',true,NULL,NULL),(8,1,'bot-ip',false,'66.249.1.1',NULL),(9,1,'bot-ua',false,NULL,'Googlebot'),(10,1,'',false,NULL,NULL),(11,2,'',false,NULL,NULL)`,
		`CREATE FUNCTION pg_temp.fail_click_cursor() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected cursor failure'; END $$`,
		`CREATE TRIGGER fail_cursor BEFORE INSERT OR UPDATE ON click_rate_scheduler_state FOR EACH ROW EXECUTE FUNCTION pg_temp.fail_click_cursor()`,
	} {
		if err := db.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	repo := NewClickRateRepository(db)
	ctx := context.Background()
	if _, err := repo.ProcessClickBatch(ctx, 0, 3, time.Now()); err == nil {
		t.Fatal("expected injected failure")
	}
	var count int64
	if err := db.Raw(`SELECT click_count FROM campaigns WHERE id = 1`).Scan(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("count after rollback = %d, want 0", count)
	}
	if err := db.Raw(`SELECT COUNT(*) FROM campaign_click_rate_recipients`).Scan(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("recipients after rollback = %d, want 0", count)
	}
	cursor, err := repo.Cursor(ctx)
	if err != nil || cursor != 0 {
		t.Fatalf("cursor after rollback = %d, err = %v", cursor, err)
	}
	if err := db.Exec(`DROP TRIGGER fail_cursor ON click_rate_scheduler_state`).Error; err != nil {
		t.Fatal(err)
	}
	// Construct a new repository as after a process restart.
	repo = NewClickRateRepository(db)
	if _, err := repo.ProcessClickBatch(ctx, 0, 3, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ProcessClickBatch(ctx, 3, 11, time.Now()); err != nil {
		t.Fatal(err)
	}
	var counts []int64
	if err := db.Raw(`SELECT click_count FROM campaigns ORDER BY id`).Scan(&counts).Error; err != nil {
		t.Fatal(err)
	}
	if len(counts) != 2 || counts[0] != 2 || counts[1] != 1 {
		t.Fatalf("counts = %v, want [2 1]", counts)
	}
	if _, err := repo.ProcessClickBatch(ctx, 0, 9, time.Now()); !errors.Is(err, ErrClickRateCursorChanged) {
		t.Fatalf("stale cursor error = %v", err)
	}
	if err := db.Raw(`SELECT click_count FROM campaigns WHERE id = 1`).Scan(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("replayed count = %d, want 2", count)
	}
	cursor, err = repo.Cursor(ctx)
	if err != nil || cursor != 11 {
		t.Fatalf("cursor after retry = %d, err = %v", cursor, err)
	}
	// Exercise the same live SQL used by local flushes and external imports,
	// including a retry of the same events and a new legitimate recipient.
	if err := db.Exec(`INSERT INTO short_link_clicks (id,campaign_id,uid,is_test) VALUES (12,1,'',false),(13,1,'c',false),(14,1,NULL,false)`).Error; err != nil {
		t.Fatal(err)
	}
	for retry := 0; retry < 2; retry++ {
		if err := db.Transaction(func(tx *gorm.DB) error {
			return materializeClicks(tx, "clk.id > ?", 11)
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Raw(`SELECT click_count FROM campaigns ORDER BY id`).Scan(&counts).Error; err != nil {
		t.Fatal(err)
	}
	if len(counts) != 2 || counts[0] != 3 || counts[1] != 1 {
		t.Fatalf("live counts = %v, want [3 1]", counts)
	}
	if err := db.Raw(`SELECT COUNT(*) FROM campaign_click_rate_recipients WHERE uid = ''`).Scan(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("empty recipients = %d, want 0", count)
	}

	exports := NewShortLinkClickRepository(db)
	for index, campaignID := range []uint{1, 2} {
		codes, err := exports.DistinctShortLinkUIDsByCampaignID(ctx, campaignID)
		if err != nil {
			t.Fatal(err)
		}
		if int64(len(codes)) != counts[index] {
			t.Fatalf("campaign %d: materialized=%d exported=%d", campaignID, counts[index], len(codes))
		}
	}

}

func TestClickRateBufferedAndExternalTransactionsIntegration(t *testing.T) {
	dsn := os.Getenv("YAMATA_CLICK_RATE_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("YAMATA_CLICK_RATE_TEST_POSTGRES_DSN is not set")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	schema := fmt.Sprintf("click_buffer_test_%d", time.Now().UnixNano())
	if err := db.Exec(`CREATE SCHEMA ` + schema).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Exec(`DROP SCHEMA ` + schema + ` CASCADE`).Error; err != nil {
			t.Error(err)
		}
	})
	for _, query := range []string{
		`SET search_path TO ` + schema,
		`CREATE TABLE campaigns (id bigint PRIMARY KEY, statistics jsonb)`,
		`CREATE TABLE short_links (id bigint PRIMARY KEY, uid varchar(64), campaign_id bigint, long_link text, short_link text, is_test boolean NOT NULL DEFAULT false, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now())`,
		`CREATE TABLE short_link_clicks (id bigserial PRIMARY KEY, short_link_id bigint NOT NULL, uid varchar(64), campaign_id bigint, client_id bigint, scenario_id bigint, scenario_name text, phone_number varchar(20), long_link text, short_link text, is_test boolean NOT NULL DEFAULT false, short_link_created_at timestamptz, short_link_updated_at timestamptz, user_agent text, ip varchar(64), referer text, source varchar(64) NOT NULL DEFAULT 'local', external_click_id bigint, created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(source,external_click_id))`,
		`CREATE TABLE external_short_link_sync_state (source varchar(64) PRIMARY KEY, last_click_id bigint NOT NULL DEFAULT 0, updated_at timestamptz NOT NULL DEFAULT now())`,
		`INSERT INTO campaigns (id,statistics) VALUES (1,'{"aggregatedTotalSent":10}')`,
		`INSERT INTO short_links (id,uid,campaign_id,long_link,short_link) VALUES (1,'local',1,'https://example.test','https://short.test/local'),(2,'external',1,'https://example.test','https://short.test/external'),(3,'external2',1,'https://example.test','https://short.test/external2')`,
		`INSERT INTO short_link_clicks (short_link_id,campaign_id,uid) VALUES (1,1,'local')`,
	} {
		if err := db.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	migration, err := os.ReadFile("../migrations/0173_create_campaign_click_rate_materialization.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(string(migration)).Error; err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	localID := uuid.New()
	uid := "local"
	campaignID := uint(1)
	click := &models.ShortLinkClick{EventUUID: &localID, ShortLinkID: 1, CampaignID: &campaignID, UID: &uid, CreatedAt: time.Now().UTC()}
	local := NewShortLinkClickRepository(db).(*ShortLinkClickRepositoryImpl)
	other, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	otherSQL, err := other.DB()
	if err != nil {
		t.Fatal(err)
	}
	otherSQL.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = otherSQL.Close() })
	if err := other.Exec(`SET search_path TO ` + schema).Error; err != nil {
		t.Fatal(err)
	}
	lockTx := other.Begin()
	if lockTx.Error != nil {
		t.Fatal(lockTx.Error)
	}
	if err := lockTx.Exec(`SELECT pg_advisory_xact_lock(1498697044, 1129468756)`).Error; err != nil {
		t.Fatal(err)
	}
	lockCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if err := local.StoreBufferedClicks(lockCtx, []*models.ShortLinkClick{click}); err == nil {
		t.Fatalf("overlapping flush error = %v", err)
	}
	if err := lockTx.Rollback().Error; err != nil {
		t.Fatal(err)
	}
	// A canceled PostgreSQL connection may be discarded, so restore this
	// isolated test schema on the replacement connection.
	if err := db.Exec(`SET search_path TO ` + schema).Error; err != nil {
		t.Fatal(err)
	}
	if err := local.StoreBufferedClicks(ctx, []*models.ShortLinkClick{click}); err != nil {
		t.Fatal(err)
	}
	if err := local.StoreBufferedClicks(ctx, []*models.ShortLinkClick{click}); err != nil {
		t.Fatal(err)
	}
	backfill := NewClickRateRepository(db)
	if _, err := backfill.ProcessClickBatch(ctx, 0, 1, time.Now()); err != nil {
		t.Fatal(err)
	}
	external := NewExternalShortLinkSyncRepository(db)
	item := models.ExternalShortLinkClick{ClickID: 1, LinkID: 2, ShortCode: "external", LongURL: "https://example.test", ClickedAt: time.Now().UTC()}
	// An import must wait for an in-progress backfill rather than failing on
	// ordinary lock contention and waiting for the next polling interval.
	lockTx = other.Begin()
	if lockTx.Error != nil {
		t.Fatal(lockTx.Error)
	}
	if err := lockTx.Exec(`SELECT pg_advisory_xact_lock(1498697044, 1129468756)`).Error; err != nil {
		t.Fatal(err)
	}
	importCtx, importCancel := context.WithTimeout(ctx, 3*time.Second)
	defer importCancel()
	importDone := make(chan error, 1)
	go func() {
		importDone <- external.ImportPage(importCtx, models.ShortLinkClickSourceExternal, []models.ExternalShortLinkClick{item}, 1)
	}()
	select {
	case err := <-importDone:
		t.Fatalf("import returned before lock released: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	if err := lockTx.Rollback().Error; err != nil {
		t.Fatal(err)
	}
	if err := <-importDone; err != nil {
		t.Fatalf("import after lock release: %v", err)
	}
	botID, testID := uuid.New(), uuid.New()
	botUID, testUID, botAgent := "bot", "test", "Googlebot"
	filtered := []*models.ShortLinkClick{
		{EventUUID: &botID, ShortLinkID: 1, CampaignID: &campaignID, UID: &botUID, UserAgent: &botAgent, CreatedAt: time.Now().UTC()},
		{EventUUID: &testID, ShortLinkID: 1, CampaignID: &campaignID, UID: &testUID, IsTest: true, CreatedAt: time.Now().UTC()},
	}
	if err := local.StoreBufferedClicks(ctx, filtered); err != nil {
		t.Fatal(err)
	}
	if err := external.ImportPage(ctx, models.ShortLinkClickSourceExternal, []models.ExternalShortLinkClick{item}, 1); err != nil {
		t.Fatal(err)
	}
	var rows, count int64
	if err := db.Raw(`SELECT count(*) FROM short_link_clicks`).Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Raw(`SELECT click_count FROM campaigns WHERE id=1`).Scan(&count).Error; err != nil {
		t.Fatal(err)
	}
	if rows != 5 || count != 2 {
		t.Fatalf("rows=%d unique clicks=%d, want 5 and 2", rows, count)
	}
	if err := db.Exec(`CREATE FUNCTION fail_campaign() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected'; END $$`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE TRIGGER fail_campaign BEFORE UPDATE OF click_count ON campaigns FOR EACH ROW EXECUTE FUNCTION fail_campaign()`).Error; err != nil {
		t.Fatal(err)
	}
	secondID := uuid.New()
	secondUID := "second"
	second := &models.ShortLinkClick{EventUUID: &secondID, ShortLinkID: 1, CampaignID: &campaignID, UID: &secondUID, CreatedAt: time.Now().UTC()}
	if err := local.StoreBufferedClicks(ctx, []*models.ShortLinkClick{second}); err == nil {
		t.Fatal("expected transactional failure")
	}
	secondExternal := models.ExternalShortLinkClick{ClickID: 2, LinkID: 3, ShortCode: "external2", LongURL: "https://example.test", ClickedAt: time.Now().UTC()}
	if err := external.ImportPage(ctx, models.ShortLinkClickSourceExternal, []models.ExternalShortLinkClick{secondExternal}, 2); err == nil {
		t.Fatal("expected external materialization failure")
	}
	externalCursor, err := external.Cursor(ctx, models.ShortLinkClickSourceExternal)
	if err != nil || externalCursor != 1 {
		t.Fatalf("external cursor after rollback=%d err=%v", externalCursor, err)
	}
	if err := db.Raw(`SELECT count(*) FROM short_link_clicks`).Scan(&rows).Error; err != nil || rows != 5 {
		t.Fatalf("after rollback rows=%d err=%v", rows, err)
	}
	if err := db.Exec(`DROP TRIGGER fail_campaign ON campaigns`).Error; err != nil {
		t.Fatal(err)
	}
	if err := local.StoreBufferedClicks(ctx, []*models.ShortLinkClick{click, second}); err != nil {
		t.Fatal(err)
	}
	if err := external.ImportPage(ctx, models.ShortLinkClickSourceExternal, []models.ExternalShortLinkClick{secondExternal}, 2); err != nil {
		t.Fatal(err)
	}
	if err := db.Raw(`SELECT click_count FROM campaigns WHERE id=1`).Scan(&count).Error; err != nil || count != 4 {
		t.Fatalf("after retry count=%d err=%v", count, err)
	}
}
