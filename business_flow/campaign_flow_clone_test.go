package businessflow

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/utils"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/lib/pq"
)

func TestCloneCampaignTitleFitsCharacterLimit(t *testing.T) {
	for _, title := range []string{"Campaign", strings.Repeat("آ", 255)} {
		got := cloneCampaignTitle(title, "a123b")
		if !strings.HasSuffix(got, " a123b") || len([]rune(got)) > 255 {
			t.Fatalf("invalid clone title %q", got)
		}
		if !strings.HasPrefix(title, strings.TrimSuffix(got, " a123b")) {
			t.Fatalf("clone title does not preserve source prefix: %q", got)
		}
	}
}

func TestCloneTitleConflictOnlyRetriesTitleIndex(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want bool
	}{
		{fmt.Errorf("wrapped: %w", &pgconn.PgError{Code: "23505", ConstraintName: "uk_campaigns_bundle_title"}), true},
		{&pq.Error{Code: "23505", Constraint: "uk_campaigns_bundle_title"}, true},
		{&pgconn.PgError{Code: "23505", ConstraintName: "other"}, false},
		{&pgconn.PgError{Code: "23503", ConstraintName: "uk_campaigns_bundle_title"}, false},
	} {
		if got := isCloneTitleConflict(tc.err); got != tc.want {
			t.Errorf("isCloneTitleConflict(%v) = %t, want %t", tc.err, got, tc.want)
		}
	}
}

func TestCampaignSpecForCloneClearsScheduleAndLineNumber(t *testing.T) {
	scheduledAt := time.Date(2026, time.December, 3, 9, 0, 0, 0, time.UTC)
	lineNumber := "30001234"
	source := models.CampaignSpec{
		Platform:   models.CampaignPlatformSMS,
		ScheduleAt: &scheduledAt,
		LineNumber: &lineNumber,
	}

	clone := campaignSpecForClone(source)

	if clone.ScheduleAt != nil {
		t.Fatal("clone schedule must be cleared")
	}
	if clone.LineNumber != nil {
		t.Fatal("clone line number must be cleared")
	}
	if source.ScheduleAt == nil || !source.ScheduleAt.Equal(scheduledAt) {
		t.Fatal("preparing clone must not mutate source schedule")
	}
	if source.LineNumber == nil || *source.LineNumber != lineNumber {
		t.Fatal("preparing clone must not mutate source line number")
	}
	if clone.Platform != models.CampaignPlatformSMS {
		t.Fatalf("clone platform = %q, want %q", clone.Platform, models.CampaignPlatformSMS)
	}
	if len(clone.AudienceGrades) == 0 {
		t.Fatal("clone must retain campaign spec defaults")
	}
}

func TestCampaignSpecForCloneClearsLineNumberForAllPlatforms(t *testing.T) {
	lineNumber := "30001234"
	clone := campaignSpecForClone(models.CampaignSpec{
		Platform:   models.CampaignPlatformRubika,
		LineNumber: utils.ToPtr(lineNumber),
	})

	if clone.LineNumber != nil {
		t.Fatal("clone line number must be cleared regardless of source platform")
	}
}
