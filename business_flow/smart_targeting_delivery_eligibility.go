package businessflow

import (
	"context"
	"strings"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
)

// smartTargetingAllowedColorsForCampaign resolves the sender line's color
// selection. Missing line configuration defaults to white and pink.
func smartTargetingAllowedColorsForCampaign(
	ctx context.Context,
	lineNumberRepo repository.LineNumberRepository,
	campaign *models.Campaign,
) ([]string, error) {
	if campaign == nil {
		return nil, nil
	}

	selection := models.SmartTargetingColorWhiteThenPink
	if lineNumberRepo != nil && campaign.Spec.LineNumber != nil {
		lineNumber := strings.TrimSpace(*campaign.Spec.LineNumber)
		if lineNumber != "" {
			line, err := lineNumberRepo.ByValue(ctx, lineNumber)
			if err != nil {
				return nil, err
			}
			if line != nil && line.SmartTargetingColorSelection != "" {
				selection = line.SmartTargetingColorSelection
			}
		}
	}

	return models.SmartTargetingAllowedColors(campaign.Spec.Platform, selection), nil
}
