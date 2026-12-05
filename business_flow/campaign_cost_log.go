// Package businessflow contains the core business logic for campaign workflows.
package businessflow

import (
	"context"
	"encoding/json"
	"log"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/utils"
)

// campaignPriceBreakdown captures every input and intermediate value used to
// derive the price-per-message for a campaign. It is logged verbatim so a
// cost change can be traced to the exact pricing table, content metric, or
// line/segment factor that produced it.
type campaignPriceBreakdown struct {
	Platform              string   `json:"platform"`
	PlatformBasePriceID   uint     `json:"platform_base_price_id"`
	PlatformBasePrice     uint64   `json:"platform_base_price"`
	PagePriceID           uint     `json:"page_price_id"`
	PagePrice             uint64   `json:"page_price"`
	LineNumber            string   `json:"line_number,omitempty"`
	LineNumberPriceFactor float64  `json:"line_number_price_factor"`
	SegmentPriceFactor    float64  `json:"segment_price_factor"`
	Level3s               []string `json:"level3s,omitempty"`
	ContentRuneCount      int      `json:"content_rune_count"`
	HasAdLink             bool     `json:"has_ad_link"`
	AdLinkHasUID          bool     `json:"ad_link_has_uid"`
	ShortLinkDomain       string   `json:"short_link_domain,omitempty"`
	CharCount             uint64   `json:"char_count"`
	NumParts              uint64   `json:"num_parts"`
	PricePerMessage       uint64   `json:"price_per_message"`
}

// campaignCostInputs carries the resolved price and audience inputs for a cost
// calculation so callers can both compute and log them from a single source.
type campaignCostInputs struct {
	Price             campaignPriceBreakdown
	AvailableCapacity uint64
	SmartTargeting    *campaignSmartTargetingCostLog
	CapacitySpec      *campaignCapacitySpecLog
}

type campaignCapacitySpecLog struct {
	Level1         *string  `json:"level1,omitempty"`
	Level2s        []string `json:"level2s,omitempty"`
	Level3s        []string `json:"level3s,omitempty"`
	Tags           []string `json:"tags,omitempty"`
	AudienceGrades []string `json:"audience_grades,omitempty"`
	ExcelFileUUID  *string  `json:"excel_file_uuid,omitempty"`
}

type campaignCapacityLogContextKey struct{}
type campaignCostLogContextKey struct{}

func capacitySpecLog(spec models.CampaignSpec) campaignCapacitySpecLog {
	return campaignCapacitySpecLog{Level1: spec.Level1, Level2s: spec.Level2s, Level3s: spec.Level3s,
		Tags: spec.Tags, AudienceGrades: spec.AudienceGrades, ExcelFileUUID: spec.TargetAudienceExcelFileUUID}
}

// campaignSmartTargetingCostLog captures the capacity and sampling inputs that
// drive the audience count (and therefore the total cost) for Smart Targeting
// campaigns. These values are recomputed from live data and are the most common
// reason a Smart Targeting campaign's cost changes without a spec edit.
type campaignSmartTargetingCostLog struct {
	CapacityCalculationID       int64   `json:"capacity_calculation_id,omitempty"`
	InputHash                   string  `json:"input_hash,omitempty"`
	SelectedTagCount            int     `json:"selected_tag_count,omitempty"`
	RawAudienceCount            int64   `json:"raw_audience_count,omitempty"`
	EligibleUniqueAudienceCount int64   `json:"eligible_unique_audience_count,omitempty"`
	ApprovedCampaignDeduction   int64   `json:"approved_campaign_deduction,omitempty"`
	UsableUniqueAudienceCount   int64   `json:"usable_unique_audience_count,omitempty"`
	SampleSizePerTag            *uint64 `json:"sample_size_per_tag,omitempty"`
	SatisfiedTagIDs             []int64 `json:"satisfied_tag_ids,omitempty"`
	SamplingEffective           *uint64 `json:"sampling_effective,omitempty"`
}

// campaignCostCalculationLog is a single-line structured record of one campaign
// cost calculation for one customer. It contains only the information required
// to reproduce and explain the computed total cost.
type campaignCostCalculationLog struct {
	Event             string                         `json:"event"`
	RequestID         string                         `json:"request_id,omitempty"`
	CustomerID        uint                           `json:"customer_id"`
	CampaignID        uint                           `json:"campaign_id"`
	Targeting         string                         `json:"targeting"`
	Phase             string                         `json:"phase"`
	Status            string                         `json:"status"`
	Price             *campaignPriceBreakdown        `json:"price,omitempty"`
	AvailableCapacity uint64                         `json:"available_capacity"`
	Budget            *uint64                        `json:"budget,omitempty"`
	PersistedBudget   *uint64                        `json:"persisted_budget,omitempty"`
	NumMessages       *uint64                        `json:"num_messages,omitempty"`
	NumTargetAudience uint64                         `json:"num_target_audience"`
	TotalCost         uint64                         `json:"total_cost"`
	ZeroCostOverride  bool                           `json:"zero_cost_override"`
	SmartTargeting    *campaignSmartTargetingCostLog `json:"smart_targeting,omitempty"`
	CapacitySpec      *campaignCapacitySpecLog       `json:"capacity_spec,omitempty"`
}

// smartTargetingTestIntentCostLog merges the Smart Targeting Test sampling
// intent (the authoritative audience count for Test-phase pricing) into the
// exact-capacity log captured during input resolution.
func smartTargetingTestIntentCostLog(
	sampleSizePerTag *uint64,
	satisfied []uint,
	effective uint64,
	base *campaignSmartTargetingCostLog,
) *campaignSmartTargetingCostLog {
	if base == nil {
		base = &campaignSmartTargetingCostLog{}
	}
	base.SampleSizePerTag = sampleSizePerTag
	base.SatisfiedTagIDs = make([]int64, 0, len(satisfied))
	for _, id := range satisfied {
		base.SatisfiedTagIDs = append(base.SatisfiedTagIDs, int64(id))
	}
	base.SamplingEffective = &effective
	return base
}

func logCampaignCostCalculation(ctx context.Context, entry campaignCostCalculationLog) {
	if entry.RequestID == "" {
		if raw := ctx.Value(utils.RequestIDKey); raw != nil {
			if requestID, ok := raw.(string); ok {
				entry.RequestID = requestID
			}
		}
	}

	if capture, ok := ctx.Value(campaignCostLogContextKey{}).(*campaignCostCalculationLog); ok {
		*capture = entry
	}
	data, err := json.Marshal(entry)
	if err != nil {
		log.Printf(
			"campaign_cost_calculation marshal_error customer_id=%d campaign_id=%d err=%v",
			entry.CustomerID,
			entry.CampaignID,
			err,
		)
		return
	}

	log.Printf("%s", string(data))
}
