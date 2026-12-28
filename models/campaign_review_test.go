package models

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestReviewDecisionClassification(t *testing.T) {
	cases := []struct {
		name               string
		decision           ReviewDecision
		wantClassification string
		wantPassed         bool
	}{
		{"pass", ReviewPass, CampaignReviewClassificationNotSuspicious, true},
		{"suspicious", ReviewSuspicious, CampaignReviewClassificationSuspicious, false},
		{"unconfigured", ReviewUnconfigured, CampaignReviewClassificationUnclassified, false},
		{"zero value", ReviewDecision(""), CampaignReviewClassificationUnclassified, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.decision.Classification(); got != tc.wantClassification {
				t.Fatalf("Classification() = %q, want %q", got, tc.wantClassification)
			}
			if got := tc.decision.Passed(); got != tc.wantPassed {
				t.Fatalf("Passed() = %v, want %v", got, tc.wantPassed)
			}
		})
	}
}

// The classification strings are an external contract: administrators filter on
// them, so the exact values are pinned here.
func TestCampaignReviewClassificationValues(t *testing.T) {
	if got, want := CampaignReviewClassificationSuspicious, "ratingSystem_suspicious"; got != want {
		t.Fatalf("suspicious classification = %q, want %q", got, want)
	}
	if got, want := CampaignReviewClassificationNotSuspicious, "ratingSystem_not_suspicious"; got != want {
		t.Fatalf("not-suspicious classification = %q, want %q", got, want)
	}
	if got, want := CampaignReviewClassificationUnclassified, "unclassified"; got != want {
		t.Fatalf("unclassified classification = %q, want %q", got, want)
	}
}

func TestReviewDecisionAndStageValidity(t *testing.T) {
	for _, decision := range []ReviewDecision{ReviewPass, ReviewSuspicious, ReviewUnconfigured} {
		if !decision.Valid() {
			t.Fatalf("decision %q should be valid", decision)
		}
	}
	for _, decision := range []ReviewDecision{"", "approved", "PASS"} {
		if decision.Valid() {
			t.Fatalf("decision %q should be invalid", decision)
		}
	}
	for _, stage := range []CampaignReviewStage{CampaignReviewStageAlgorithmic, CampaignReviewStageAI} {
		if !stage.Valid() {
			t.Fatalf("stage %q should be valid", stage)
		}
	}
	if CampaignReviewStage("manual").Valid() {
		t.Fatal("unknown stage should be invalid")
	}
}

func TestCampaignReviewInputHashIsStableAndSensitive(t *testing.T) {
	scheduledAt := time.Date(2026, 1, 2, 3, 4, 5, 0, time.FixedZone("Tehran", 3*60*60))
	input := CampaignReviewInput{
		CampaignID:   7,
		CampaignUUID: "1f0f5e1c-0000-0000-0000-000000000007",
		CustomerID:   3,
		Platform:     CampaignPlatformSMS,
		Phase:        CampaignPhaseTest,
		Title:        "Campaign title",
		Content:      "Campaign content",
		ScheduleAt:   &scheduledAt,
		TotalCost:    1500,
	}

	first, err := input.Hash()
	if err != nil {
		t.Fatalf("Hash() error = %v", err)
	}
	if len(first) != 64 {
		t.Fatalf("Hash() = %q, want 64 hex characters", first)
	}
	second, err := input.Hash()
	if err != nil {
		t.Fatalf("Hash() error = %v", err)
	}
	if first != second {
		t.Fatalf("Hash() is not stable: %q != %q", first, second)
	}

	changed := input
	changed.Content = "Different content"
	changedHash, err := changed.Hash()
	if err != nil {
		t.Fatalf("Hash() error = %v", err)
	}
	if changedHash == first {
		t.Fatal("Hash() did not change when reviewed content changed")
	}

	// The same instant in another location must hash identically.
	utc := scheduledAt.UTC()
	sameInstant := input
	sameInstant.ScheduleAt = &utc
	sameInstantHash, err := sameInstant.Hash()
	if err != nil {
		t.Fatalf("Hash() error = %v", err)
	}
	if sameInstantHash != first {
		t.Fatalf("Hash() depends on the time location: %q != %q", sameInstantHash, first)
	}
}

func TestCampaignReviewStageErrorMessage(t *testing.T) {
	stageErr := &CampaignReviewStageError{Code: "PROVIDER_ERROR", Message: "timeout"}
	if got := stageErr.Error(); !strings.Contains(got, "PROVIDER_ERROR") || !strings.Contains(got, "timeout") {
		t.Fatalf("Error() = %q, want code and message", got)
	}
	var missing *CampaignReviewStageError
	if got := missing.Error(); got != "" {
		t.Fatalf("nil Error() = %q, want empty string", got)
	}
}

func TestClassifyCampaignReview(t *testing.T) {
	decision := func(value ReviewDecision) *ReviewDecision { return &value }

	cases := []struct {
		name        string
		algorithmic *ReviewDecision
		ai          *ReviewDecision
		want        string
	}{
		{"both pass", decision(ReviewPass), decision(ReviewPass), CampaignReviewClassificationNotSuspicious},
		{"algorithmic suspicious", decision(ReviewSuspicious), decision(ReviewPass), CampaignReviewClassificationSuspicious},
		{"ai suspicious", decision(ReviewPass), decision(ReviewSuspicious), CampaignReviewClassificationSuspicious},
		{"both suspicious", decision(ReviewSuspicious), decision(ReviewSuspicious), CampaignReviewClassificationSuspicious},
		{"algorithmic unconfigured", decision(ReviewUnconfigured), decision(ReviewPass), CampaignReviewClassificationUnclassified},
		{"ai unconfigured", decision(ReviewPass), decision(ReviewUnconfigured), CampaignReviewClassificationUnclassified},
		{"both unconfigured", decision(ReviewUnconfigured), decision(ReviewUnconfigured), CampaignReviewClassificationUnclassified},
		{"algorithmic missing", nil, decision(ReviewPass), CampaignReviewClassificationUnclassified},
		{"ai missing", decision(ReviewPass), nil, CampaignReviewClassificationUnclassified},
		{"both missing", nil, nil, CampaignReviewClassificationUnclassified},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ClassifyCampaignReview(tc.algorithmic, tc.ai); got != tc.want {
				t.Fatalf("ClassifyCampaignReview() = %q, want %q", got, tc.want)
			}
			review := CampaignReview{AlgorithmicDecision: tc.algorithmic, AIDecision: tc.ai}
			if got := review.Classification(); got != tc.want {
				t.Fatalf("CampaignReview.Classification() = %q, want %q", got, tc.want)
			}
			summary := CampaignReviewSummary{AlgorithmicDecision: tc.algorithmic, AIDecision: tc.ai}
			if got := summary.Classification(); got != tc.want {
				t.Fatalf("CampaignReviewSummary.Classification() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestClassifyCampaignReviewFinalResult(t *testing.T) {
	pass := ReviewPass
	suspicious := ReviewSuspicious
	value := func(v string) *string { return &v }

	cases := []struct {
		name        string
		finalResult *string
		algorithmic *ReviewDecision
		ai          *ReviewDecision
		want        string
	}{
		{"approved wins over stage fallback", value(CampaignReviewFinalResultApproved), &suspicious, &pass, CampaignReviewClassificationNotSuspicious},
		{"suspicious wins over stage pass", value(CampaignReviewFinalResultSuspicious), &pass, &pass, CampaignReviewClassificationSuspicious},
		{"legacy rows use stage decisions", nil, &pass, &pass, CampaignReviewClassificationNotSuspicious},
		{"malformed final result stays unclassified", value("unknown"), &pass, &pass, CampaignReviewClassificationUnclassified},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			review := CampaignReview{FinalResult: tc.finalResult, AlgorithmicDecision: tc.algorithmic, AIDecision: tc.ai}
			if got := review.Classification(); got != tc.want {
				t.Fatalf("CampaignReview.Classification() = %q, want %q", got, tc.want)
			}
			summary := CampaignReviewSummary{FinalResult: tc.finalResult, AlgorithmicDecision: tc.algorithmic, AIDecision: tc.ai}
			if got := summary.Classification(); got != tc.want {
				t.Fatalf("CampaignReviewSummary.Classification() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCampaignReviewRecordFinalResult(t *testing.T) {
	now := time.Date(2026, 6, 7, 8, 9, 10, 0, time.UTC)
	review, err := NewCampaignReview(CampaignReviewInput{CampaignID: 21}, now)
	if err != nil {
		t.Fatalf("NewCampaignReview() error = %v", err)
	}
	outcome := CampaignReviewFinalOutcome{
		Result:      CampaignReviewFinalResultSuspicious,
		Explanation: "S03: No brand is mentioned (+1); S04: Destination does not relate to a mentioned brand (+2)",
		TotalPoints: 3,
		Complete:    true,
		Criteria: []CampaignReviewCriterion{{
			Code: "S03", Source: "ai", Status: "matched", Description: "No brand is mentioned", Points: 1,
		}},
	}
	if err := review.RecordFinalResult(outcome, now); err != nil {
		t.Fatalf("RecordFinalResult() error = %v", err)
	}
	if review.FinalResult == nil || *review.FinalResult != CampaignReviewFinalResultSuspicious {
		t.Fatalf("FinalResult = %v", review.FinalResult)
	}
	if review.TotalPoints == nil || *review.TotalPoints != 3 || review.ScoreComplete == nil || !*review.ScoreComplete {
		t.Fatalf("points/completeness = %v/%v", review.TotalPoints, review.ScoreComplete)
	}
	if review.CurrentStage != nil {
		t.Fatalf("CurrentStage = %v, want nil", review.CurrentStage)
	}
	var criteria []CampaignReviewCriterion
	if err := json.Unmarshal(review.Criteria, &criteria); err != nil {
		t.Fatalf("criteria are not JSON: %v", err)
	}
	if len(criteria) != 1 || criteria[0].Code != "S03" || criteria[0].Points != 1 {
		t.Fatalf("criteria = %+v", criteria)
	}

	if err := review.RecordFinalResult(CampaignReviewFinalOutcome{Result: "unknown"}, now); err == nil {
		t.Fatal("RecordFinalResult() accepted an unknown result")
	}
	if err := review.RecordFinalResult(CampaignReviewFinalOutcome{
		Result:      CampaignReviewFinalResultApproved,
		TotalPoints: -1,
	}, now); err == nil {
		t.Fatal("RecordFinalResult() accepted negative points")
	}
	if err := (*CampaignReview)(nil).RecordFinalResult(outcome, now); err == nil {
		t.Fatal("RecordFinalResult() on a nil review should fail")
	}
}

func TestCampaignReviewProgressValidAndTerminal(t *testing.T) {
	for _, progress := range []CampaignReviewProgress{
		CampaignReviewProgressProcessing,
		CampaignReviewProgressManualReview,
		CampaignReviewProgressApproved,
		CampaignReviewProgressSuperseded,
	} {
		if !progress.Valid() {
			t.Fatalf("progress %q should be valid", progress)
		}
	}
	for _, progress := range []CampaignReviewProgress{"", "done", "APPROVED"} {
		if progress.Valid() {
			t.Fatalf("progress %q should be invalid", progress)
		}
		if _, err := progress.Value(); err == nil {
			t.Fatalf("Value() should reject invalid progress %q", progress)
		}
	}
	if !CampaignReviewProgressApproved.Terminal() || !CampaignReviewProgressSuperseded.Terminal() {
		t.Fatal("resolved reviews should be terminal")
	}
	if CampaignReviewProgressProcessing.Terminal() || CampaignReviewProgressManualReview.Terminal() {
		t.Fatal("unresolved reviews must not be terminal")
	}

	var scanned CampaignReviewProgress
	if err := scanned.Scan("manual_review"); err != nil {
		t.Fatalf("Scan(string) error = %v", err)
	}
	if scanned != CampaignReviewProgressManualReview {
		t.Fatalf("Scan(string) = %q, want %q", scanned, CampaignReviewProgressManualReview)
	}
	if err := scanned.Scan([]byte("approved")); err != nil {
		t.Fatalf("Scan([]byte) error = %v", err)
	}
	if scanned != CampaignReviewProgressApproved {
		t.Fatalf("Scan([]byte) = %q, want %q", scanned, CampaignReviewProgressApproved)
	}
	if err := scanned.Scan(nil); err != nil {
		t.Fatalf("Scan(nil) error = %v", err)
	}
	if scanned != "" {
		t.Fatalf("Scan(nil) = %q, want empty", scanned)
	}
	if err := scanned.Scan(42); err == nil {
		t.Fatal("Scan(int) should fail")
	}
}

func TestNewCampaignReviewFreezesInput(t *testing.T) {
	renderedBody := "Rendered campaign body"
	destination := "https://jo1n.ir/{uid}"
	shortenerHost := "jo1n.ir"
	linePriceFactor := 1.5
	segmentFactor := 0.75
	partCount := 2
	input := CampaignReviewInput{
		ReviewType:          "regular",
		AccountUUID:         "3f0f5e1c-0000-0000-0000-000000000004",
		RenderedBody:        &renderedBody,
		DestinationTemplate: &destination,
		ShortenerHost:       &shortenerHost,
		LinePriceFactor:     &linePriceFactor,
		SegmentFactor:       &segmentFactor,
		PartCount:           &partCount,
		PolicyVersion:       "policy-v7",
		CampaignID:          12,
		CampaignUUID:        "1f0f5e1c-0000-0000-0000-000000000012",
		CustomerID:          4,
		Platform:            CampaignPlatformSMS,
		Phase:               CampaignPhaseExecution,
		Title:               "Frozen title",
		Content:             "Frozen content",
		TotalCost:           2500,
	}
	at := time.Date(2026, 2, 3, 4, 5, 6, 0, time.FixedZone("Tehran", 3*60*60))

	review, err := NewCampaignReview(input, at)
	if err != nil {
		t.Fatalf("NewCampaignReview() error = %v", err)
	}
	if review.CampaignID != input.CampaignID {
		t.Fatalf("CampaignID = %d, want %d", review.CampaignID, input.CampaignID)
	}
	if review.Progress != CampaignReviewProgressProcessing {
		t.Fatalf("Progress = %q, want %q", review.Progress, CampaignReviewProgressProcessing)
	}
	if review.CurrentStage == nil || *review.CurrentStage != CampaignReviewStageAlgorithmic {
		t.Fatalf("CurrentStage = %v, want algorithmic", review.CurrentStage)
	}
	if review.AlgorithmicDecision != nil || review.AIDecision != nil {
		t.Fatal("a fresh review must not record a decision for any stage")
	}
	if review.Classification() != CampaignReviewClassificationUnclassified {
		t.Fatalf("fresh review classification = %q, want unclassified", review.Classification())
	}
	if !review.CreatedAt.Equal(at.UTC()) || !review.UpdatedAt.Equal(at.UTC()) {
		t.Fatalf("timestamps = %v/%v, want %v", review.CreatedAt, review.UpdatedAt, at.UTC())
	}

	wantHash, err := input.Hash()
	if err != nil {
		t.Fatalf("Hash() error = %v", err)
	}
	if review.InputHash != wantHash {
		t.Fatalf("InputHash = %q, want %q", review.InputHash, wantHash)
	}
	var snapshot CampaignReviewInput
	if err := json.Unmarshal(review.InputSnapshot, &snapshot); err != nil {
		t.Fatalf("InputSnapshot is not valid JSON: %v", err)
	}
	if snapshot.Title != input.Title || snapshot.Content != input.Content || snapshot.TotalCost != input.TotalCost ||
		snapshot.ReviewType != input.ReviewType || snapshot.AccountUUID != input.AccountUUID ||
		snapshot.RenderedBody == nil || *snapshot.RenderedBody != renderedBody ||
		snapshot.DestinationTemplate == nil || *snapshot.DestinationTemplate != destination ||
		snapshot.ShortenerHost == nil || *snapshot.ShortenerHost != shortenerHost ||
		snapshot.LinePriceFactor == nil || *snapshot.LinePriceFactor != linePriceFactor ||
		snapshot.SegmentFactor == nil || *snapshot.SegmentFactor != segmentFactor ||
		snapshot.PartCount == nil || *snapshot.PartCount != partCount || snapshot.PolicyVersion != input.PolicyVersion {
		t.Fatalf("InputSnapshot = %+v, want reviewed input", snapshot)
	}
	snapshotHash, err := snapshot.Hash()
	if err != nil {
		t.Fatalf("snapshot Hash() error = %v", err)
	}
	if snapshotHash != review.InputHash {
		t.Fatalf("snapshot hash = %q, want %q", snapshotHash, review.InputHash)
	}
}

func TestCampaignReviewRecordAlgorithmicResult(t *testing.T) {
	review := &CampaignReview{}
	at := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

	result := CampaignReviewAlgorithmicResult{
		Decision:            ReviewSuspicious,
		SuspiciousnessScore: nil,
		Explanation:         "matched keyword rule",
		RuleContributions: []CampaignReviewRuleContribution{
			{RuleCode: "keyword-match", Decision: ReviewSuspicious},
		},
	}
	if err := review.RecordAlgorithmicResult(result, at); err != nil {
		t.Fatalf("RecordAlgorithmicResult() error = %v", err)
	}
	if review.AlgorithmicDecision == nil || *review.AlgorithmicDecision != ReviewSuspicious {
		t.Fatalf("AlgorithmicDecision = %v, want suspicious", review.AlgorithmicDecision)
	}
	if review.AlgorithmicScore != nil {
		t.Fatal("a missing suspiciousness score must stay nil, not become zero")
	}
	if review.AlgorithmicExplanation == nil || *review.AlgorithmicExplanation != result.Explanation {
		t.Fatalf("AlgorithmicExplanation = %v, want %q", review.AlgorithmicExplanation, result.Explanation)
	}
	if len(review.AlgorithmicRuleContributions) == 0 {
		t.Fatal("rule contributions were not persisted")
	}
	if review.AlgorithmicEvaluatedAt == nil || !review.AlgorithmicEvaluatedAt.Equal(at) {
		t.Fatalf("AlgorithmicEvaluatedAt = %v, want %v", review.AlgorithmicEvaluatedAt, at)
	}
	if review.AlgorithmicErrorCode != nil || review.AlgorithmicErrorMessage != nil {
		t.Fatal("a successful stage must not record an error")
	}

	withError := CampaignReviewAlgorithmicResult{
		Decision: ReviewUnconfigured,
		Error:    &CampaignReviewStageError{Code: "POLICY_MISSING", Message: "no rules configured"},
	}
	if err := review.RecordAlgorithmicResult(withError, at); err != nil {
		t.Fatalf("RecordAlgorithmicResult() error = %v", err)
	}
	if review.AlgorithmicErrorCode == nil || *review.AlgorithmicErrorCode != "POLICY_MISSING" {
		t.Fatalf("AlgorithmicErrorCode = %v, want POLICY_MISSING", review.AlgorithmicErrorCode)
	}
	if review.AlgorithmicRuleContributions != nil {
		t.Fatal("rule contributions of the previous attempt must be cleared")
	}
	if review.AlgorithmicDecision == nil || *review.AlgorithmicDecision != ReviewUnconfigured {
		t.Fatalf("AlgorithmicDecision = %v, want unconfigured", review.AlgorithmicDecision)
	}

	if err := review.RecordAlgorithmicResult(CampaignReviewAlgorithmicResult{Decision: "approved"}, at); err == nil {
		t.Fatal("RecordAlgorithmicResult() should reject an unknown decision")
	}
}

func TestCampaignReviewRecordAIResult(t *testing.T) {
	review := &CampaignReview{}
	at := time.Date(2026, 4, 5, 6, 7, 8, 0, time.UTC)
	responseID := "resp_123"
	score := 0.82

	result := CampaignReviewAIResult{
		Decision:            ReviewPass,
		SuspiciousnessScore: &score,
		Explanation:         "content looks legitimate",
		ModelName:           "gpt-4o-mini",
		ProviderResponseID:  &responseID,
	}
	if err := review.RecordAIResult(result, at); err != nil {
		t.Fatalf("RecordAIResult() error = %v", err)
	}
	if review.AIDecision == nil || *review.AIDecision != ReviewPass {
		t.Fatalf("AIDecision = %v, want pass", review.AIDecision)
	}
	if review.AIScore == nil || *review.AIScore != score {
		t.Fatalf("AIScore = %v, want %v", review.AIScore, score)
	}
	if review.AIModelName == nil || *review.AIModelName != result.ModelName {
		t.Fatalf("AIModelName = %v, want %q", review.AIModelName, result.ModelName)
	}
	if review.AIProviderResponse == nil || *review.AIProviderResponse != responseID {
		t.Fatalf("AIProviderResponse = %v, want %q", review.AIProviderResponse, responseID)
	}
	if review.AIEvaluatedAt == nil || !review.AIEvaluatedAt.Equal(at) {
		t.Fatalf("AIEvaluatedAt = %v, want %v", review.AIEvaluatedAt, at)
	}
	if review.AIErrorCode != nil || review.AIErrorMessage != nil {
		t.Fatal("a successful stage must not record an error")
	}

	// An unconfigured AI stage has no model and no score: those must stay NULL
	// instead of being recorded as an empty model name or a zero score.
	unconfigured := CampaignReviewAIResult{
		Decision: ReviewUnconfigured,
		Error:    &CampaignReviewStageError{Code: "AI_NOT_CONFIGURED", Message: "no api key"},
	}
	if err := review.RecordAIResult(unconfigured, at); err != nil {
		t.Fatalf("RecordAIResult() error = %v", err)
	}
	if review.AIDecision == nil || *review.AIDecision != ReviewUnconfigured {
		t.Fatalf("AIDecision = %v, want unconfigured", review.AIDecision)
	}
	if review.AIScore != nil || review.AIModelName != nil || review.AIProviderResponse != nil {
		t.Fatal("an unconfigured AI stage must not record score, model, or response id")
	}
	if review.AIErrorCode == nil || *review.AIErrorCode != "AI_NOT_CONFIGURED" {
		t.Fatalf("AIErrorCode = %v, want AI_NOT_CONFIGURED", review.AIErrorCode)
	}

	if err := review.RecordAIResult(CampaignReviewAIResult{Decision: "ok"}, at); err == nil {
		t.Fatal("RecordAIResult() should reject an unknown decision")
	}
}

func TestCampaignReviewLifecycleTransitions(t *testing.T) {
	started := time.Date(2026, 5, 6, 7, 8, 9, 0, time.FixedZone("Tehran", 3*60*60))

	t.Run("a running stage keeps the review processing", func(t *testing.T) {
		review := &CampaignReview{Progress: CampaignReviewProgressProcessing}
		if err := review.MarkStageRunning(CampaignReviewStageAI, started); err != nil {
			t.Fatalf("MarkStageRunning() error = %v", err)
		}
		if review.CurrentStage == nil || *review.CurrentStage != CampaignReviewStageAI {
			t.Fatalf("CurrentStage = %v, want %q", review.CurrentStage, CampaignReviewStageAI)
		}
		if review.Progress != CampaignReviewProgressProcessing {
			t.Fatalf("Progress = %q, want %q", review.Progress, CampaignReviewProgressProcessing)
		}
		if !review.UpdatedAt.Equal(started.UTC()) {
			t.Fatalf("UpdatedAt = %v, want %v", review.UpdatedAt, started.UTC())
		}
		if err := review.MarkStageRunning(CampaignReviewStage("manual"), started); err == nil {
			t.Fatal("MarkStageRunning() should reject an unknown stage")
		}
	})

	t.Run("manual review clears the running stage", func(t *testing.T) {
		running := CampaignReviewStageAI
		review := &CampaignReview{Progress: CampaignReviewProgressProcessing, CurrentStage: &running}
		if err := review.RequireManualReview(started); err != nil {
			t.Fatalf("RequireManualReview() error = %v", err)
		}
		if review.Progress != CampaignReviewProgressManualReview {
			t.Fatalf("Progress = %q, want %q", review.Progress, CampaignReviewProgressManualReview)
		}
		if review.CurrentStage != nil {
			t.Fatalf("CurrentStage = %v, want nil", review.CurrentStage)
		}
		if review.CompletedAt == nil || !review.CompletedAt.Equal(started.UTC()) {
			t.Fatalf("CompletedAt = %v, want %v", review.CompletedAt, started.UTC())
		}
		if !review.UpdatedAt.Equal(started.UTC()) {
			t.Fatalf("UpdatedAt = %v, want %v", review.UpdatedAt, started.UTC())
		}
	})

	t.Run("approval records completion", func(t *testing.T) {
		review := &CampaignReview{Progress: CampaignReviewProgressProcessing}
		if err := review.MarkApproved(started); err != nil {
			t.Fatalf("MarkApproved() error = %v", err)
		}
		if review.Progress != CampaignReviewProgressApproved {
			t.Fatalf("Progress = %q, want %q", review.Progress, CampaignReviewProgressApproved)
		}
		if review.CompletedAt == nil || !review.CompletedAt.Equal(started.UTC()) {
			t.Fatalf("CompletedAt = %v, want %v", review.CompletedAt, started.UTC())
		}
	})

	t.Run("a closed review is never rewritten", func(t *testing.T) {
		transitions := []struct {
			name string
			run  func(*CampaignReview) error
		}{
			{"stage", func(r *CampaignReview) error { return r.MarkStageRunning(CampaignReviewStageAI, started) }},
			{"manual", func(r *CampaignReview) error { return r.RequireManualReview(started) }},
			{"approved", func(r *CampaignReview) error { return r.MarkApproved(started) }},
		}
		// manual_review is unresolved on purpose: an administrator still has to
		// decide it, so only the two resolved outcomes reject transitions.
		for _, closed := range []CampaignReviewProgress{
			CampaignReviewProgressApproved,
			CampaignReviewProgressSuperseded,
		} {
			for _, transition := range transitions {
				review := &CampaignReview{Progress: closed}
				err := transition.run(review)
				if !errors.Is(err, ErrCampaignReviewClosed) {
					t.Fatalf("%s on %q error = %v, want ErrCampaignReviewClosed", transition.name, closed, err)
				}
				if review.Progress != closed {
					t.Fatalf("%s rewrote progress %q to %q", transition.name, closed, review.Progress)
				}
			}
		}
	})

	t.Run("a manual review can still be resolved", func(t *testing.T) {
		review := &CampaignReview{Progress: CampaignReviewProgressManualReview}
		if err := review.MarkApproved(started); err != nil {
			t.Fatalf("MarkApproved() error = %v", err)
		}
		if review.Progress != CampaignReviewProgressApproved {
			t.Fatalf("Progress = %q, want %q", review.Progress, CampaignReviewProgressApproved)
		}
	})

	t.Run("a nil review does not panic", func(t *testing.T) {
		var review *CampaignReview
		if err := review.MarkStageRunning(CampaignReviewStageAI, started); err == nil {
			t.Fatal("MarkStageRunning() on a nil review should fail")
		}
		if err := review.RequireManualReview(started); err == nil {
			t.Fatal("RequireManualReview() on a nil review should fail")
		}
		if err := review.MarkApproved(started); err == nil {
			t.Fatal("MarkApproved() on a nil review should fail")
		}
	})
}

func TestCampaignReviewApprovalEligible(t *testing.T) {
	now := time.Date(2026, 6, 7, 8, 9, 10, 0, time.UTC)
	input := CampaignReviewInput{
		CampaignID:   21,
		CampaignUUID: "1f0f5e1c-0000-0000-0000-000000000021",
		CustomerID:   6,
		Platform:     CampaignPlatformSMS,
		Phase:        CampaignPhaseExecution,
		Title:        "Campaign title",
		Content:      "Campaign content",
		TotalCost:    900,
	}
	freshReview := func(t *testing.T) *CampaignReview {
		t.Helper()
		review, err := NewCampaignReview(input, now)
		if err != nil {
			t.Fatalf("NewCampaignReview() error = %v", err)
		}
		return review
	}
	recordStages := func(t *testing.T, review *CampaignReview, algorithmic, ai ReviewDecision) {
		t.Helper()
		if err := review.RecordAlgorithmicResult(CampaignReviewAlgorithmicResult{Decision: algorithmic}, now); err != nil {
			t.Fatalf("RecordAlgorithmicResult() error = %v", err)
		}
		if err := review.RecordAIResult(CampaignReviewAIResult{Decision: ai}, now); err != nil {
			t.Fatalf("RecordAIResult() error = %v", err)
		}
		result := CampaignReviewFinalResultApproved
		complete := true
		if algorithmic != ReviewPass || ai != ReviewPass {
			result = CampaignReviewFinalResultSuspicious
			complete = false
		}
		if err := review.RecordFinalResult(CampaignReviewFinalOutcome{
			Result:   result,
			Complete: complete,
		}, now); err != nil {
			t.Fatalf("RecordFinalResult() error = %v", err)
		}
	}

	t.Run("both stages passing on the frozen input is eligible", func(t *testing.T) {
		review := freshReview(t)
		recordStages(t, review, ReviewPass, ReviewPass)
		eligible, err := review.ApprovalEligible(input)
		if err != nil {
			t.Fatalf("ApprovalEligible() error = %v", err)
		}
		if !eligible {
			t.Fatal("ApprovalEligible() = false, want true")
		}
	})

	t.Run("a missing stage blocks approval", func(t *testing.T) {
		cases := []struct {
			name        string
			algorithmic *ReviewDecision
			ai          *ReviewDecision
		}{
			{"no stage ran", nil, nil},
			{"only the algorithmic stage ran", reviewDecisionPtr(ReviewPass), nil},
			{"only the AI stage ran", nil, reviewDecisionPtr(ReviewPass)},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				review := freshReview(t)
				if tc.algorithmic != nil {
					if err := review.RecordAlgorithmicResult(
						CampaignReviewAlgorithmicResult{Decision: *tc.algorithmic},
						now,
					); err != nil {
						t.Fatalf("RecordAlgorithmicResult() error = %v", err)
					}
				}
				if tc.ai != nil {
					if err := review.RecordAIResult(CampaignReviewAIResult{Decision: *tc.ai}, now); err != nil {
						t.Fatalf("RecordAIResult() error = %v", err)
					}
				}
				eligible, err := review.ApprovalEligible(input)
				if err != nil {
					t.Fatalf("ApprovalEligible() error = %v", err)
				}
				if eligible {
					t.Fatal("ApprovalEligible() = true, want false")
				}
			})
		}
	})

	t.Run("a stage that did not explicitly pass blocks approval", func(t *testing.T) {
		blocking := []ReviewDecision{ReviewUnconfigured, ReviewSuspicious}
		for _, decision := range blocking {
			t.Run("algorithmic "+string(decision), func(t *testing.T) {
				review := freshReview(t)
				recordStages(t, review, decision, ReviewPass)
				eligible, err := review.ApprovalEligible(input)
				if err != nil {
					t.Fatalf("ApprovalEligible() error = %v", err)
				}
				if eligible {
					t.Fatal("ApprovalEligible() = true, want false")
				}
			})
			t.Run("ai "+string(decision), func(t *testing.T) {
				review := freshReview(t)
				recordStages(t, review, ReviewPass, decision)
				eligible, err := review.ApprovalEligible(input)
				if err != nil {
					t.Fatalf("ApprovalEligible() error = %v", err)
				}
				if eligible {
					t.Fatal("ApprovalEligible() = true, want false")
				}
			})
		}
	})

	t.Run("an edited campaign invalidates the approval", func(t *testing.T) {
		review := freshReview(t)
		recordStages(t, review, ReviewPass, ReviewPass)

		edited := input
		edited.Title = "Edited after the review started"
		edited.TotalCost = 1200
		eligible, err := review.ApprovalEligible(edited)
		if err != nil {
			t.Fatalf("ApprovalEligible() error = %v", err)
		}
		if eligible {
			t.Fatal("ApprovalEligible() = true for an edited campaign, want false")
		}
	})

	t.Run("a suspicious final result blocks approval even when both stages passed", func(t *testing.T) {
		review := freshReview(t)
		recordStages(t, review, ReviewPass, ReviewPass)
		if err := review.RecordFinalResult(CampaignReviewFinalOutcome{
			Result:   CampaignReviewFinalResultSuspicious,
			Complete: true,
		}, now); err != nil {
			t.Fatalf("RecordFinalResult() error = %v", err)
		}
		eligible, err := review.ApprovalEligible(input)
		if err != nil {
			t.Fatalf("ApprovalEligible() error = %v", err)
		}
		if eligible {
			t.Fatal("ApprovalEligible() = true for a suspicious final result, want false")
		}
	})

	t.Run("an incomplete score blocks approval", func(t *testing.T) {
		review := freshReview(t)
		recordStages(t, review, ReviewPass, ReviewPass)
		if err := review.RecordFinalResult(CampaignReviewFinalOutcome{
			Result:   CampaignReviewFinalResultApproved,
			Complete: false,
		}, now); err != nil {
			t.Fatalf("RecordFinalResult() error = %v", err)
		}
		eligible, err := review.ApprovalEligible(input)
		if err != nil {
			t.Fatalf("ApprovalEligible() error = %v", err)
		}
		if eligible {
			t.Fatal("ApprovalEligible() = true for an incomplete score, want false")
		}
	})

	t.Run("a closed review is never eligible", func(t *testing.T) {
		review := freshReview(t)
		recordStages(t, review, ReviewPass, ReviewPass)
		if err := review.MarkApproved(now); err != nil {
			t.Fatalf("MarkApproved() error = %v", err)
		}
		eligible, err := review.ApprovalEligible(input)
		if !errors.Is(err, ErrCampaignReviewClosed) {
			t.Fatalf("ApprovalEligible() error = %v, want ErrCampaignReviewClosed", err)
		}
		if eligible {
			t.Fatal("ApprovalEligible() = true for a closed review, want false")
		}
	})

	t.Run("a manual review is never upgraded automatically", func(t *testing.T) {
		review := freshReview(t)
		recordStages(t, review, ReviewPass, ReviewPass)
		if err := review.RequireManualReview(now); err != nil {
			t.Fatalf("RequireManualReview() error = %v", err)
		}
		eligible, err := review.ApprovalEligible(input)
		if err != nil {
			t.Fatalf("ApprovalEligible() error = %v", err)
		}
		if eligible {
			t.Fatal("ApprovalEligible() = true for a manual review, want false")
		}
	})

	t.Run("inputs from another campaign are rejected", func(t *testing.T) {
		review := freshReview(t)
		recordStages(t, review, ReviewPass, ReviewPass)

		other := input
		other.CampaignID = input.CampaignID + 1
		eligible, err := review.ApprovalEligible(other)
		if !errors.Is(err, ErrCampaignReviewIdentityMismatch) {
			t.Fatalf("ApprovalEligible() error = %v, want ErrCampaignReviewIdentityMismatch", err)
		}
		if eligible {
			t.Fatal("ApprovalEligible() = true for another campaign, want false")
		}
	})
}

func TestCampaignReviewApprovalProgressValues(t *testing.T) {
	for _, value := range []CampaignReviewApprovalProgress{
		CampaignReviewApprovalInProgress,
		CampaignReviewApprovalApproved,
		CampaignReviewApprovalFailed,
	} {
		if !value.Valid() {
			t.Fatalf("%q should be valid", value)
		}
		encoded, err := value.Value()
		if err != nil || encoded != string(value) {
			t.Fatalf("Value() = %v, %v for %q", encoded, err, value)
		}
	}
	if CampaignReviewApprovalProgress("unknown").Valid() {
		t.Fatal("an unknown approval state must be invalid")
	}
	if _, err := CampaignReviewApprovalProgress("unknown").Value(); err == nil {
		t.Fatal("Value() accepted an unknown approval state")
	}
	var scanned CampaignReviewApprovalProgress
	if err := scanned.Scan([]byte("in_progress")); err != nil || scanned != CampaignReviewApprovalInProgress {
		t.Fatalf("Scan() = %q, %v", scanned, err)
	}
}

func TestCampaignReviewApprovalLifecycle(t *testing.T) {
	now := time.Date(2026, 6, 7, 8, 9, 10, 0, time.UTC)
	input := CampaignReviewInput{CampaignID: 21, CampaignUUID: "campaign", TotalCost: 900}
	review, err := NewCampaignReview(input, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := review.MarkApprovalInProgress(now); err != nil {
		t.Fatalf("MarkApprovalInProgress() error = %v", err)
	}
	if review.ApprovalProgress == nil || *review.ApprovalProgress != CampaignReviewApprovalInProgress {
		t.Fatalf("ApprovalProgress = %v, want in_progress", review.ApprovalProgress)
	}
	if err := review.MarkApprovalFailed(now.Add(time.Minute)); err != nil {
		t.Fatalf("MarkApprovalFailed() error = %v", err)
	}
	if review.Progress != CampaignReviewProgressManualReview {
		t.Fatalf("Progress = %q, want manual_review", review.Progress)
	}
	if review.ApprovalProgress == nil || *review.ApprovalProgress != CampaignReviewApprovalFailed {
		t.Fatalf("ApprovalProgress = %v, want failed", review.ApprovalProgress)
	}

	approved, err := NewCampaignReview(input, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := approved.MarkApproved(now); err != nil {
		t.Fatalf("MarkApproved() error = %v", err)
	}
	if approved.ApprovalProgress == nil || *approved.ApprovalProgress != CampaignReviewApprovalApproved {
		t.Fatalf("ApprovalProgress = %v, want approved", approved.ApprovalProgress)
	}
	if err := approved.MarkSuperseded(now); !errors.Is(err, ErrCampaignReviewClosed) {
		t.Fatalf("MarkSuperseded(approved) error = %v, want ErrCampaignReviewClosed", err)
	}
}

func TestCampaignReviewInputMatchesCampaign(t *testing.T) {
	schedule := time.Date(2026, 7, 1, 12, 30, 0, 0, time.UTC)
	budget := uint64(500000)
	audience := uint64(1200)
	bundleID := uint(7)
	title := "Sample campaign"
	content := "Sample campaign content"
	adLink := "https://example.com/campaign"
	campaign := &Campaign{
		ID:          21,
		CustomerID:  6,
		BundleID:    &bundleID,
		Phase:       CampaignPhaseExecution,
		NumAudience: &audience,
		Spec: CampaignSpec{
			Title:      &title,
			Content:    &content,
			AdLink:     &adLink,
			Budget:     &budget,
			Platform:   CampaignPlatformSMS,
			ScheduleAt: &schedule,
			Level2s:    []string{"one", "two"},
			Tags:       []string{"tag"},
		},
	}
	input := CampaignReviewInput{
		CampaignID:      21,
		CampaignUUID:    campaign.UUID.String(),
		CustomerID:      6,
		BundleID:        &bundleID,
		Platform:        CampaignPlatformSMS,
		Phase:           CampaignPhaseExecution,
		Title:           title,
		Content:         content,
		AdLink:          &adLink,
		Level2s:         []string{"one", "two"},
		Tags:            []string{"tag"},
		ScheduleAt:      &schedule,
		NumAudience:     &audience,
		Budget:          &budget,
		TotalCost:       900,
		TargetingMethod: campaign.Spec.EffectiveAudienceTargetingMethod(),
	}
	if !input.MatchesCampaign(campaign) {
		t.Fatal("MatchesCampaign() = false for unchanged facts")
	}
	tehran := time.FixedZone("Asia/Tehran", 3*3600+1800)
	equivalent := schedule.In(tehran)
	campaign.Spec.ScheduleAt = &equivalent
	if !input.MatchesCampaign(campaign) {
		t.Fatal("MatchesCampaign() rejected the same instant in another location")
	}
	campaign.Spec.Title = nil
	if input.MatchesCampaign(campaign) {
		t.Fatal("MatchesCampaign() accepted a cleared title")
	}
	campaign.Spec.Title = &title
	changedBudget := budget + 1
	campaign.Spec.Budget = &changedBudget
	if input.MatchesCampaign(campaign) {
		t.Fatal("MatchesCampaign() accepted a changed budget")
	}
}

func reviewDecisionPtr(decision ReviewDecision) *ReviewDecision {
	return &decision
}

func TestSupersededReviewReleasesApprovalClaim(t *testing.T) {
	now := time.Now().UTC()
	progress := CampaignReviewApprovalInProgress
	r := CampaignReview{Progress: CampaignReviewProgressProcessing, ApprovalProgress: &progress}
	if err := r.MarkSuperseded(now); err != nil {
		t.Fatal(err)
	}
	if r.Progress != CampaignReviewProgressSuperseded || r.ApprovalProgress != nil || r.CompletedAt == nil {
		t.Fatalf("superseded review retains open work: %+v", r)
	}
}
