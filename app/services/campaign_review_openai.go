package services

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/amirphl/Yamata-no-Orochi/models"
)

var (
	// ErrCampaignReviewPolicyUnconfigured signals that no campaign review
	// policy exists yet. It is a configuration state, not a provider failure.
	ErrCampaignReviewPolicyUnconfigured = errors.New("campaign review policy is not configured")
	ErrCampaignReviewInputUnavailable   = errors.New("campaign review input is unavailable")
	// ErrCampaignReviewPolicyPayloadMissing signals a policy adapter bug: a
	// configured policy built no request payload.
	ErrCampaignReviewPolicyPayloadMissing = errors.New("campaign review policy produced no payload")
	// ErrCampaignReviewClientUnavailable signals missing transport wiring.
	ErrCampaignReviewClientUnavailable = errors.New("campaign review OpenAI client is not configured")
	// ErrCampaignReviewDecisionInvalid signals that a policy adapter returned a
	// decision outside the typed set, so the result cannot be trusted.
	ErrCampaignReviewDecisionInvalid = errors.New("campaign review policy returned an invalid decision")
)

const (
	campaignReviewUnconfiguredExplanation    = "campaign review policy is not configured"
	campaignReviewProviderFailureExplanation = "campaign review provider call failed"
	campaignReviewProviderFailureCode        = "PROVIDER_ERROR"
	campaignReviewClientMissingCode          = "CLIENT_UNAVAILABLE"
	campaignReviewInvalidDecisionCode        = "INVALID_DECISION"
)

// CampaignReviewAIReviewer produces the AI review decision for one campaign.
type CampaignReviewAIReviewer interface {
	Review(ctx context.Context, input models.CampaignReviewInput) (models.CampaignReviewAIResult, error)
}

type unavailableCampaignReviewAIReviewer struct {
	diagnostic models.CampaignReviewStageError
}

// NewUnavailableCampaignReviewAIReviewer never contacts a provider.
func NewUnavailableCampaignReviewAIReviewer(code, message string) CampaignReviewAIReviewer {
	return unavailableCampaignReviewAIReviewer{diagnostic: models.CampaignReviewStageError{Code: code, Message: message}}
}

func (r unavailableCampaignReviewAIReviewer) Review(context.Context, models.CampaignReviewInput) (models.CampaignReviewAIResult, error) {
	return campaignReviewFailedAIResult(r.diagnostic.Code, &r.diagnostic), &r.diagnostic
}

// CampaignReviewPolicyAdapter isolates the campaign review policy from the
// transport. Prompts, payload construction, and response parsing are replaced
// here, so the campaign review can reuse the existing OpenAI client without
// borrowing bundle tag evaluation prompts or response shapes.
type CampaignReviewPolicyAdapter interface {
	// BuildPayload returns the provider payload for one campaign review.
	BuildPayload(input models.CampaignReviewInput) (map[string]any, error)
	// ParseResponse turns a provider response into a typed AI result.
	ParseResponse(result *SmartTagOpenAIResult, input models.CampaignReviewInput) (models.CampaignReviewAIResult, error)
}

// UnconfiguredCampaignReviewPolicyAdapter is the deployed skeleton policy. It
// refuses to build a payload, so no HTTP request is ever made while the real
// prompt and response contract are undecided.
type UnconfiguredCampaignReviewPolicyAdapter struct{}

// NewUnconfiguredCampaignReviewPolicyAdapter returns the placeholder policy.
func NewUnconfiguredCampaignReviewPolicyAdapter() CampaignReviewPolicyAdapter {
	return UnconfiguredCampaignReviewPolicyAdapter{}
}

// BuildPayload always reports the policy as unconfigured.
func (UnconfiguredCampaignReviewPolicyAdapter) BuildPayload(_ models.CampaignReviewInput) (map[string]any, error) {
	return nil, ErrCampaignReviewPolicyUnconfigured
}

// ParseResponse is unreachable while BuildPayload refuses to run; it still
// reports unconfigured rather than inventing a decision.
func (UnconfiguredCampaignReviewPolicyAdapter) ParseResponse(_ *SmartTagOpenAIResult, _ models.CampaignReviewInput) (models.CampaignReviewAIResult, error) {
	return models.CampaignReviewAIResult{
		Decision:       models.ReviewUnconfigured,
		Classification: models.ReviewUnconfigured.Classification(),
		Explanation:    campaignReviewUnconfiguredExplanation,
	}, ErrCampaignReviewPolicyUnconfigured
}

// compile-time guard: the placeholder policy satisfies the adapter contract.
var _ CampaignReviewPolicyAdapter = UnconfiguredCampaignReviewPolicyAdapter{}

// CampaignReviewOpenAIReviewer runs the AI review stage through the shared
// OpenAI client and a replaceable policy adapter. It performs exactly one
// provider call per review and owns no retry policy.
type CampaignReviewOpenAIReviewer struct {
	client SmartTagOpenAIClient
	policy CampaignReviewPolicyAdapter
}

// NewCampaignReviewOpenAIReviewer wires the reviewer. Nil arguments are
// tolerated and reported as unconfigured outcomes instead of panicking, so a
// partially configured deployment cannot take finalization down.
func NewCampaignReviewOpenAIReviewer(client SmartTagOpenAIClient, policy CampaignReviewPolicyAdapter) CampaignReviewAIReviewer {
	if live, ok := client.(*smartTagOpenAIClient); ok && live != nil && live.httpClient != nil {
		copyClient := *live
		copyHTTP := *live.httpClient
		copyHTTP.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		copyClient.httpClient = &copyHTTP
		client = &copyClient
	}
	return &CampaignReviewOpenAIReviewer{client: client, policy: policy}
}

// Review runs the configured policy once. An unconfigured policy returns an
// unconfigured result with no error and no provider call; transport, parse, and
// configuration failures return the reason as an error so the orchestrator can
// record it separately from a suspicious decision.
func (r *CampaignReviewOpenAIReviewer) Review(ctx context.Context, input models.CampaignReviewInput) (models.CampaignReviewAIResult, error) {
	if r == nil || r.policy == nil {
		return campaignReviewUnconfiguredAIResult(), nil
	}

	payload, err := r.policy.BuildPayload(input)
	if errors.Is(err, ErrCampaignReviewPolicyUnconfigured) {
		return campaignReviewUnconfiguredAIResult(), nil
	}
	if err != nil {
		code := campaignReviewInvalidDecisionCode
		if errors.Is(err, ErrCampaignReviewPolicyIncomplete) {
			code = "AI_CONFIGURATION_INVALID"
		}
		if errors.Is(err, ErrCampaignReviewInputUnavailable) {
			code = "INPUT_UNAVAILABLE"
		}
		return campaignReviewFailedAIResult(code, err), err
	}
	if payload == nil {
		return campaignReviewFailedAIResult(campaignReviewInvalidDecisionCode, ErrCampaignReviewPolicyPayloadMissing),
			ErrCampaignReviewPolicyPayloadMissing
	}
	if r.client == nil {
		return campaignReviewFailedAIResult(campaignReviewClientMissingCode, ErrCampaignReviewClientUnavailable),
			ErrCampaignReviewClientUnavailable
	}

	response, err := r.client.CallResponsesAPI(ctx, payload)
	if err != nil {
		result := campaignReviewFailedAIResult(campaignReviewProviderFailureCode, errors.New(campaignReviewProviderFailureExplanation))
		return campaignReviewWithProviderIdentity(result, response), err
	}

	result, err := r.policy.ParseResponse(response, input)
	if err != nil {
		result := campaignReviewFailedAIResult(campaignReviewInvalidDecisionCode, err)
		return campaignReviewWithProviderIdentity(result, response), err
	}
	if result.Findings == nil || input.RenderedBody == nil {
		return campaignReviewWithProviderIdentity(campaignReviewFailedAIResult(campaignReviewInvalidDecisionCode, ErrCampaignReviewDecisionInvalid), response), ErrCampaignReviewDecisionInvalid
	}
	encoded, err := json.Marshal(result.Findings)
	if err != nil {
		return campaignReviewWithProviderIdentity(campaignReviewFailedAIResult(campaignReviewInvalidDecisionCode, ErrCampaignReviewDecisionInvalid), response), ErrCampaignReviewDecisionInvalid
	}
	findings, err := parseCampaignReviewFindings(encoded, *input.RenderedBody, campaignReviewDestination(input.DestinationTemplate), utf8.RuneCountInString(result.Findings.Explanation))
	if err != nil {
		return campaignReviewWithProviderIdentity(campaignReviewFailedAIResult(campaignReviewInvalidDecisionCode, err), response), err
	}
	result.Findings = findings
	result.Decision = models.ReviewPass
	for _, detection := range findings.Detections {
		if detection.Matched {
			result.Decision = models.ReviewSuspicious
			break
		}
	}
	result.Classification = result.Decision.Classification()
	result.SuspiciousnessScore = nil
	var matchedCodes []string
	for _, detection := range findings.Detections {
		if detection.Matched {
			matchedCodes = append(matchedCodes, detection.Code)
		}
	}
	result.Explanation = "موردی شناسایی نشد."
	if len(matchedCodes) > 0 {
		result.Explanation = "موارد شناسایی‌شده: " + strings.Join(matchedCodes, "، ") + "."
	}
	// Do not expose unverified free-form provider prose as an authoritative
	// explanation; the evidence remains available in the structured findings.
	result.Findings.Explanation = result.Explanation
	if response != nil {
		if result.ModelName == "" {
			result.ModelName = response.ModelName
		}
		if result.ProviderResponseID == nil {
			result.ProviderResponseID = response.ProviderResponseID
		}
	}
	return result, nil
}

func campaignReviewWithProviderIdentity(result models.CampaignReviewAIResult, response *SmartTagOpenAIResult) models.CampaignReviewAIResult {
	if response != nil {
		result.ModelName = response.ModelName
		result.ProviderResponseID = response.ProviderResponseID
	}
	return result
}

func campaignReviewUnconfiguredAIResult() models.CampaignReviewAIResult {
	return models.CampaignReviewAIResult{
		Decision:       models.ReviewUnconfigured,
		Classification: models.ReviewUnconfigured.Classification(),
		Explanation:    campaignReviewUnconfiguredExplanation,
	}
}

// campaignReviewFailedAIResult reports a runtime failure without accusing the
// campaign. The decision stays unconfigured and the reason is carried
// separately.
func campaignReviewFailedAIResult(code string, err error) models.CampaignReviewAIResult {
	message := ""
	if err != nil {
		message = err.Error()
	}
	explanation := "campaign review evaluation is unavailable"
	if code == campaignReviewProviderFailureCode {
		explanation = campaignReviewProviderFailureExplanation
	}
	return models.CampaignReviewAIResult{
		Decision:       models.ReviewUnconfigured,
		Classification: models.ReviewUnconfigured.Classification(),
		Explanation:    explanation,
		Error:          &models.CampaignReviewStageError{Code: code, Message: message},
	}
}
