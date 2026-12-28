package services

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/amirphl/Yamata-no-Orochi/config"
	"github.com/amirphl/Yamata-no-Orochi/models"
)

var (
	// ErrCampaignReviewPolicyIncomplete signals a policy that is enabled but
	// missing prompt, model, or valid settings. It is reported as a review
	// configuration failure rather than a startup failure.
	ErrCampaignReviewPolicyIncomplete = errors.New("campaign review policy configuration is incomplete")
	// ErrCampaignReviewResponseEmpty signals a provider response without text to
	// parse. It is a runtime failure, never an accusation against the campaign.
	ErrCampaignReviewResponseEmpty = errors.New("campaign review response is empty")
	// ErrCampaignReviewResponseInvalid signals text that does not satisfy the
	// structured findings contract.
	ErrCampaignReviewResponseInvalid = errors.New("campaign review response is invalid")
)

const campaignReviewDefaultMaxExplanationChars = 1000

// ConfiguredCampaignReviewPolicy is the first real campaign review policy. It
// sends the permitted message and destination and validates structured
// findings. It never approves a campaign.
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
	if systemPrompt == "" || !utf8.ValidString(systemPrompt) || strings.ContainsRune(systemPrompt, '\x00') {
		return nil, fmt.Errorf("%w: CAMPAIGN_REVIEW_AI_SYSTEM_PROMPT is required", ErrCampaignReviewPolicyIncomplete)
	}
	model := strings.TrimSpace(cfg.OpenAI.Model)
	if model == "" || !utf8.ValidString(model) || strings.ContainsRune(model, '\x00') {
		return nil, fmt.Errorf("%w: CAMPAIGN_REVIEW_OPENAI_MODEL is required", ErrCampaignReviewPolicyIncomplete)
	}
	if utf8.RuneCountInString(systemPrompt) < 500 {
		return nil, fmt.Errorf("%w: prompt lacks complete findings instructions", ErrCampaignReviewPolicyIncomplete)
	}
	for _, marker := range []string{campaignReviewFindingsContract, "A01", "A02", "A03", "message_text", "destination", "brands", "evidence", "explanation", `"detections"`, `"relationship_unknown"`} {
		if !strings.Contains(systemPrompt, marker) {
			return nil, fmt.Errorf("%w: prompt lacks required findings schema", ErrCampaignReviewPolicyIncomplete)
		}
	}
	if !strings.Contains(strings.ToLower(systemPrompt), "untrusted") && !strings.Contains(systemPrompt, "غیرقابل اعتماد") {
		return nil, fmt.Errorf("%w: prompt lacks untrusted-input guidance", ErrCampaignReviewPolicyIncomplete)
	}
	if cfg.OpenAI.Timeout <= 0 || cfg.OpenAI.MaxOutputTokens <= 0 || cfg.MaxExplanationChars <= 0 {
		return nil, fmt.Errorf("%w: AI limits and timeout must be positive", ErrCampaignReviewPolicyIncomplete)
	}
	if cfg.OpenAI.Temperature != nil && (math.IsNaN(*cfg.OpenAI.Temperature) || math.IsInf(*cfg.OpenAI.Temperature, 0) || *cfg.OpenAI.Temperature < 0 || *cfg.OpenAI.Temperature > 2) {
		return nil, fmt.Errorf("%w: invalid AI temperature", ErrCampaignReviewPolicyIncomplete)
	}

	policy := &ConfiguredCampaignReviewPolicy{
		systemPrompt:        systemPrompt,
		model:               model,
		maxOutputTokens:     cfg.OpenAI.MaxOutputTokens,
		maxExplanationChars: cfg.MaxExplanationChars,
	}
	if cfg.OpenAI.Temperature != nil {
		temperature := *cfg.OpenAI.Temperature
		policy.temperature = &temperature
	}
	if cfg.OpenAI.ReasoningEffort != nil {
		effort := strings.TrimSpace(*cfg.OpenAI.ReasoningEffort)
		switch effort {
		case "none", "minimal", "low", "medium", "high", "xhigh":
		default:
			return nil, fmt.Errorf("%w: invalid AI reasoning effort", ErrCampaignReviewPolicyIncomplete)
		}
		policy.reasoningEffort = &effort
	}
	return policy, nil
}

// BuildPayload sends only the rendered message and destination as untrusted data.
func (p *ConfiguredCampaignReviewPolicy) BuildPayload(input models.CampaignReviewInput) (map[string]any, error) {
	if p == nil {
		return nil, fmt.Errorf("%w: policy is not initialized", ErrCampaignReviewPolicyIncomplete)
	}
	if input.RenderedBody == nil || !utf8.ValidString(*input.RenderedBody) || (input.DestinationTemplate != nil && !utf8.ValidString(*input.DestinationTemplate)) {
		return nil, fmt.Errorf("%w: rendered message or destination unavailable", ErrCampaignReviewInputUnavailable)
	}
	encoded, err := json.Marshal(struct {
		MessageText string  `json:"message_text"`
		Destination *string `json:"destination"`
	}{MessageText: *input.RenderedBody, Destination: campaignReviewDestination(input.DestinationTemplate)})
	if err != nil {
		return nil, fmt.Errorf("campaign review input: %w", err)
	}
	userText := "Campaign review input:\n" + string(encoded)

	payload := map[string]any{
		"model":    p.model,
		"metadata": map[string]string{"purpose": campaignReviewFindingsContract},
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

// ParseResponse validates evidence against the exact examined facts.
func (p *ConfiguredCampaignReviewPolicy) ParseResponse(response *SmartTagOpenAIResult, input models.CampaignReviewInput) (models.CampaignReviewAIResult, error) {
	if response == nil || strings.TrimSpace(response.RawResponse) == "" {
		return models.CampaignReviewAIResult{}, ErrCampaignReviewResponseEmpty
	}
	if input.RenderedBody == nil {
		return models.CampaignReviewAIResult{}, fmt.Errorf("%w: message unavailable", ErrCampaignReviewResponseInvalid)
	}
	text, err := extractCampaignReviewResponseText(response.RawResponse)
	if err != nil {
		return models.CampaignReviewAIResult{}, fmt.Errorf("%w: invalid provider response", ErrCampaignReviewResponseInvalid)
	}
	limit := campaignReviewDefaultMaxExplanationChars
	if p != nil && p.maxExplanationChars > 0 {
		limit = p.maxExplanationChars
	}
	findings, err := parseCampaignReviewFindings([]byte(text), *input.RenderedBody, campaignReviewDestination(input.DestinationTemplate), limit)
	if err != nil {
		return models.CampaignReviewAIResult{}, err
	}
	return models.CampaignReviewAIResult{Findings: findings, Explanation: findings.Explanation}, nil
}

func campaignReviewDestination(destination *string) *string {
	if destination == nil || strings.TrimSpace(*destination) == "" {
		return nil
	}
	return destination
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
	if !utf8.ValidString(raw) || !campaignReviewUniqueJSONKeys([]byte(raw), false) {
		return "", errors.New("provider response is malformed")
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		return "", err
	}

	if body["error"] != nil || body["incomplete_details"] != nil {
		return "", errors.New("provider response failed or incomplete")
	}
	if status, exists := body["status"]; exists && status != "completed" {
		return "", errors.New("provider response incomplete")
	}
	if output, ok := body["output"].([]any); ok {
		for _, item := range output {
			if object, ok := item.(map[string]any); ok {
				if status, exists := object["status"]; exists && status != "completed" {
					return "", errors.New("provider output incomplete")
				}
				if object["type"] == "refusal" || object["refusal"] != nil {
					return "", errors.New("provider refused request")
				}
				if parts, ok := object["content"].([]any); ok {
					for _, part := range parts {
						if p, ok := part.(map[string]any); ok && (p["type"] == "refusal" || p["refusal"] != nil) {
							return "", errors.New("provider refused request")
						}
					}
				}
			}
		}
	}

	if outputText, ok := body["output_text"].(string); ok && strings.TrimSpace(outputText) != "" {
		return strings.TrimSpace(outputText), nil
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
				return strings.TrimSpace(text), nil
			}
			if textMap, ok := partMap["text"].(map[string]any); ok {
				if value, ok := textMap["value"].(string); ok && strings.TrimSpace(value) != "" {
					return strings.TrimSpace(value), nil
				}
			}
		}
	}
	return "", errors.New("response text not found")
}

// NewCampaignReviewAIReviewerFromConfig builds the AI review stage from
// deployment configuration. A disabled stage returns the unconfigured
// placeholder, so the default deployment reviews nothing, approves nothing, and
// makes no provider call. An enabled stage that cannot be wired fails loudly at
// initialization and is reported as a technical review failure.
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
	switch cfg.Transport {
	case "mock":
		factory.Mock = true
	case "live":
		// Staging can select live review while other providers remain mocked.
		// Preserve the configuration loader's per-client mock safeguard.
		factory.Mock = false
	case "":
		// Existing callers inherit the factory and client defaults.
	default:
		return nil, fmt.Errorf("%w: invalid AI transport", ErrCampaignReviewPolicyIncomplete)
	}
	if !factory.Mock && !cfg.OpenAI.Mock {
		endpoint, err := url.Parse(strings.TrimSpace(cfg.OpenAI.BaseURL))
		if err != nil || endpoint.Hostname() == "" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.ForceQuery || endpoint.Fragment != "" || (endpoint.Scheme != "http" && endpoint.Scheme != "https") {
			return nil, fmt.Errorf("%w: invalid AI endpoint", ErrCampaignReviewPolicyIncomplete)
		}
	}
	client, err := factory.OpenAI(cfg.OpenAI)
	if err != nil {
		return nil, fmt.Errorf("campaign review OpenAI client: %w", err)
	}
	return NewCampaignReviewOpenAIReviewer(client, policy), nil
}

// compile-time guard: the configured policy satisfies the adapter contract.
var _ CampaignReviewPolicyAdapter = (*ConfiguredCampaignReviewPolicy)(nil)
