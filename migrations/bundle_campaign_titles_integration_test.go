package migrations

import (
	"os"
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestBundleCampaignTitlesMigration(t *testing.T) {
	dsn := os.Getenv("YAMATA_MIGRATION_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("YAMATA_MIGRATION_TEST_POSTGRES_DSN is not set")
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
	setup := `CREATE TEMP TABLE campaigns (id bigint PRIMARY KEY, bundle_id bigint, spec jsonb);
	INSERT INTO campaigns VALUES
	(1, 1, jsonb_build_object('title', repeat('x', 251) || 'A')),
	(2, 1, jsonb_build_object('title', repeat('x', 251) || 'A')),
	(3, 1, jsonb_build_object('title', repeat('x', 251) || 'B')),
	(4, 1, jsonb_build_object('title', repeat('x', 251) || 'B')),
	(5, 1, jsonb_build_object('title', repeat('x', 251) || ' (1)')),
	(6, 1, '{"title":""}'), (7, NULL, '{"title":"same"}'),
	(8, NULL, '{"title":"same"}');`
	if err := db.Exec(setup).Error; err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile("0174_make_bundle_campaign_titles_unique.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(string(migration)).Error; err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Raw(`SELECT count(DISTINCT spec->>'title') FROM campaigns WHERE id BETWEEN 1 AND 5`).Scan(&count).Error; err != nil || count != 5 {
		t.Fatalf("distinct titles = %d, error = %v", count, err)
	}
	if err := db.Exec(`INSERT INTO campaigns VALUES (9, 1, (SELECT spec FROM campaigns WHERE id = 1))`).Error; err == nil {
		t.Fatal("unique index accepted a duplicate title")
	}
}
