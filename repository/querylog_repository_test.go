package repository

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/internal/querylog"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func newFailingQueryLogDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: failingQueryConnPool{}}), &gorm.Config{
		DisableAutomaticPing: true,
	})
	if err != nil {
		t.Fatalf("open gorm database: %v", err)
	}
	return db
}

// assertFailedQueryLogged forces a database failure with a failing GORM
// connection pool and verifies that the repository operation label and error
// reach the query log file.
func assertFailedQueryLogged(t *testing.T, op string, invoke func() error) {
	t.Helper()
	logPath := filepath.Join(t.TempDir(), "queries.jsonl")
	logger, err := querylog.NewQueryLogger(logPath)
	if err != nil {
		t.Fatalf("NewQueryLogger() error = %v", err)
	}
	querylog.SetLogger(logger)
	defer querylog.SetLogger(nil)

	if err := invoke(); !errors.Is(err, errFailingQuery) {
		t.Fatalf("operation error = %v, want %v", err, errFailingQuery)
	}

	if err := logger.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	querylog.SetLogger(nil)

	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read query log: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 1 {
		t.Fatalf("expected 1 query log line, got %d: %v", len(lines), lines)
	}
	for _, fragment := range []string{`"operation":"` + op + `"`, `"error":"simulated query failure"`} {
		if !strings.Contains(lines[0], fragment) {
			t.Fatalf("query log missing %q: %s", fragment, lines[0])
		}
	}
}

func TestCampaignRepositoryLogsFailedQuery(t *testing.T) {
	db := newFailingQueryLogDB(t)
	repo := &CampaignRepositoryImpl{BaseRepository: NewBaseRepository[models.Campaign, models.CampaignFilter](db)}
	assertFailedQueryLogged(t, "Campaign.TitleExistsInBundle", func() error {
		_, err := repo.TitleExistsInBundle(context.Background(), 1, "title", 0)
		return err
	})
}

func TestCampaignTargetingTestSamplingRepositoryLogsFailedQuery(t *testing.T) {
	db := newFailingQueryLogDB(t)
	repo := &CampaignTargetingTestSamplingRepositoryImpl{db: db}
	assertFailedQueryLogged(t, "CampaignTargetingTestSampling.ByID", func() error {
		_, err := repo.ByID(context.Background(), 1)
		return err
	})
}

func TestCampaignTargetingTestSampleSelectionRepositoryLogsFailedQuery(t *testing.T) {
	db := newFailingQueryLogDB(t)
	repo := &CampaignTargetingTestSampleSelectionRepositoryImpl{db: db}
	assertFailedQueryLogged(t, "CampaignTargetingTestSampleSelection.ByID", func() error {
		_, err := repo.ByID(context.Background(), 1)
		return err
	})
}

func TestCampaignTargetingExecutionReservationRepositoryLogsFailedQuery(t *testing.T) {
	db := newFailingQueryLogDB(t)
	repo := &CampaignTargetingExecutionReservationRepositoryImpl{db: db}
	assertFailedQueryLogged(t, "CampaignTargetingExecutionReservation.HasActiveRowsForCampaign", func() error {
		_, err := repo.HasActiveRowsForCampaign(context.Background(), 1)
		return err
	})
}

func TestCampaignTargetingExecutionCalculationRepositoryLogsFailedQuery(t *testing.T) {
	db := newFailingQueryLogDB(t)
	repo := &CampaignTargetingExecutionCalculationRepositoryImpl{db: db}
	assertFailedQueryLogged(t, "CampaignTargetingExecutionCalculation.ByID", func() error {
		_, err := repo.ByID(context.Background(), 1)
		return err
	})
}

func TestCampaignTargetingCapacityRepositoryLogsFailedQuery(t *testing.T) {
	db := newFailingQueryLogDB(t)
	repo := &CampaignTargetingCapacityRepositoryImpl{db: db}
	assertFailedQueryLogged(t, "CampaignTargetingCapacity.ByID", func() error {
		_, err := repo.ByID(context.Background(), 1)
		return err
	})
}

func TestCampaignSelectedTagRepositoryLogsFailedQuery(t *testing.T) {
	db := newFailingQueryLogDB(t)
	repo := &CampaignSelectedTagRepositoryImpl{db: db}
	assertFailedQueryLogged(t, "CampaignSelectedTag.ListSelected", func() error {
		_, err := repo.ListSelected(context.Background(), 1)
		return err
	})
}

func TestCampaignReviewRepositoryLogsFailedQuery(t *testing.T) {
	db := newFailingQueryLogDB(t)
	repo := &campaignReviewRepository{db: db}
	assertFailedQueryLogged(t, "CampaignReview.ByCampaignID", func() error {
		_, err := repo.ByCampaignID(context.Background(), 1)
		return err
	})
}

func TestSmartTargetingAudienceRepositoryLogsFailedQuery(t *testing.T) {
	db := newFailingQueryLogDB(t)
	repo := NewSmartTargetingAudienceRepository(db)
	assertFailedQueryLogged(t, "SmartTargetingAudience.CalculateCapacity", func() error {
		_, err := repo.CalculateCapacity(context.Background(), SmartTargetingAudienceQuery{
			BundleID:     1,
			Phase:        SmartTargetingSelectionPhaseTest,
			TagIDs:       []int64{1},
			ScoreClasses: []string{"A", "B", "C"},
		})
		return err
	})
}

func TestBundleAudienceSelectionRepositoryLogsFailedQuery(t *testing.T) {
	db := newFailingQueryLogDB(t)
	repo := NewBundleAudienceSelectionRepository(db)
	assertFailedQueryLogged(t, "BundleAudienceSelection.ByCampaignID", func() error {
		_, err := repo.ByCampaignID(context.Background(), 1)
		return err
	})
}

func TestBundleRepositoryLogsFailedQuery(t *testing.T) {
	db := newFailingQueryLogDB(t)
	repo := &BundleRepositoryImpl{BaseRepository: NewBaseRepository[models.Bundle, models.BundleFilter](db)}
	assertFailedQueryLogged(t, "Bundle.ByID", func() error {
		_, err := repo.ByID(context.Background(), 1)
		return err
	})
}

func TestTransactionRepositoryLogsFailedAggregateQuery(t *testing.T) {
	db := newFailingQueryLogDB(t)
	repo := &TransactionRepositoryImpl{BaseRepository: NewBaseRepository[models.Transaction, models.TransactionFilter](db)}
	assertFailedQueryLogged(t, "Transaction.AggregateAgencyTransactionsByCustomers", func() error {
		_, err := repo.AggregateAgencyTransactionsByCustomers(context.Background(), 1, "", nil, nil, "")
		return err
	})
}

func TestClickRateRepositoryLogsFailedQuery(t *testing.T) {
	db := newFailingQueryLogDB(t)
	repo := NewClickRateRepository(db)
	assertFailedQueryLogged(t, "ClickRate.Health", func() error {
		_, err := repo.Health(context.Background())
		return err
	})
}

func TestTagTestPerformanceRepositoryLogsFailedQuery(t *testing.T) {
	db := newFailingQueryLogDB(t)
	repo := NewTagTestPerformanceRepository(db)
	assertFailedQueryLogged(t, "TagTestPerformance.ClaimPending", func() error {
		_, err := repo.ClaimPending(context.Background(), 1, time.Now(), time.Now())
		return err
	})
}

func TestQueryAuditFailureLogging(t *testing.T) {
	db := newFailingQueryLogDB(t)
	ctx := context.Background()
	receipts := NewDepositReceiptRepository(db)
	monitor := NewCampaignMonitorRepository(db)
	actions := NewBundleActionRepository(db)
	clicks := NewShortLinkClickRepository(db)
	refunds := NewCampaignRefundReconciliationRepository(db)
	now := time.Now()
	for name, invoke := range map[string]func() error{
		"ShortLinkClick.DistinctShortLinkUIDsByCampaignID":  func() error { _, err := clicks.DistinctShortLinkUIDsByCampaignID(ctx, 1); return err },
		"ShortLinkClick.DistinctShortLinkUIDsByCampaignIDs": func() error { _, err := clicks.DistinctShortLinkUIDsByCampaignIDs(ctx, []uint{1}); return err },
		"CampaignRefundReconciliation.ClaimPending":         func() error { _, err := refunds.ClaimPending(ctx, 1, now, now, now, now); return err },
		"CampaignExecution.RecoverStaleCampaignRuns":        func() error { _, err := RecoverStaleCampaignRuns(ctx, db, now); return err },
		"CampaignMonitor.ListNewCandidates":                 func() error { _, err := monitor.ListNewCandidates(ctx, "test", now, now, now); return err },
		"CampaignMonitor.ClickDiscrepancies":                func() error { _, err := monitor.ClickDiscrepancies(ctx, 1); return err },
		"DepositReceipt.List":                               func() error { _, err := receipts.List(ctx, models.DepositReceiptFilter{}, 10, 0, ""); return err },
		"DepositReceipt.Count":                              func() error { _, err := receipts.Count(ctx, models.DepositReceiptFilter{}); return err },
		"BundleAction.SummariesByBundleIDs":                 func() error { _, err := actions.SummariesByBundleIDs(ctx, []uint{1}); return err },
		"BundleAction.ActiveUIDSet":                         func() error { _, err := actions.ActiveUIDSet(ctx, 1, []string{"test"}); return err },
	} {
		t.Run(name, func(t *testing.T) { assertFailedQueryLogged(t, name, invoke) })
	}
}

func TestSMSProviderUpdateQueriesLogFailures(t *testing.T) {
	db := newFailingQueryLogDB(t).Session(&gorm.Session{SkipDefaultTransaction: true})
	repo := NewSentSMSRepository(db)
	ctx := context.WithValue(context.Background(), TxContextKey, db)
	for _, tc := range []struct {
		name    string
		updates []SentSMSProviderUpdate
	}{
		{"SentSMS.UpdateProviderFieldsBatch", []SentSMSProviderUpdate{{TrackingID: "a"}}},
		{"SentSMS.UpdateProviderFieldsInOrder", []SentSMSProviderUpdate{{TrackingID: "a"}, {TrackingID: "a"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertFailedQueryLogged(t, tc.name, func() error {
				return repo.UpdateProviderFieldsByTrackingIDs(ctx, tc.updates)
			})
		})
	}
}

func TestReservationMetadataQueriesLogFailures(t *testing.T) {
	db := newFailingQueryLogDB(t)
	repo := &TransactionRepositoryImpl{BaseRepository: NewBaseRepository[models.Transaction, models.TransactionFilter](db)}
	assertFailedQueryLogged(t, "Transaction.LatestCampaignReservationMetadata", func() error {
		_, err := repo.LatestCampaignReservationMetadata(context.Background(), []uint{1})
		return err
	})
	assertFailedQueryLogged(t, "Transaction.LatestCampaignReservationMetadataInOrder", func() error {
		_, err := repo.latestCampaignReservationMetadataInOrder(context.Background(), []uint{1})
		return err
	})
}

func TestOptimizedTagAndCapacityQueriesLogFailures(t *testing.T) {
	db := newFailingQueryLogDB(t)
	tags := &CampaignSelectedTagRepositoryImpl{db: db}
	assertFailedQueryLogged(t, "CampaignSelectedTag.ListSelectedWithAvailability", func() error {
		_, err := tags.ListSelectedWithAvailability(context.Background(), []uint{1})
		return err
	})
	audience := NewSmartTargetingAudienceRepository(db)
	assertFailedQueryLogged(t, "SmartTargetingAudience.ConfiguredScoreBounds", func() error {
		_, err := audience.CalculateCapacity(context.Background(), SmartTargetingAudienceQuery{
			BundleID: 1, Phase: SmartTargetingSelectionPhaseTest,
			TagIDs: []int64{1}, ScoreClasses: []string{"A"},
		})
		return err
	})
	assertFailedQueryLogged(t, "BundleAction.HasProcessedFiles", func() error {
		return refreshBundleActionMetrics(db, 1, time.Now())
	})
}
