package repository

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// These tests exercise PostgreSQL uniqueness, CHECK constraints, and NULL
// round-tripping that a formatter-only test cannot cover. They are opt-in
// because they create and drop an isolated schema in the named database.
// Run with:
// YAMATA_CAMPAIGN_REVIEW_TEST_POSTGRES_DSN='postgres://user:pass@127.0.0.1:5432/db?sslmode=disable' go test ./repository -run CampaignReviewRepositoryIntegration
func TestCampaignReviewRepositoryIntegration(t *testing.T) {
	dsn := os.Getenv("YAMATA_CAMPAIGN_REVIEW_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("YAMATA_CAMPAIGN_REVIEW_TEST_POSTGRES_DSN is not set")
	}

	t.Run("duplicate creation conflicts without re-evaluating", func(t *testing.T) {
		db := newCampaignReviewIntegrationDB(t, dsn)
		repo := NewCampaignReviewRepository(db)
		ctx := context.Background()
		first := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)

		review := createCampaignReview(t, repo, campaignReviewIntegrationInput(1), first)
		if review.ID == 0 {
			t.Fatal("Create() did not assign an id")
		}

		duplicate, err := models.NewCampaignReview(campaignReviewIntegrationInput(1), first.Add(time.Minute))
		if err != nil {
			t.Fatalf("NewCampaignReview() error = %v", err)
		}
		err = repo.Create(ctx, duplicate)
		if !errors.Is(err, ErrCampaignReviewAlreadyExists) {
			t.Fatalf("second Create() error = %v, want ErrCampaignReviewAlreadyExists", err)
		}

		stored, err := repo.ByCampaignID(ctx, 1)
		if err != nil {
			t.Fatalf("ByCampaignID() error = %v", err)
		}
		if stored.ID != review.ID {
			t.Fatalf("stored id = %d, want the original row %d", stored.ID, review.ID)
		}
		if stored.InputHash != review.InputHash {
			t.Fatal("the frozen input hash was overwritten by the duplicate attempt")
		}
		if stored.Progress != models.CampaignReviewProgressProcessing {
			t.Fatalf("progress = %q, want processing", stored.Progress)
		}
		if stored.AlgorithmicDecision != nil || stored.AIDecision != nil {
			t.Fatal("the duplicate attempt recorded a decision on the existing row")
		}
	})

	t.Run("missing review is distinct from unclassified", func(t *testing.T) {
		db := newCampaignReviewIntegrationDB(t, dsn)
		repo := NewCampaignReviewRepository(db)
		ctx := context.Background()

		if _, err := repo.ByCampaignID(ctx, 42); !errors.Is(err, ErrCampaignReviewNotFound) {
			t.Fatalf("ByCampaignID() error = %v, want ErrCampaignReviewNotFound", err)
		}
		summaries, err := repo.SummariesByCampaignIDs(ctx, []uint{42})
		if err != nil {
			t.Fatalf("SummariesByCampaignIDs() error = %v", err)
		}
		if _, ok := summaries[42]; ok {
			t.Fatal("a campaign without a review row must not appear in the summary map")
		}
		if len(summaries) != 0 {
			t.Fatalf("summaries = %v, want an empty map", summaries)
		}

		// A review that exists but could not decide anything is unclassified,
		// which is a different answer from "never reviewed".
		createCampaignReview(t, repo, campaignReviewIntegrationInput(2), time.Now().UTC())
		summaries, err = repo.SummariesByCampaignIDs(ctx, []uint{1, 2, 42})
		if err != nil {
			t.Fatalf("SummariesByCampaignIDs() error = %v", err)
		}
		if len(summaries) != 1 {
			t.Fatalf("summaries = %v, want only the reviewed campaign", summaries)
		}
		summary, ok := summaries[2]
		if !ok {
			t.Fatal("reviewed campaign 2 is missing from the summary map")
		}
		if got := summary.Classification(); got != models.CampaignReviewClassificationUnclassified {
			t.Fatalf("summary classification = %q, want unclassified", got)
		}
	})

	t.Run("update records outcomes and clears stale errors", func(t *testing.T) {
		db := newCampaignReviewIntegrationDB(t, dsn)
		repo := NewCampaignReviewRepository(db)
		ctx := context.Background()
		first := time.Date(2026, 6, 7, 8, 9, 10, 0, time.UTC)

		review := createCampaignReview(t, repo, campaignReviewIntegrationInput(3), first)
		unconfigured := models.CampaignReviewAlgorithmicResult{
			Decision: models.ReviewUnconfigured,
			Error:    &models.CampaignReviewStageError{Code: "POLICY_MISSING", Message: "no rules configured"},
		}
		if err := review.RecordAlgorithmicResult(unconfigured, first); err != nil {
			t.Fatalf("RecordAlgorithmicResult() error = %v", err)
		}
		if err := repo.Update(ctx, review); err != nil {
			t.Fatalf("Update() error = %v", err)
		}

		stored, err := repo.ByCampaignID(ctx, 3)
		if err != nil {
			t.Fatalf("ByCampaignID() error = %v", err)
		}
		if stored.AlgorithmicDecision == nil || *stored.AlgorithmicDecision != models.ReviewUnconfigured {
			t.Fatalf("algorithmic decision = %v, want unconfigured", stored.AlgorithmicDecision)
		}
		if stored.AlgorithmicErrorCode == nil || *stored.AlgorithmicErrorCode != "POLICY_MISSING" {
			t.Fatalf("algorithmic error code = %v, want POLICY_MISSING", stored.AlgorithmicErrorCode)
		}
		if stored.AlgorithmicScore != nil || stored.AIScore != nil {
			t.Fatal("missing scores must round-trip as NULL, not zero")
		}
		if stored.Progress != models.CampaignReviewProgressProcessing {
			t.Fatalf("progress = %q, want processing", stored.Progress)
		}

		second := first.Add(time.Hour)
		score := 0.5
		policyVersion := "rules-v1"
		passed := models.CampaignReviewAlgorithmicResult{
			Decision:            models.ReviewPass,
			SuspiciousnessScore: &score,
			PolicyVersion:       &policyVersion,
			Explanation:         "no rule matched",
		}
		if err := review.RecordAlgorithmicResult(passed, second); err != nil {
			t.Fatalf("RecordAlgorithmicResult() error = %v", err)
		}
		if err := review.RecordAIResult(models.CampaignReviewAIResult{
			Decision:    models.ReviewPass,
			ModelName:   "gpt-4o-mini",
			Explanation: "content is legitimate",
		}, second); err != nil {
			t.Fatalf("RecordAIResult() error = %v", err)
		}
		review.Progress = models.CampaignReviewProgressApproved
		review.CompletedAt = &second
		if err := repo.Update(ctx, review); err != nil {
			t.Fatalf("Update() error = %v", err)
		}

		stored, err = repo.ByCampaignID(ctx, 3)
		if err != nil {
			t.Fatalf("ByCampaignID() error = %v", err)
		}
		if stored.AlgorithmicErrorCode != nil || stored.AlgorithmicErrorMessage != nil {
			t.Fatal("a resolved error must be cleared to NULL")
		}
		if stored.AlgorithmicScore == nil || *stored.AlgorithmicScore != score {
			t.Fatalf("algorithmic score = %v, want %v", stored.AlgorithmicScore, score)
		}
		if stored.Progress != models.CampaignReviewProgressApproved {
			t.Fatalf("progress = %q, want approved", stored.Progress)
		}
		if stored.CompletedAt == nil {
			t.Fatal("completed_at was not persisted")
		}
		if got := stored.Classification(); got != models.CampaignReviewClassificationNotSuspicious {
			t.Fatalf("classification = %q, want not suspicious", got)
		}

		summaries, err := repo.SummariesByCampaignIDs(ctx, []uint{3})
		if err != nil {
			t.Fatalf("SummariesByCampaignIDs() error = %v", err)
		}
		summary := summaries[3]
		if summary.Progress != models.CampaignReviewProgressApproved {
			t.Fatalf("summary progress = %q, want approved", summary.Progress)
		}
		if got := summary.Classification(); got != models.CampaignReviewClassificationNotSuspicious {
			t.Fatalf("summary classification = %q, want not suspicious", got)
		}
	})

	t.Run("update of a missing review reports not found", func(t *testing.T) {
		db := newCampaignReviewIntegrationDB(t, dsn)
		repo := NewCampaignReviewRepository(db)
		review, err := models.NewCampaignReview(campaignReviewIntegrationInput(4), time.Now().UTC())
		if err != nil {
			t.Fatalf("NewCampaignReview() error = %v", err)
		}
		if err := repo.Update(context.Background(), review); !errors.Is(err, ErrCampaignReviewNotFound) {
			t.Fatalf("Update() error = %v, want ErrCampaignReviewNotFound", err)
		}
	})

	t.Run("database constraints reject invalid states", func(t *testing.T) {
		db := newCampaignReviewIntegrationDB(t, dsn)
		insert := `INSERT INTO campaign_reviews (campaign_id, progress, input_hash, input_snapshot)
			VALUES (?, ?, ?, '{}'::jsonb)`
		hash := strings.Repeat("a", 64)
		if err := db.Exec(insert, 1, "processing", hash).Error; err != nil {
			t.Fatalf("insert review: %v", err)
		}
		if err := db.Exec(insert, 1, "processing", strings.Repeat("b", 64)).Error; err == nil {
			t.Fatal("a second review row for the same campaign must be rejected")
		}
		if err := db.Exec(insert, 2, "done", hash).Error; err == nil {
			t.Fatal("an unknown progress must be rejected")
		}
		if err := db.Exec(insert, 3, "processing", "too-short").Error; err == nil {
			t.Fatal("an input hash shorter than 64 characters must be rejected")
		}
		invalidDecision := `INSERT INTO campaign_reviews (campaign_id, input_hash, algorithmic_decision)
			VALUES (?, ?, ?)`
		if err := db.Exec(invalidDecision, 4, hash, "approved").Error; err == nil {
			t.Fatal("an unknown stage decision must be rejected")
		}
		if err := db.Exec(invalidDecision, 5, hash, "pass").Error; err != nil {
			t.Fatalf("valid stage decision rejected: %v", err)
		}
	})

	t.Run("review writes leave campaign status and finances untouched", func(t *testing.T) {
		db := newCampaignReviewIntegrationDB(t, dsn)
		repo := NewCampaignReviewRepository(db)
		ctx := context.Background()
		var beforeStatus string
		var beforeTotalCost, beforeBudget int64
		var beforeUpdatedAt time.Time
		readCampaign := func() {
			t.Helper()
			row := db.Raw(
				`SELECT status, total_cost, budget, updated_at FROM campaigns WHERE id = ?`, 5,
			).Row()
			if row == nil {
				t.Fatal("campaign 5 is missing")
			}
			if err := row.Scan(&beforeStatus, &beforeTotalCost, &beforeBudget, &beforeUpdatedAt); err != nil {
				t.Fatalf("scan campaign: %v", err)
			}
		}
		readCampaign()

		at := time.Date(2026, 7, 8, 9, 10, 11, 0, time.UTC)
		review := createCampaignReview(t, repo, campaignReviewIntegrationInput(5), at)
		if err := review.RecordAlgorithmicResult(models.CampaignReviewAlgorithmicResult{
			Decision: models.ReviewPass,
		}, at); err != nil {
			t.Fatalf("RecordAlgorithmicResult() error = %v", err)
		}
		if err := review.RecordAIResult(models.CampaignReviewAIResult{
			Decision:  models.ReviewPass,
			ModelName: "gpt-4o-mini",
		}, at); err != nil {
			t.Fatalf("RecordAIResult() error = %v", err)
		}
		review.Progress = models.CampaignReviewProgressApproved
		review.CompletedAt = &at
		if err := repo.Update(ctx, review); err != nil {
			t.Fatalf("Update() error = %v", err)
		}
		if _, err := repo.ByCampaignID(ctx, 5); err != nil {
			t.Fatalf("ByCampaignID() error = %v", err)
		}
		if _, err := repo.SummariesByCampaignIDs(ctx, []uint{5}); err != nil {
			t.Fatalf("SummariesByCampaignIDs() error = %v", err)
		}

		var afterStatus string
		var afterTotalCost, afterBudget int64
		var afterUpdatedAt time.Time
		row := db.Raw(`SELECT status, total_cost, budget, updated_at FROM campaigns WHERE id = ?`, 5).Row()
		if row == nil {
			t.Fatal("campaign 5 disappeared")
		}
		if err := row.Scan(&afterStatus, &afterTotalCost, &afterBudget, &afterUpdatedAt); err != nil {
			t.Fatalf("scan campaign: %v", err)
		}
		if afterStatus != beforeStatus || afterTotalCost != beforeTotalCost || afterBudget != beforeBudget {
			t.Fatalf(
				"review writes changed the campaign: status %q->%q, total_cost %d->%d, budget %d->%d",
				beforeStatus, afterStatus, beforeTotalCost, afterTotalCost, beforeBudget, afterBudget,
			)
		}
		if !afterUpdatedAt.Equal(beforeUpdatedAt) {
			t.Fatalf("review writes touched campaigns.updated_at: %v -> %v", beforeUpdatedAt, afterUpdatedAt)
		}
	})
}

func newCampaignReviewIntegrationDB(t *testing.T, dsn string) *gorm.DB {
	t.Helper()
	bootstrap, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open PostgreSQL: %v", err)
	}
	schema := fmt.Sprintf("campaign_review_it_%d", time.Now().UnixNano())
	if err := bootstrap.Exec(`CREATE SCHEMA ` + schema).Error; err != nil {
		t.Fatalf("create integration schema: %v", err)
	}
	t.Cleanup(func() { _ = bootstrap.Exec(`DROP SCHEMA IF EXISTS ` + schema + ` CASCADE`).Error })

	db, err := gorm.Open(postgres.Open(postgresDSNWithSearchPath(dsn, schema)), &gorm.Config{})
	if err != nil {
		t.Fatalf("open isolated PostgreSQL schema: %v", err)
	}
	// Only the columns the review migration references plus the campaign
	// columns an approval must never rewrite.
	if err := db.Exec(`
CREATE TABLE campaigns (
    id BIGSERIAL PRIMARY KEY,
    status VARCHAR(32) NOT NULL DEFAULT 'initiated',
    total_cost BIGINT NOT NULL DEFAULT 0,
    budget BIGINT NOT NULL DEFAULT 0,
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP
);
INSERT INTO campaigns (id, status, total_cost, budget)
SELECT generate_series, 'initiated', 1000, 1000 FROM generate_series(1, 10);`).Error; err != nil {
		t.Fatalf("create campaign integration tables: %v", err)
	}

	migration, err := os.ReadFile("../migrations/0182_create_campaign_reviews.sql")
	if err != nil {
		t.Fatalf("read review migration: %v", err)
	}
	if err := db.Exec(string(migration)).Error; err != nil {
		t.Fatalf("run review migration: %v", err)
	}
	return db
}

func createCampaignReview(
	t *testing.T,
	repo CampaignReviewRepository,
	input models.CampaignReviewInput,
	at time.Time,
) *models.CampaignReview {
	t.Helper()
	review, err := models.NewCampaignReview(input, at)
	if err != nil {
		t.Fatalf("NewCampaignReview() error = %v", err)
	}
	if err := repo.Create(context.Background(), review); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	return review
}

func campaignReviewIntegrationInput(campaignID uint) models.CampaignReviewInput {
	return models.CampaignReviewInput{
		CampaignID:   campaignID,
		CampaignUUID: fmt.Sprintf("1f0f5e1c-0000-0000-0000-%012d", campaignID),
		CustomerID:   1,
		Platform:     models.CampaignPlatformSMS,
		Phase:        models.CampaignPhaseTest,
		Title:        "Integration campaign",
		Content:      "Integration content",
		TotalCost:    1000,
	}
}
