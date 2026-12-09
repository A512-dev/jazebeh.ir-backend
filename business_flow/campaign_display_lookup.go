package businessflow

import (
	"context"
	"encoding/json"

	"github.com/amirphl/Yamata-no-Orochi/models"
)

// A fresh cache belongs to one sequential list response. It never survives a
// request or masks a database error. Map membership also caches missing records.
type campaignDisplayLookupCacheKey struct{}
type campaignDisplayLookupCache struct {
	basePrices map[string]*models.PlatformBasePrice
	lines      map[string]*models.LineNumber
	segments   map[string]map[string]float64
	settings   map[uint]*models.PlatformSettings
}

func withCampaignDisplayLookupCache(ctx context.Context) context.Context {
	return context.WithValue(ctx, campaignDisplayLookupCacheKey{}, &campaignDisplayLookupCache{
		basePrices: make(map[string]*models.PlatformBasePrice),
		lines:      make(map[string]*models.LineNumber),
		segments:   make(map[string]map[string]float64),
		settings:   make(map[uint]*models.PlatformSettings),
	})
}

func displayLookupCache(ctx context.Context) *campaignDisplayLookupCache {
	cache, _ := ctx.Value(campaignDisplayLookupCacheKey{}).(*campaignDisplayLookupCache)
	return cache
}

func (s *CampaignFlowImpl) campaignFinalizationMetadata(ctx context.Context, campaignID uint) (map[string]any, error) {
	if meta, loaded := campaignFinalizationMetadataFromContext(ctx, campaignID); loaded {
		return meta, nil
	}
	txs, err := s.transactionRepo.LatestCampaignFinalizations(ctx, []uint{campaignID})
	if err != nil {
		return nil, err
	}
	if len(txs) == 0 || txs[0] == nil {
		return nil, nil
	}
	var meta map[string]any
	// Invalid metadata has the same fallback behavior as absent metadata.
	if err := json.Unmarshal(txs[0].Metadata, &meta); err != nil {
		return nil, nil
	}
	return meta, nil
}

func (s *CampaignFlowImpl) campaignDisplayBasePrice(ctx context.Context, platform string) (*models.PlatformBasePrice, error) {
	cache := displayLookupCache(ctx)
	if cache != nil {
		if value, loaded := cache.basePrices[platform]; loaded {
			return value, nil
		}
	}
	value, err := s.platformBaseRepo.LatestByPlatform(ctx, platform)
	if err == nil && cache != nil {
		cache.basePrices[platform] = value
	}
	return value, err
}

func (s *CampaignFlowImpl) campaignDisplayLineNumber(ctx context.Context, line string) (*models.LineNumber, error) {
	cache := displayLookupCache(ctx)
	if cache != nil {
		if value, loaded := cache.lines[line]; loaded {
			return value, nil
		}
	}
	value, err := s.lineNumberRepo.ByValue(ctx, line)
	if err == nil && cache != nil {
		cache.lines[line] = value
	}
	return value, err
}

func (s *CampaignFlowImpl) campaignDisplaySettings(ctx context.Context, id uint) (*models.PlatformSettings, error) {
	cache := displayLookupCache(ctx)
	if cache != nil {
		if value, loaded := cache.settings[id]; loaded {
			return value, nil
		}
	}
	value, err := s.platformSettingsRepo.ByID(ctx, id)
	if err == nil && cache != nil {
		cache.settings[id] = value
	}
	return value, err
}

func (s *CampaignFlowImpl) campaignDisplaySegmentFactors(ctx context.Context, levels []string, platform string) (map[string]float64, error) {
	cache := displayLookupCache(ctx)
	if cache == nil {
		return s.segmentPriceRepo.LatestByLevel3sForPlatform(ctx, levels, platform)
	}
	factors, loaded := cache.segments[platform]
	if !loaded {
		factors = make(map[string]float64)
		cache.segments[platform] = factors
	}
	missing := make([]string, 0, len(levels))
	seen := make(map[string]bool, len(levels))
	for _, level := range levels {
		if _, loaded := factors[level]; !loaded && !seen[level] {
			missing = append(missing, level)
			seen[level] = true
		}
	}
	if len(missing) > 0 {
		values, err := s.segmentPriceRepo.LatestByLevel3sForPlatform(ctx, missing, platform)
		if err != nil {
			return nil, err
		}
		for _, level := range missing {
			factors[level] = values[level]
		}
	}
	return factors, nil
}
