package repository

import (
	"context"
	"os"
	"reflect"
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestExecutionFingerprintActualMemberCountsIntegration(t *testing.T) {
	dsn := os.Getenv("YAMATA_CAMPAIGN_LIST_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("YAMATA_CAMPAIGN_LIST_TEST_POSTGRES_DSN is not set")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	if err := db.Connection(func(conn *gorm.DB) error {
		for _, q := range []string{
			`CREATE TEMP TABLE campaign_targeting_execution_reservations(id bigint,bundle_id bigint,campaign_id bigint,state text)`,
			`CREATE TEMP TABLE campaign_targeting_execution_calculations(id bigint PRIMARY KEY,bundle_id bigint,campaign_id bigint,status text,requested_audience_count bigint)`,
			`CREATE TEMP TABLE campaign_targeting_execution_calculation_members(id bigint PRIMARY KEY,calculation_id bigint,audience_id bigint,UNIQUE(calculation_id,audience_id))`,
			`INSERT INTO campaign_targeting_execution_reservations VALUES (10,1,7,'active'),(11,1,7,'active'),(12,1,7,'released')`,
			`INSERT INTO campaign_targeting_execution_calculations VALUES (1,1,2,'committed',100001),(2,1,3,'committed',4),(3,1,4,'ready',1),(4,2,5,'committed',1),(5,1,6,'committed',1)`,
			`INSERT INTO campaign_targeting_execution_calculation_members SELECT i,1,i FROM generate_series(1,100000)i UNION ALL SELECT 100001,3,1 UNION ALL SELECT 100002,4,1 UNION ALL SELECT 100003,5,1`,
		} {
			if err := conn.Exec(q).Error; err != nil {
				return err
			}
		}
		got, err := ListBundleActiveExecutionReservations(context.Background(), conn, 1, 6)
		if err != nil {
			return err
		}
		want := []BundleActiveTestReservation{{CampaignID: 2, SelectionID: 1, AudienceCount: 100000}, {CampaignID: 7, SelectionID: 10, AudienceCount: 2}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v want %+v", got, want)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
