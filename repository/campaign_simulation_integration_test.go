//go:build campaign_demo

package repository

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestCampaignSimulationEnvironment(t *testing.T) {
	for _, tc := range []struct{ env, mode string }{
		{"", ""}, {"", "mock"}, {"production", "live"}, {"production", "mock"},
		{"staging", "mock"}, {"test", "mock"}, {"development", "live"}, {"development", ""},
	} {
		t.Run(tc.env+"-"+tc.mode, func(t *testing.T) {
			t.Setenv("APP_ENV", tc.env)
			t.Setenv("EXTERNAL_SERVICES_MODE", tc.mode)
			for _, preview := range []bool{false, true} {
				// The guard must reject the request before accessing the database.
				_, err := SimulateCampaign(t.Context(), nil, CampaignSimulation{}, preview)
				require.ErrorContains(t, err, "APP_ENV=development")
			}
		})
	}
	t.Setenv("APP_ENV", "development")
	t.Setenv("EXTERNAL_SERVICES_MODE", "mock")
	require.NoError(t, RequireCampaignSimulationEnvironment())
}

// Use a disposable migrated database populated by scripts/seed-campaign-tag-demo.sql.
// Each case rolls back the copy, event data and summary refresh together.
func TestCampaignSimulationReport(t *testing.T) {
	dsn := os.Getenv("YAMATA_SIMULATION_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set YAMATA_SIMULATION_TEST_POSTGRES_DSN for the isolated demo fixture")
	}
	require.NoError(t, RequireCampaignSimulationEnvironment())
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	defer pool.Close()

	for _, tc := range []struct {
		name               string
		delivery, ctr, atr float64
	}{
		{"rates", 80, 10, 5},
		{"measured zero", 100, 0, 0},
		{"no deliveries", 0, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx := db.Begin()
			require.NoError(t, tx.Error)
			defer tx.Rollback()
			var opts CampaignSimulation
			require.NoError(t, tx.Raw(`SELECT c.uuid FROM campaigns c JOIN bundles b ON b.id=c.bundle_id
				WHERE b.metadata->>'demo_seed'='campaign-tag-performance-v1'
				AND c.spec->>'title'='Test | Trail essentials' ORDER BY c.id LIMIT 1`).Row().Scan(&opts.UUID))
			snapshot := func() string {
				var value string
				require.NoError(t, tx.Raw("SELECT to_jsonb(c)::text FROM campaigns c WHERE uuid=?", opts.UUID).Row().Scan(&value))
				return value
			}
			before := snapshot()
			opts.Sends = 400
			opts.Delivery, opts.CTR, opts.ATR = &tc.delivery, &tc.ctr, &tc.atr
			preview, err := SimulateCampaign(t.Context(), tx, opts, true)
			require.NoError(t, err)
			require.Zero(t, preview.ID)
			require.Equal(t, 4, preview.Tags)
			copy, err := SimulateCampaign(t.Context(), tx, opts, false)
			require.NoError(t, err)
			require.NotEqual(t, opts.UUID, copy.UUID)
			require.Equal(t, preview.Bundle, copy.Bundle)
			require.Equal(t, before, snapshot())

			rows, total, err := NewCampaignTagPerformanceRepository(tx).ListCampaignTagPerformance(t.Context(),
				CampaignTagPerformanceQuery{CampaignID: copy.ID, BundleID: preview.Bundle, PhaseType: preview.Phase})
			require.NoError(t, err)
			require.Equal(t, int64(4), total)
			require.Len(t, rows, 4)
			for _, row := range rows {
				require.NotNil(t, row.BundlePersonaFitScore)
				require.NotNil(t, row.SentCount)
				require.NotNil(t, row.DeliveredCount)
				require.NotNil(t, row.ClickCount)
				require.EqualValues(t, 100, *row.SentCount)
				require.EqualValues(t, tc.delivery, *row.DeliveredCount)
				require.EqualValues(t, tc.delivery*tc.ctr/100, *row.ClickCount)
				if tc.delivery == 0 {
					require.Nil(t, row.CampaignCTR)
					require.Nil(t, row.CampaignATR)
					continue
				}
				require.NotNil(t, row.ActionCount)
				require.NotNil(t, row.CampaignCTR)
				require.NotNil(t, row.CampaignATR)
				require.EqualValues(t, tc.delivery*tc.atr/100, *row.ActionCount)
				require.Equal(t, tc.ctr/100, *row.CampaignCTR)
				require.Equal(t, tc.atr/100, *row.CampaignATR)
			}
		})
	}
}
