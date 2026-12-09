package models

import (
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
