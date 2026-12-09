package services

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/amirphl/Yamata-no-Orochi/config"
	"github.com/amirphl/Yamata-no-Orochi/models"
)

var (
	// ErrCampaignReviewPolicyIncomplete signals a policy that is enabled but
	// missing the version, prompt, or model needed to produce a decision. It is
	// raised while wiring the stage, so a misconfigured deployment fails at boot
	// instead of silently reviewing nothing.
	ErrCampaignReviewPolicyIncomplete = errors.New("campaign review policy configuration is incomplete")
	// ErrCampaignReviewResponseEmpty signals a provider response without text to
	// parse. It is a runtime failure, never an accusation against the campaign.
	ErrCampaignReviewResponseEmpty = errors.New("campaign review response is empty")
	// ErrCampaignReviewResponseInvalid signals text that does not satisfy the
	// decided response contract, including an out-of-range suspiciousness score.
	ErrCampaignReviewResponseInvalid = errors.New("campaign review response is invalid")
)

const (
	campaignReviewDefaultMaxOutputTokens     = 2000
	campaignReviewDefaultMaxExplanationChars = 1000
	campaignReviewInputHashLabel             = "Input hash"
	campaignReviewResponseDecisionPass       = "pass"
	campaignReviewResponseDecisionSuspicious = "suspicious"
)

// campaignReviewResponseContract is the JSON object the configured prompt must
// make the model emit. Only pass and suspicious are accepted: a model cannot
// declare its own stage unconfigured, because that state belongs to the
// platform. A missing score stays nil so it is never mistaken for zero.
type campaignReviewResponseContract struct {
	Decision            string   `json:"decision"`
	SuspiciousnessScore *float64 `json:"suspiciousness_score"`
	Explanation         string   `json:"explanation"`
}

// ConfiguredCampaignReviewPolicy is the first real campaign review policy. It
// builds one Responses API payload from the frozen review input and parses a
// strict JSON contract back into a typed decision; it never approves anything
// by itself because the orchestrator owns that decision.
type ConfiguredCampaignReviewPolicy struct {
	systemPrompt        string
	model               string
	maxOutputTokens     int
	temperature         *float64
	reasoningEffort     *string
	maxExplanationChars int
}

// NewConfiguredCampaignReviewPolicy validates the deployment configuration and
// returns the policy adapter. Callers must check Enabled first; a disabled
// stage keeps the unconfigured placeholder adapter instead.
func NewConfiguredCampaignReviewPolicy(cfg config.CampaignReviewAIConfig) (CampaignReviewPolicyAdapter, error) {
	systemPrompt := strings.TrimSpace(cfg.SystemPrompt)
	if systemPrompt == "" {
		return nil, fmt.Errorf("%w: CAMPAIGN_REVIEW_AI_SYSTEM_PROMPT is required", ErrCampaignReviewPolicyIncomplete)
	}
	model := strings.TrimSpace(cfg.OpenAI.Model)
	if model == "" {
		return nil, fmt.Errorf("%w: CAMPAIGN_REVIEW_OPENAI_MODEL is required", ErrCampaignReviewPolicyIncomplete)
	}

	policy := &ConfiguredCampaignReviewPolicy{
		systemPrompt:        systemPrompt,
		model:               model,
		maxOutputTokens:     cfg.OpenAI.MaxOutputTokens,
		maxExplanationChars: cfg.MaxExplanationChars,
	}
	if policy.maxOutputTokens <= 0 {
		policy.maxOutputTokens = campaignReviewDefaultMaxOutputTokens
	}
	if policy.maxExplanationChars <= 0 {
		policy.maxExplanationChars = campaignReviewDefaultMaxExplanationChars
	}
	if cfg.OpenAI.Temperature != nil {
		temperature := *cfg.OpenAI.Temperature
		policy.temperature = &temperature
	}
	if cfg.OpenAI.ReasoningEffort != nil {
		if effort := strings.TrimSpace(*cfg.OpenAI.ReasoningEffort); effort != "" {
			policy.reasoningEffort = &effort
		}
	}
	return policy, nil
}

// BuildPayload renders the frozen review input as JSON and sends it with the
// configured system prompt. The input hash travels with the request so the
// model's reasoning is anchored to exactly the facts that will be persisted.
func (p *ConfiguredCampaignReviewPolicy) BuildPayload(input models.CampaignReviewInput) (map[string]any, error) {
	if p == nil {
		return nil, fmt.Errorf("%w: policy is not initialized", ErrCampaignReviewPolicyIncomplete)
	}
	encoded, err := json.Marshal(input)
	if err != nil {
		return nil, fmt.Errorf("campaign review input: %w", err)
	}
	hash, err := input.Hash()
	if err != nil {
		return nil, err
	}
	userText := fmt.Sprintf("Campaign review input:\n%s\n\n%s: %s", encoded, campaignReviewInputHashLabel, hash)

	payload := map[string]any{
		"model": p.model,
		"input": []map[string]any{
			campaignReviewResponsesMessage("system", p.systemPrompt),
			campaignReviewResponsesMessage("user", userText),
		},
		"max_output_tokens": p.maxOutputTokens,
	}
	if p.temperature != nil {
		payload["temperature"] = *p.temperature
	}
	if p.reasoningEffort != nil {
		payload["reasoning"] = map[string]any{"effort": *p.reasoningEffort}
	}
	return payload, nil
}

// ParseResponse extracts the assistant text from a Responses API body and
// decodes the review contract. Anything outside pass/suspicious, an unreadable
// body, or a score outside [0,1] is reported as an error: a stage that cannot
// understand the answer has not passed the campaign.
func (p *ConfiguredCampaignReviewPolicy) ParseResponse(result *SmartTagOpenAIResult) (models.CampaignReviewAIResult, error) {
	if result == nil || strings.TrimSpace(result.RawResponse) == "" {
		return models.CampaignReviewAIResult{}, ErrCampaignReviewResponseEmpty
	}
	text, err := extractCampaignReviewResponseText(result.RawResponse)
	if err != nil {
		return models.CampaignReviewAIResult{}, fmt.Errorf("%w: %v", ErrCampaignReviewResponseInvalid, err)
	}

	var contract campaignReviewResponseContract
	if err := json.Unmarshal([]byte(text), &contract); err != nil {
		return models.CampaignReviewAIResult{}, fmt.Errorf("%w: %v", ErrCampaignReviewResponseInvalid, err)
	}

	decision := models.ReviewDecision(strings.ToLower(strings.TrimSpace(contract.Decision)))
	switch string(decision) {
	case campaignReviewResponseDecisionPass:
		decision = models.ReviewPass
	case campaignReviewResponseDecisionSuspicious:
		decision = models.ReviewSuspicious
	default:
		return models.CampaignReviewAIResult{}, fmt.Errorf("%w: %q", ErrCampaignReviewDecisionInvalid, contract.Decision)
	}

	if contract.SuspiciousnessScore != nil {
		score := *contract.SuspiciousnessScore
		if math.IsNaN(score) || math.IsInf(score, 0) || score < 0 || score > 1 {
			return models.CampaignReviewAIResult{}, fmt.Errorf(
				"%w: suspiciousness score %v is outside [0,1]", ErrCampaignReviewResponseInvalid, score,
			)
		}
	}

	maxExplanationChars := campaignReviewDefaultMaxExplanationChars
	if p != nil && p.maxExplanationChars > 0 {
		maxExplanationChars = p.maxExplanationChars
	}
	return models.CampaignReviewAIResult{
		Decision:            decision,
		Classification:      decision.Classification(),
		SuspiciousnessScore: contract.SuspiciousnessScore,
		Explanation:         truncateCampaignReviewText(strings.TrimSpace(contract.Explanation), maxExplanationChars),
	}, nil
}

func campaignReviewResponsesMessage(role string, text string) map[string]any {
	return map[string]any{
		"role": role,
		"content": []map[string]any{
			{
				"type": "input_text",
				"text": text,
			},
		},
	}
}

// extractCampaignReviewResponseText returns the assistant text from a Responses
// API body. It mirrors the bundle tag extractor because business_flow imports
// services: the dependency cannot be reversed, and the review stage must not
// share parsing state with another feature.
func extractCampaignReviewResponseText(raw string) (string, error) {
	var body map[string]any
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		return "", err
	}

	if outputText, ok := body["output_text"].(string); ok && strings.TrimSpace(outputText) != "" {
		return cleanupCampaignReviewResponseText(outputText), nil
	}

	output, ok := body["output"].([]any)
	if !ok {
		return "", errors.New("response output not found")
	}
	for _, item := range output {
		itemMap, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if itemType, _ := itemMap["type"].(string); itemType != "" && itemType != "message" {
			continue
		}
		content, ok := itemMap["content"].([]any)
		if !ok {
			continue
		}
		for _, part := range content {
			partMap, ok := part.(map[string]any)
			if !ok {
				continue
			}
			if partType, _ := partMap["type"].(string); partType != "" && partType != "output_text" {
				continue
			}
			if text, ok := partMap["text"].(string); ok && strings.TrimSpace(text) != "" {
				return cleanupCampaignReviewResponseText(text), nil
			}
			if textMap, ok := partMap["text"].(map[string]any); ok {
				if value, ok := textMap["value"].(string); ok && strings.TrimSpace(value) != "" {
					return cleanupCampaignReviewResponseText(value), nil
				}
			}
		}
	}
	return "", errors.New("response text not found")
}

// cleanupCampaignReviewResponseText strips a fenced code block so a model that
// wraps its JSON in markdown still produces a parseable decision.
func cleanupCampaignReviewResponseText(text string) string {
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, "```") {
		return trimmed
	}
	trimmed = strings.TrimPrefix(trimmed, "```json")
	trimmed = strings.TrimPrefix(trimmed, "```JSON")
	trimmed = strings.TrimPrefix(trimmed, "```")
	trimmed = strings.TrimSuffix(trimmed, "```")
	return strings.TrimSpace(trimmed)
}

// truncateCampaignReviewText caps a persisted explanation by characters, not
// bytes, so multi-byte explanations are never cut mid-character.
func truncateCampaignReviewText(text string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return strings.TrimSpace(string(runes[:limit]))
}

// NewCampaignReviewAIReviewerFromConfig builds the AI review stage from
// deployment configuration. A disabled stage returns the unconfigured
// placeholder, so the default deployment reviews nothing, approves nothing, and
// makes no provider call. An enabled stage that cannot be wired fails loudly at
// boot instead of silently falling back to a decision.
func NewCampaignReviewAIReviewerFromConfig(
	cfg config.CampaignReviewAIConfig,
	factory ExternalFactory,
) (CampaignReviewAIReviewer, error) {
	if !cfg.Enabled {
		return NewCampaignReviewOpenAIReviewer(nil, NewUnconfiguredCampaignReviewPolicyAdapter()), nil
	}
	policy, err := NewConfiguredCampaignReviewPolicy(cfg)
	if err != nil {
		return nil, err
	}
	client, err := factory.OpenAI(cfg.OpenAI)
	if err != nil {
		return nil, fmt.Errorf("campaign review OpenAI client: %w", err)
	}
	return NewCampaignReviewOpenAIReviewer(client, policy), nil
}

// compile-time guard: the configured policy satisfies the adapter contract.
var _ CampaignReviewPolicyAdapter = (*ConfiguredCampaignReviewPolicy)(nil)
