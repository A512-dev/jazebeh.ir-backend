package repository

import (
	"context"
	"database/sql"
	"encoding/json"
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
		var frozen models.CampaignReviewInput
		if err := json.Unmarshal(stored.InputSnapshot, &frozen); err != nil {
			t.Fatalf("decode frozen input: %v", err)
		}
		if frozen.AccountUUID != "3f0f5e1c-0000-0000-0000-000000000001" || frozen.PolicyVersion != "policy-test-v1" ||
			frozen.RenderedBody == nil || *frozen.RenderedBody != "Rendered integration body" ||
			frozen.DestinationTemplate == nil || *frozen.DestinationTemplate != "https://jo1n.ir/{uid}" ||
			frozen.PartCount == nil || *frozen.PartCount != 2 {
			t.Fatalf("frozen input lost review facts: %+v", frozen)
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
		passed := models.CampaignReviewAlgorithmicResult{
			Decision:            models.ReviewPass,
			SuspiciousnessScore: &score,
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

		// The final result is authoritative even when both stage decisions passed.
		suspicious := models.CampaignReviewFinalResultSuspicious
		review.FinalResult = &suspicious
		if err := repo.Update(ctx, review); err != nil {
			t.Fatalf("Update() final result error = %v", err)
		}
		stored, err = repo.ByCampaignID(ctx, 3)
		if err != nil {
			t.Fatalf("ByCampaignID() final result error = %v", err)
		}
		if got := stored.Classification(); got != models.CampaignReviewClassificationSuspicious {
			t.Fatalf("classification = %q, want suspicious from the final result", got)
		}
		summaries, err = repo.SummariesByCampaignIDs(ctx, []uint{3})
		if err != nil {
			t.Fatalf("SummariesByCampaignIDs() final result error = %v", err)
		}
		if got := summaries[3].Classification(); got != models.CampaignReviewClassificationSuspicious {
			t.Fatalf("summary classification = %q, want suspicious from the final result", got)
		}
	})

	t.Run("approval claim is atomic and single-use", func(t *testing.T) {
		db := newCampaignReviewIntegrationDB(t, dsn)
		repo := NewCampaignReviewRepository(db)
		ctx := context.Background()
		now := time.Date(2026, 6, 7, 8, 9, 10, 0, time.UTC)
		createCampaignReview(t, repo, campaignReviewIntegrationInput(5), now)

		claimed, err := repo.ClaimApproval(ctx, 5, now)
		if err != nil {
			t.Fatalf("ClaimApproval() error = %v", err)
		}
		if !claimed {
			t.Fatal("ClaimApproval() = false for the first claim")
		}
		stored, err := repo.ByCampaignID(ctx, 5)
		if err != nil {
			t.Fatalf("ByCampaignID() error = %v", err)
		}
		if stored.ApprovalProgress == nil || *stored.ApprovalProgress != models.CampaignReviewApprovalInProgress {
			t.Fatalf("approval progress = %v, want in_progress", stored.ApprovalProgress)
		}

		claimed, err = repo.ClaimApproval(ctx, 5, now.Add(time.Minute))
		if err != nil {
			t.Fatalf("second ClaimApproval() error = %v", err)
		}
		if claimed {
			t.Fatal("ClaimApproval() = true for a review that already owns a claim")
		}

		failed, err := repo.FailApproval(ctx, 5, now.Add(2*time.Minute))
		if err != nil {
			t.Fatalf("FailApproval() error = %v", err)
		}
		if !failed {
			t.Fatal("FailApproval() = false for the active claim")
		}
		stored, err = repo.ByCampaignID(ctx, 5)
		if err != nil {
			t.Fatalf("ByCampaignID() after failure error = %v", err)
		}
		if stored.Progress != models.CampaignReviewProgressManualReview ||
			stored.ApprovalProgress == nil || *stored.ApprovalProgress != models.CampaignReviewApprovalFailed {
			t.Fatalf("failed approval state = %q/%v, want manual_review/failed", stored.Progress, stored.ApprovalProgress)
		}
		failed, err = repo.FailApproval(ctx, 5, now.Add(3*time.Minute))
		if err != nil {
			t.Fatalf("second FailApproval() error = %v", err)
		}
		if failed {
			t.Fatal("FailApproval() = true after the claim was already resolved")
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

	t.Run("terminal reviews reject stale pipeline writes", func(t *testing.T) {
		db := newCampaignReviewIntegrationDB(t, dsn)
		repo := NewCampaignReviewRepository(db)
		ctx := context.Background()
		at := time.Date(2026, 7, 8, 9, 10, 11, 0, time.UTC)

		review := createCampaignReview(t, repo, campaignReviewIntegrationInput(7), at)
		if err := review.MarkApproved(at); err != nil {
			t.Fatalf("MarkApproved() error = %v", err)
		}
		if err := repo.Update(ctx, review); err != nil {
			t.Fatalf("Update() approved review error = %v", err)
		}

		stale := &models.CampaignReview{
			CampaignID: 7,
			Progress:   models.CampaignReviewProgressProcessing,
		}
		if err := repo.Update(ctx, stale); !errors.Is(err, models.ErrCampaignReviewClosed) {
			t.Fatalf("Update() stale write error = %v, want ErrCampaignReviewClosed", err)
		}
		stored, err := repo.ByCampaignID(ctx, 7)
		if err != nil {
			t.Fatalf("ByCampaignID() error = %v", err)
		}
		if stored.Progress != models.CampaignReviewProgressApproved {
			t.Fatalf("progress = %q, want the approved decision preserved", stored.Progress)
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

	t.Run("audit results preserve legacy scores and null versus zero", func(t *testing.T) {
		db := newCampaignReviewIntegrationDBBeforeAudit(t, dsn)
		hash := strings.Repeat("c", 64)
		if err := db.Exec(`INSERT INTO campaign_reviews (campaign_id, input_hash, input_snapshot, algorithmic_score)
			VALUES (?, ?, '{}'::jsonb, ?)`, 6, hash, 0.73).Error; err != nil {
			t.Fatalf("insert pre-audit legacy review: %v", err)
		}
		applyCampaignReviewAuditMigration(t, db)

		var legacy models.CampaignReview
		var totalPoints sql.NullInt64
		var scoreComplete sql.NullBool
		row := db.Raw(`SELECT algorithmic_score, total_points, score_complete FROM campaign_reviews WHERE campaign_id = ?`, 6).Row()
		if err := row.Scan(&legacy.AlgorithmicScore, &totalPoints, &scoreComplete); err != nil {
			t.Fatalf("read legacy review after migration: %v", err)
		}
		if legacy.AlgorithmicScore == nil || *legacy.AlgorithmicScore != 0.73 {
			t.Fatalf("legacy algorithmic score = %v, want 0.73", legacy.AlgorithmicScore)
		}
		if totalPoints.Valid || scoreComplete.Valid {
			t.Fatalf("legacy points/completeness = %v/%v, want NULL/NULL", totalPoints, scoreComplete)
		}
		if err := db.Where("campaign_id = ?", 6).First(&legacy).Error; err != nil {
			t.Fatalf("load review for updates: %v", err)
		}

		zero := 0
		incomplete := false
		legacy.TotalPoints = &zero
		legacy.ScoreComplete = &incomplete
		legacy.FinalResult = stringPtr("suspicious")
		legacy.FinalExplanation = stringPtr("technical review failure")
		legacy.Criteria = []byte(`[{"code":"R01","source":"code","status":"clear","description":"No prohibited phrase","evidence":"reviewed body","points":0}]`)
		repo := NewCampaignReviewRepository(db)
		if err := repo.Update(context.Background(), &legacy); err != nil {
			t.Fatalf("update review with zero values: %v", err)
		}
		stored, err := repo.ByCampaignID(context.Background(), 6)
		if err != nil {
			t.Fatalf("read updated review: %v", err)
		}
		if stored.TotalPoints == nil || *stored.TotalPoints != 0 || stored.ScoreComplete == nil || *stored.ScoreComplete {
			t.Fatalf("zero points/completeness did not round-trip: %v/%v", stored.TotalPoints, stored.ScoreComplete)
		}
		if stored.AlgorithmicScore == nil || *stored.AlgorithmicScore != 0.73 {
			t.Fatalf("legacy algorithmic score changed: %v", stored.AlgorithmicScore)
		}
		var criteria []models.CampaignReviewCriterion
		if err := json.Unmarshal(stored.Criteria, &criteria); err != nil {
			t.Fatalf("decode structured criterion outcomes: %v", err)
		}
		if len(criteria) != 1 || criteria[0].Code != "R01" || criteria[0].Source != "code" ||
			criteria[0].Status != "clear" || criteria[0].Description != "No prohibited phrase" ||
			criteria[0].Evidence != "reviewed body" || criteria[0].Points != 0 {
			t.Fatalf("criterion outcome did not round-trip: %+v", criteria)
		}

		rollback, err := os.ReadFile("../migrations/0185_extend_campaign_review_audit_down.sql")
		if err != nil {
			t.Fatalf("read audit down migration: %v", err)
		}
		if err := db.Exec(string(rollback)).Error; err != nil {
			t.Fatalf("run audit down migration: %v", err)
		}
		var scoreAfterRollback float64
		row = db.Raw(`SELECT algorithmic_score FROM campaign_reviews WHERE campaign_id = ?`, 6).Row()
		if err := row.Scan(&scoreAfterRollback); err != nil {
			t.Fatalf("read legacy row after rollback: %v", err)
		}
		if scoreAfterRollback != 0.73 {
			t.Fatalf("rollback changed legacy score: %v", scoreAfterRollback)
		}
		for _, table := range []string{"campaign_review_preview_attempts", "campaign_review_notifications"} {
			var exists bool
			if err := db.Raw(`SELECT to_regclass(?) IS NOT NULL`, table).Scan(&exists).Error; err != nil {
				t.Fatalf("check rolled-back table %s: %v", table, err)
			}
			if exists {
				t.Fatalf("rollback left table %s", table)
			}
		}
		applyCampaignReviewAuditMigration(t, db)
		var result *string
		row = db.Raw(`SELECT final_result FROM campaign_reviews WHERE campaign_id = ?`, 6).Row()
		if err := row.Scan(&result); err != nil {
			t.Fatalf("read legacy row after reapplying migration: %v", err)
		}
		if result != nil {
			t.Fatalf("reapplied migration populated a legacy final result: %v", *result)
		}
	})

	t.Run("preview attempt claim and state round-trip", func(t *testing.T) {
		db := newCampaignReviewIntegrationDB(t, dsn)
		repo := NewCampaignReviewPreviewAttemptRepository(db)
		ctx := context.Background()
		attempt := &models.CampaignReviewPreviewAttempt{
			CampaignID: 7, CustomerID: 8, IdempotencyKey: "client-key-1",
			InputFingerprint: strings.Repeat("a", 64), Recipient: "+989121234567",
			InputSnapshot: []byte(`{"title":"draft"}`), Preparation: []byte(`{"body":"rendered"}`),
			PreparationState: models.CampaignReviewPreviewPreparationCompleted,
			ReviewState:      models.CampaignReviewPreviewReviewCompleted,
			DeliveryState:    models.CampaignReviewPreviewDeliveryNotStarted,
		}
		if err := repo.Claim(ctx, attempt); err != nil {
			t.Fatalf("claim preview attempt: %v", err)
		}
		if attempt.ID == 0 {
			t.Fatal("claim did not assign attempt id")
		}
		duplicate := *attempt
		duplicate.ID = 0
		duplicate.InputFingerprint = strings.Repeat("b", 64)
		if err := repo.Claim(ctx, &duplicate); !errors.Is(err, ErrCampaignReviewPreviewAttemptExists) {
			t.Fatalf("duplicate idempotency claim error = %v", err)
		}
		stored, err := repo.ByIdempotencyKey(ctx, 8, "client-key-1")
		if err != nil {
			t.Fatalf("load preview attempt: %v", err)
		}
		if stored.ID != attempt.ID || stored.InputFingerprint != attempt.InputFingerprint || stored.Recipient != attempt.Recipient {
			t.Fatalf("duplicate claim changed the original attempt: %+v", stored)
		}
		zero := 0
		incomplete := false
		stored.TotalPoints = &zero
		stored.ScoreComplete = &incomplete
		stored.FinalResult = stringPtr("approved")
		stored.DeliveryState = models.CampaignReviewPreviewDeliveryClaimed
		if err := repo.Update(ctx, stored); err != nil {
			t.Fatalf("update preview attempt: %v", err)
		}
		stored, err = repo.ByIdempotencyKey(ctx, 8, "client-key-1")
		if err != nil {
			t.Fatalf("reload preview attempt: %v", err)
		}
		if stored.TotalPoints == nil || *stored.TotalPoints != 0 || stored.ScoreComplete == nil || *stored.ScoreComplete {
			t.Fatalf("preview zero values did not round-trip: %v/%v", stored.TotalPoints, stored.ScoreComplete)
		}
		if stored.DeliveryState != models.CampaignReviewPreviewDeliveryClaimed {
			t.Fatalf("preview delivery state = %q, want claimed", stored.DeliveryState)
		}
		if stored.PreparationState != models.CampaignReviewPreviewPreparationCompleted || stored.ReviewState != models.CampaignReviewPreviewReviewCompleted {
			t.Fatalf("preview preparation/review states = %q/%q", stored.PreparationState, stored.ReviewState)
		}
		invalidStateInsert := `INSERT INTO campaign_review_preview_attempts
			(campaign_id, customer_id, idempotency_key, input_fingerprint, recipient, preparation_state)
			VALUES (?, ?, ?, ?, ?, ?)`
		if err := db.Exec(invalidStateInsert, 7, 10, "invalid-state-key", strings.Repeat("d", 64), "+989121234568", "sent").Error; err == nil {
			t.Fatal("an unknown preview preparation state must be rejected")
		}
		var regularRows int64
		if err := db.Model(&models.CampaignReview{}).Where("campaign_id = ?", 7).Count(&regularRows).Error; err != nil {
			t.Fatal(err)
		}
		if regularRows != 0 {
			t.Fatal("preview attempt created a regular campaign review row")
		}
	})

	t.Run("preview transitions are guarded and single use", func(t *testing.T) {
		db := newCampaignReviewIntegrationDB(t, dsn)
		repo := NewCampaignReviewPreviewAttemptRepository(db)
		ctx := context.Background()
		key := "client-key-concurrent"
		fingerprint := strings.Repeat("f", 64)
		attempts := []*models.CampaignReviewPreviewAttempt{
			{
				CampaignID: 7, CustomerID: 8, IdempotencyKey: key,
				InputFingerprint: fingerprint, Recipient: "+989121234567",
				PreparationState: models.CampaignReviewPreviewPreparationPending,
				ReviewState:      models.CampaignReviewPreviewReviewPending,
				DeliveryState:    models.CampaignReviewPreviewDeliveryNotStarted,
			},
			{
				CampaignID: 7, CustomerID: 8, IdempotencyKey: key,
				InputFingerprint: fingerprint, Recipient: "+989121234567",
				PreparationState: models.CampaignReviewPreviewPreparationPending,
				ReviewState:      models.CampaignReviewPreviewReviewPending,
				DeliveryState:    models.CampaignReviewPreviewDeliveryNotStarted,
			},
		}

		results := make(chan error, len(attempts))
		start := make(chan struct{})
		for _, attempt := range attempts {
			go func(attempt *models.CampaignReviewPreviewAttempt) {
				<-start
				results <- repo.Claim(ctx, attempt)
			}(attempt)
		}
		close(start)
		var claimed, conflicted int
		for range attempts {
			err := <-results
			switch {
			case err == nil:
				claimed++
			case errors.Is(err, ErrCampaignReviewPreviewAttemptExists):
				conflicted++
			default:
				t.Fatalf("concurrent claim error = %v", err)
			}
		}
		if claimed != 1 || conflicted != 1 {
			t.Fatalf("concurrent claims = claimed:%d conflicted:%d, want 1/1", claimed, conflicted)
		}

		stored, err := repo.ByIdempotencyKey(ctx, 8, key)
		if err != nil {
			t.Fatalf("load claimed attempt: %v", err)
		}
		stored.Preparation = []byte(`{"body":"rendered"}`)
		stored.PreparationState = models.CampaignReviewPreviewPreparationCompleted
		if err := repo.CompletePreparation(ctx, stored); err != nil {
			t.Fatalf("complete preparation: %v", err)
		}
		if err := repo.CompletePreparation(ctx, stored); !errors.Is(err, ErrCampaignReviewPreviewAttemptTransition) {
			t.Fatalf("second preparation completion error = %v", err)
		}
		if err := repo.ClaimDelivery(ctx, stored.ID); !errors.Is(err, ErrCampaignReviewPreviewAttemptTransition) {
			t.Fatalf("delivery before review approval error = %v", err)
		}

		if err := repo.ClaimReview(ctx, stored.ID); err != nil {
			t.Fatalf("claim review: %v", err)
		}
		if err := repo.ClaimReview(ctx, stored.ID); !errors.Is(err, ErrCampaignReviewPreviewAttemptTransition) {
			t.Fatalf("second review claim error = %v", err)
		}
		zero := 0
		complete := true
		stored.ReviewState = models.CampaignReviewPreviewReviewCompleted
		stored.FinalResult = stringPtr(models.CampaignReviewFinalResultApproved)
		stored.TotalPoints = &zero
		stored.ScoreComplete = &complete
		stored.Criteria = []byte(`[{"code":"R01","status":"clear"}]`)
		if err := repo.CompleteReview(ctx, stored); err != nil {
			t.Fatalf("complete review: %v", err)
		}
		if err := repo.CompleteReview(ctx, stored); !errors.Is(err, ErrCampaignReviewPreviewAttemptTransition) {
			t.Fatalf("second review completion error = %v", err)
		}

		if err := repo.ClaimDelivery(ctx, stored.ID); err != nil {
			t.Fatalf("claim delivery: %v", err)
		}
		if err := repo.ClaimDelivery(ctx, stored.ID); !errors.Is(err, ErrCampaignReviewPreviewAttemptTransition) {
			t.Fatalf("second delivery claim error = %v", err)
		}
		if err := repo.RecordDelivery(ctx, stored.ID, models.CampaignReviewPreviewDeliveryNotStarted, ""); !errors.Is(err, ErrCampaignReviewPreviewAttemptTransition) {
			t.Fatalf("invalid delivery record error = %v", err)
		}
		if err := repo.RecordDelivery(ctx, stored.ID, models.CampaignReviewPreviewDeliveryUncertain, "DELIVERY_UNCERTAIN"); err != nil {
			t.Fatalf("record uncertain delivery: %v", err)
		}
		if err := repo.RecordDelivery(ctx, stored.ID, models.CampaignReviewPreviewDeliveryAccepted, ""); !errors.Is(err, ErrCampaignReviewPreviewAttemptTransition) {
			t.Fatalf("second delivery record error = %v", err)
		}

		stored, err = repo.ByIdempotencyKey(ctx, 8, key)
		if err != nil {
			t.Fatalf("reload attempt: %v", err)
		}
		if stored.DeliveryState != models.CampaignReviewPreviewDeliveryUncertain ||
			stored.TechnicalErrorCode == nil || *stored.TechnicalErrorCode != "DELIVERY_UNCERTAIN" {
			t.Fatalf("guarded delivery outcome = %q/%v", stored.DeliveryState, stored.TechnicalErrorCode)
		}
		if stored.ScoreComplete == nil || !*stored.ScoreComplete || stored.FinalResult == nil ||
			*stored.FinalResult != models.CampaignReviewFinalResultApproved {
			t.Fatalf("approved review facts were not preserved: %+v", stored)
		}
	})

	t.Run("notification claim deduplicates normalized recipients", func(t *testing.T) {
		db := newCampaignReviewIntegrationDB(t, dsn)
		repo := NewCampaignReviewNotificationRepository(db)
		ctx := context.Background()
		notification := &models.CampaignReviewNotification{
			CampaignID: 9, NotificationType: "creator_suspicious",
			Recipient: "+989121234567", DeliveryState: models.CampaignReviewNotificationPending,
		}
		if err := repo.Claim(ctx, notification); err != nil {
			t.Fatalf("claim notification: %v", err)
		}
		duplicate := *notification
		duplicate.ID = 0
		if err := repo.Claim(ctx, &duplicate); !errors.Is(err, ErrCampaignReviewNotificationExists) {
			t.Fatalf("duplicate notification claim error = %v", err)
		}
		attempted := time.Date(2026, 8, 9, 10, 11, 12, 0, time.UTC)
		notification.DeliveryState = models.CampaignReviewNotificationAccepted
		notification.AttemptedAt = &attempted
		if err := repo.Update(ctx, notification); err != nil {
			t.Fatalf("update notification delivery: %v", err)
		}
		stored, err := repo.ByRecipient(ctx, 9, "creator_suspicious", "+989121234567")
		if err != nil {
			t.Fatalf("load notification: %v", err)
		}
		if stored.ID != notification.ID || stored.DeliveryState != models.CampaignReviewNotificationAccepted || stored.AttemptedAt == nil || !stored.AttemptedAt.Equal(attempted) {
			t.Fatalf("notification did not round-trip: %+v", stored)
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

	t.Run("changed campaign invalidates completed preview review", func(t *testing.T) {
		db := newCampaignReviewIntegrationDB(t, dsn)
		repo := NewCampaignReviewPreviewAttemptRepository(db)
		ctx := context.Background()
		complete := true
		attempt := &models.CampaignReviewPreviewAttempt{
			CampaignID: 7, CustomerID: 8, IdempotencyKey: "campaign-changed-after-review",
			InputFingerprint: strings.Repeat("e", 64), Recipient: "+989121234567",
			PreparationState: models.CampaignReviewPreviewPreparationCompleted,
			ReviewState:      models.CampaignReviewPreviewReviewCompleted,
			FinalResult:      stringPtr(models.CampaignReviewFinalResultApproved),
			ScoreComplete:    &complete,
			DeliveryState:    models.CampaignReviewPreviewDeliveryNotStarted,
		}
		if err := repo.Claim(ctx, attempt); err != nil {
			t.Fatalf("claim preview attempt: %v", err)
		}
		if err := repo.InvalidateReview(ctx, attempt.ID, "CAMPAIGN_INPUTS_CHANGED"); err != nil {
			t.Fatalf("invalidate stale preview review: %v", err)
		}
		if err := repo.ClaimDelivery(ctx, attempt.ID); !errors.Is(err, ErrCampaignReviewPreviewAttemptTransition) {
			t.Fatalf("delivery claim after invalidation = %v, want guarded transition error", err)
		}
		stored, err := repo.ByIdempotencyKey(ctx, 8, attempt.IdempotencyKey)
		if err != nil {
			t.Fatalf("reload invalidated attempt: %v", err)
		}
		if stored.ReviewState != models.CampaignReviewPreviewReviewFailed ||
			stored.TechnicalErrorCode == nil || *stored.TechnicalErrorCode != "CAMPAIGN_INPUTS_CHANGED" ||
			stored.FinalResult == nil || *stored.FinalResult != models.CampaignReviewFinalResultApproved {
			t.Fatalf("invalidated attempt did not preserve the review result: %+v", stored)
		}
	})
}

func newCampaignReviewIntegrationDB(t *testing.T, dsn string) *gorm.DB {
	return newCampaignReviewIntegrationDBWithAudit(t, dsn, true)
}

func newCampaignReviewIntegrationDBBeforeAudit(t *testing.T, dsn string) *gorm.DB {
	return newCampaignReviewIntegrationDBWithAudit(t, dsn, false)
}

func newCampaignReviewIntegrationDBWithAudit(t *testing.T, dsn string, withAudit bool) *gorm.DB {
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
SELECT generate_series, 'waiting-for-approval', 1000, 1000 FROM generate_series(1, 10);`).Error; err != nil {
		t.Fatalf("create campaign integration tables: %v", err)
	}

	migration, err := os.ReadFile("../migrations/0184_create_campaign_reviews.sql")
	if err != nil {
		t.Fatalf("read review migration: %v", err)
	}
	if err := db.Exec(string(migration)).Error; err != nil {
		t.Fatalf("run review migration: %v", err)
	}
	if withAudit {
		applyCampaignReviewAuditMigration(t, db)
	}
	return db
}

func applyCampaignReviewAuditMigration(t *testing.T, db *gorm.DB) {
	t.Helper()
	migration, err := os.ReadFile("../migrations/0185_extend_campaign_review_audit.sql")
	if err != nil {
		t.Fatalf("read review audit migration: %v", err)
	}
	if err := db.Exec(string(migration)).Error; err != nil {
		t.Fatalf("run review audit migration: %v", err)
	}
}

func stringPtr(value string) *string { return &value }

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
	renderedBody := "Rendered integration body"
	destination := "https://jo1n.ir/{uid}"
	shortenerHost := "jo1n.ir"
	linePriceFactor := 1.5
	segmentFactor := 0.75
	partCount := 2
	return models.CampaignReviewInput{
		ReviewType:          "regular",
		AccountUUID:         fmt.Sprintf("3f0f5e1c-0000-0000-0000-%012d", campaignID),
		RenderedBody:        &renderedBody,
		DestinationTemplate: &destination,
		ShortenerHost:       &shortenerHost,
		LinePriceFactor:     &linePriceFactor,
		SegmentFactor:       &segmentFactor,
		PartCount:           &partCount,
		PolicyVersion:       "policy-test-v1",
		CampaignID:          campaignID,
		CampaignUUID:        fmt.Sprintf("1f0f5e1c-0000-0000-0000-%012d", campaignID),
		CustomerID:          1,
		Platform:            models.CampaignPlatformSMS,
		Phase:               models.CampaignPhaseTest,
		Title:               "Integration campaign",
		Content:             "Integration content",
		TotalCost:           1000,
	}
}

func TestCampaignReviewRecoveryIntegration(t *testing.T) {
	dsn := os.Getenv("YAMATA_CAMPAIGN_REVIEW_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("YAMATA_CAMPAIGN_REVIEW_TEST_POSTGRES_DSN is not set")
	}
	db := newCampaignReviewIntegrationDB(t, dsn)
	ctx := context.Background()
	reviews := NewCampaignReviewRepository(db)
	now := time.Now().UTC()
	rollback := errors.New("finalization failed")
	err := WithTransaction(ctx, db, func(txCtx context.Context) error {
		review, err := models.NewCampaignReview(campaignReviewIntegrationInput(3), now)
		if err != nil {
			return err
		}
		if err := reviews.Create(txCtx, review); err != nil {
			return err
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatalf("finalization rollback: %v", err)
	}
	if _, err := reviews.ByCampaignID(ctx, 3); !errors.Is(err, ErrCampaignReviewNotFound) {
		t.Fatalf("review survived rollback: %v", err)
	}
	stale := createCampaignReview(t, reviews, campaignReviewIntegrationInput(1), now.Add(-time.Hour))
	if ok, err := reviews.ClaimApproval(ctx, 1, now.Add(-time.Hour)); err != nil || !ok {
		t.Fatalf("claim approval: %v, %v", ok, err)
	}
	createCampaignReview(t, reviews, campaignReviewIntegrationInput(2), now)
	tests := []struct {
		key, prep, review, delivery        string
		fresh                              bool
		wantPrep, wantReview, wantDelivery string
	}{
		{"preparing", "pending", "pending", "not_started", false, "failed", "failed", "not_started"},
		{"prepared", "completed", "pending", "not_started", false, "completed", "failed", "not_started"},
		{"reviewing", "completed", "processing", "not_started", false, "completed", "failed", "not_started"},
		{"sending", "completed", "completed", "claimed", false, "completed", "completed", "uncertain"},
		{"resumable", "completed", "completed", "not_started", false, "completed", "completed", "not_started"},
		{"long-request", "completed", "processing", "not_started", false, "completed", "processing", "not_started"},
		{"recent", "completed", "processing", "not_started", true, "completed", "processing", "not_started"},
		{"accepted", "completed", "completed", "accepted", false, "completed", "completed", "accepted"},
	}
	for _, tc := range tests {
		at := now.Add(-time.Hour)
		if tc.fresh {
			at = now
		}
		err := db.Exec(`INSERT INTO campaign_review_preview_attempts
		(campaign_id,customer_id,idempotency_key,input_fingerprint,recipient,preparation_state,review_state,delivery_state,updated_at)
		VALUES(1,1,?,repeat('a',64),'recipient',?,?,?,?)`, tc.key, tc.prep, tc.review, tc.delivery, at).Error
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Exec(`UPDATE campaign_review_preview_attempts SET input_snapshot = jsonb_build_object('recovery_not_before_unix', ?::bigint) WHERE idempotency_key = 'long-request'`, now.Add(time.Hour).Unix()).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := RecoverInterruptedCampaignReviews(ctx, db, now.Add(-time.Minute), now.Add(-time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	got, err := reviews.ByCampaignID(ctx, 1)
	if err != nil || got.Progress != models.CampaignReviewProgressManualReview || got.ApprovalProgress == nil || *got.ApprovalProgress != models.CampaignReviewApprovalFailed || got.ScoreComplete == nil || *got.ScoreComplete {
		t.Fatalf("recovered row: %+v, %v", got, err)
	}
	if err := reviews.Update(ctx, stale); !errors.Is(err, models.ErrCampaignReviewClosed) {
		t.Fatalf("late stage update: %v", err)
	}
	got, err = reviews.ByCampaignID(ctx, 2)
	if err != nil || got.Progress != models.CampaignReviewProgressProcessing {
		t.Fatalf("recent review: %+v, %v", got, err)
	}
	previews := NewCampaignReviewPreviewAttemptRepository(db)
	for _, tc := range tests {
		a, err := previews.ByIdempotencyKey(ctx, 1, tc.key)
		if err != nil {
			t.Fatal(err)
		}
		if string(a.PreparationState) != tc.wantPrep || string(a.ReviewState) != tc.wantReview || string(a.DeliveryState) != tc.wantDelivery {
			t.Errorf("%s: %s/%s/%s", tc.key, a.PreparationState, a.ReviewState, a.DeliveryState)
		}
		if tc.key == "sending" {
			if err := previews.RecordDelivery(ctx, a.ID, models.CampaignReviewPreviewDeliveryAccepted, ""); !errors.Is(err, ErrCampaignReviewPreviewAttemptTransition) {
				t.Errorf("late completion: %v", err)
			}
		}
	}
}

func TestCampaignReviewResolutionIntegration(t *testing.T) {
	dsn := os.Getenv("YAMATA_CAMPAIGN_REVIEW_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("isolated PostgreSQL required")
	}
	db := newCampaignReviewIntegrationDB(t, dsn)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	repo := NewCampaignReviewRepository(db)
	now := time.Now().UTC()
	review, err := models.NewCampaignReview(campaignReviewIntegrationInput(1), now)
	if err != nil {
		t.Fatal(err)
	}
	tx := db.WithContext(ctx).Begin()
	defer tx.Rollback()
	if err := tx.Exec("UPDATE campaigns SET status='rejected' WHERE id=1").Error; err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- repo.Create(ctx, review) }()
	if err := tx.Commit().Error; err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, ErrCampaignReviewNotPending) {
		t.Fatalf("review after resolution: %v", err)
	}
	if _, err := repo.ByCampaignID(ctx, 1); !errors.Is(err, ErrCampaignReviewNotFound) {
		t.Fatalf("resolved campaign review: %v", err)
	}

	for id := uint(2); id <= 5; id++ {
		createCampaignReview(t, repo, campaignReviewIntegrationInput(id), now)
	}
	if err := db.Exec(`UPDATE campaigns SET status='cancelled' WHERE id IN (2,4,5);
UPDATE campaign_reviews SET progress='manual_review', approval_progress='failed' WHERE campaign_id=2;
UPDATE campaign_reviews SET progress='superseded', approval_progress='in_progress' WHERE campaign_id=4;
UPDATE campaign_reviews SET progress='approved', approval_progress='approved' WHERE campaign_id=5;`).Error; err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile("../migrations/0194_reconcile_resolved_campaign_reviews.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(string(migration)).Error; err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id                 uint
		progress, approval string
	}{{2, "superseded", "failed"}, {3, "processing", ""}, {4, "superseded", ""}, {5, "approved", "approved"}} {
		r, err := repo.ByCampaignID(ctx, tc.id)
		if err != nil {
			t.Fatal(err)
		}
		var approval string
		if r.ApprovalProgress != nil {
			approval = string(*r.ApprovalProgress)
		}
		if string(r.Progress) != tc.progress || approval != tc.approval {
			t.Fatalf("campaign %d: progress=%s approval=%s", tc.id, r.Progress, approval)
		}
	}
	if err := db.Exec("UPDATE campaign_reviews SET approval_progress='in_progress' WHERE campaign_id=4").Error; err == nil {
		t.Fatal("superseded row accepted a live approval claim")
	}
}
