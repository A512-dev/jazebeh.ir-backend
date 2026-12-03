package businessflow

import (
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/utils"
)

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
