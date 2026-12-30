package repository

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestSMSProviderUpdatesBatchIntegration(t *testing.T) {
	dsn := os.Getenv("YAMATA_SMS_BATCH_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("YAMATA_SMS_BATCH_TEST_POSTGRES_DSN is not set")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{NowFunc: func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }})
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	if err := db.Connection(func(conn *gorm.DB) error {
		exec := func(q string) {
			t.Helper()
			if err := conn.Exec(q).Error; err != nil {
				t.Fatal(err)
			}
		}
		exec("CREATE TEMP TABLE sent_sms (LIKE public.sent_sms INCLUDING DEFAULTS INCLUDING INDEXES)")
		exec(`INSERT INTO sent_sms(id,processed_campaign_id,phone_number,tracking_id,error_code,description,parts_delivered,provider_customer_id)
 SELECT i,1,'p'||i,'key'||i,'old','old',2,9 FROM generate_series(1,100000)i`)
		exec(`INSERT INTO sent_sms(id,processed_campaign_id,phone_number,tracking_id) VALUES(100001,2,'other','key1')`)
		campaign := uint(1)
		status := models.SMSSendStatusSuccessful
		parts := 0
		customer := int64(0)
		provider := models.SMSProviderCandoo
		val := "received"
		updates := make([]SentSMSProviderUpdate, 100000)
		for i := range updates {
			updates[i] = SentSMSProviderUpdate{TrackingID: fmt.Sprintf("key%d", i+1), ProcessedCampaignID: &campaign, ServerID: &val}
		}
		updates[0].Provider = &provider
		updates[0].PartsDelivered = &parts
		updates[0].ProviderCustomerID = &customer
		updates[0].Status = &status
		repo := NewSentSMSRepository(conn)
		tx := conn.Begin()
		if tx.Error != nil {
			return tx.Error
		}
		defer tx.Rollback()
		ctx := context.WithValue(context.Background(), TxContextKey, tx)
		if err := repo.UpdateProviderFieldsByTrackingIDs(ctx, updates); err != nil {
			return err
		}
		var bad int64
		if err := tx.Raw(`SELECT count(*) FROM sent_sms WHERE id<=100000 AND (server_id IS DISTINCT FROM 'received' OR error_code IS NOT NULL OR description IS NOT NULL OR (id>1 AND (parts_delivered<>2 OR provider_customer_id<>9)))`).Scan(&bad).Error; err != nil {
			return err
		}
		if bad != 0 {
			t.Fatalf("mismatched rows %d", bad)
		}
		var rows []models.SentSMS
		if err := tx.Where("tracking_id='key1'").Order("id").Find(&rows).Error; err != nil {
			return err
		}
		if len(rows) != 2 || rows[0].Provider != provider || rows[0].PartsDelivered != 0 || *rows[0].ProviderCustomerID != 0 || rows[0].Status != status || rows[1].ServerID != nil {
			t.Fatalf("optional/scope values: %+v", rows)
		}
		// Repeated scopes must behave identically to the sequential implementation.
		repeat := []SentSMSProviderUpdate{{TrackingID: "key1", ServerID: &val}, {TrackingID: "key1", ProcessedCampaignID: &campaign}}
		if err := repo.UpdateProviderFieldsByTrackingIDs(ctx, repeat); err != nil {
			return err
		}
		var got []models.SentSMS
		if err := tx.Where("tracking_id='key1'").Order("id").Find(&got).Error; err != nil {
			return err
		}
		if got[0].ServerID != nil || !reflect.DeepEqual(got[1].ServerID, &val) {
			t.Fatalf("ordered updates: %+v", got)
		}
		return tx.Rollback().Error
	}); err != nil {
		t.Fatal(err)
	}
}
