package services

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/config"
	"github.com/amirphl/Yamata-no-Orochi/models"
)

func enabledCampaignReviewAIConfig() config.CampaignReviewAIConfig {
	return config.CampaignReviewAIConfig{
		Enabled:             true,
		SystemPrompt:        "Review the campaign and answer with one JSON object.",
		MaxExplanationChars: 200,
		OpenAI: config.SmartTagOpenAIConfig{
			APIKeyEnv:       "CAMPAIGN_REVIEW_TEST_OPENAI_API_KEY",
			BaseURL:         "https://api.openai.com/v1",
			Model:           "review-model",
			MaxOutputTokens: 700,
			Timeout:         30,
		},
	}
}

func mustConfiguredCampaignReviewPolicy(t *testing.T, cfg config.CampaignReviewAIConfig) CampaignReviewPolicyAdapter {
	t.Helper()
	policy, err := NewConfiguredCampaignReviewPolicy(cfg)
	if err != nil {
		t.Fatalf("NewConfiguredCampaignReviewPolicy() error = %v", err)
	}
	return policy
}

func campaignReviewPayloadMessages(t *testing.T, payload map[string]any) []map[string]any {
	t.Helper()
	messages, ok := payload["input"].([]map[string]any)
	if !ok || len(messages) != 2 {
		t.Fatalf("payload input = %#v, want two responses API messages", payload["input"])
	}
	return messages
}

func campaignReviewMessageText(t *testing.T, message map[string]any) string {
	t.Helper()
	content, ok := message["content"].([]map[string]any)
	if !ok || len(content) != 1 {
		t.Fatalf("message content = %#v, want one content part", message["content"])
	}
	text, ok := content[0]["text"].(string)
	if !ok {
		t.Fatalf("content part text = %#v, want a string", content[0]["text"])
	}
	return text
}

func TestConfiguredCampaignReviewPolicyBuildsResponsesPayload(t *testing.T) {
	cfg := enabledCampaignReviewAIConfig()
	temperature := 0.2
	effort := "low"
	cfg.OpenAI.Temperature = &temperature
	cfg.OpenAI.ReasoningEffort = &effort
	policy := mustConfiguredCampaignReviewPolicy(t, cfg)

	input := models.CampaignReviewInput{CampaignID: 42, Title: "Discounted bundle", TotalCost: 900}
	payload, err := policy.BuildPayload(input)
	if err != nil {
		t.Fatalf("BuildPayload() error = %v", err)
	}
	if payload["model"] != "review-model" {
		t.Fatalf("model = %#v, want review-model", payload["model"])
	}
	if payload["max_output_tokens"] != 700 {
		t.Fatalf("max_output_tokens = %#v, want 700", payload["max_output_tokens"])
	}
	if payload["temperature"] != temperature {
		t.Fatalf("temperature = %#v, want %v", payload["temperature"], temperature)
	}
	reasoning, ok := payload["reasoning"].(map[string]any)
	if !ok || reasoning["effort"] != "low" {
		t.Fatalf("reasoning = %#v, want effort low", payload["reasoning"])
	}

	messages := campaignReviewPayloadMessages(t, payload)
	if messages[0]["role"] != "system" || campaignReviewMessageText(t, messages[0]) != cfg.SystemPrompt {
		t.Fatalf("system message = %#v, want the configured prompt", messages[0])
	}
	if messages[1]["role"] != "user" {
		t.Fatalf("user message role = %#v, want user", messages[1]["role"])
	}
	userText := campaignReviewMessageText(t, messages[1])
	if !strings.Contains(userText, `"campaign_id":42`) || !strings.Contains(userText, `"title":"Discounted bundle"`) {
		t.Fatalf("user text = %q, want the frozen review input", userText)
	}
	hash, err := input.Hash()
	if err != nil {
		t.Fatalf("input.Hash() error = %v", err)
	}
	if !strings.Contains(userText, campaignReviewInputHashLabel+": "+hash) {
		t.Fatalf("user text = %q, want input hash %q", userText, hash)
	}
}

func TestConfiguredCampaignReviewPolicyOmitsOptionalSamplingSettings(t *testing.T) {
	policy := mustConfiguredCampaignReviewPolicy(t, enabledCampaignReviewAIConfig())

	payload, err := policy.BuildPayload(models.CampaignReviewInput{CampaignID: 1})
	if err != nil {
		t.Fatalf("BuildPayload() error = %v", err)
	}
	if _, ok := payload["temperature"]; ok {
		t.Fatalf("temperature = %#v, want it omitted when unset", payload["temperature"])
	}
	if _, ok := payload["reasoning"]; ok {
		t.Fatalf("reasoning = %#v, want it omitted when unset", payload["reasoning"])
	}
}

func TestConfiguredCampaignReviewPolicyRejectsIncompleteConfiguration(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*config.CampaignReviewAIConfig)
		want   string
	}{
		{name: "missing prompt", mutate: func(cfg *config.CampaignReviewAIConfig) { cfg.SystemPrompt = "" }, want: "CAMPAIGN_REVIEW_AI_SYSTEM_PROMPT"},
		{name: "missing model", mutate: func(cfg *config.CampaignReviewAIConfig) { cfg.OpenAI.Model = "" }, want: "CAMPAIGN_REVIEW_OPENAI_MODEL"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cfg := enabledCampaignReviewAIConfig()
			test.mutate(&cfg)
			policy, err := NewConfiguredCampaignReviewPolicy(cfg)
			if !errors.Is(err, ErrCampaignReviewPolicyIncomplete) {
				t.Fatalf("NewConfiguredCampaignReviewPolicy() error = %v, want %v", err, ErrCampaignReviewPolicyIncomplete)
			}
			if !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %q, want it to mention %q", err, test.want)
			}
			if policy != nil {
				t.Fatalf("policy = %#v, want nil on incomplete configuration", policy)
			}
		})
	}
}

func TestConfiguredCampaignReviewPolicyDefaultsOutputSettings(t *testing.T) {
	cfg := enabledCampaignReviewAIConfig()
	cfg.OpenAI.MaxOutputTokens = 0
	cfg.MaxExplanationChars = 0
	policy := mustConfiguredCampaignReviewPolicy(t, cfg)

	payload, err := policy.BuildPayload(models.CampaignReviewInput{CampaignID: 3})
	if err != nil {
		t.Fatalf("BuildPayload() error = %v", err)
	}
	if payload["max_output_tokens"] != campaignReviewDefaultMaxOutputTokens {
		t.Fatalf("max_output_tokens = %#v, want %d", payload["max_output_tokens"], campaignReviewDefaultMaxOutputTokens)
	}
	long := strings.Repeat("a", campaignReviewDefaultMaxExplanationChars+50)
	body, err := json.Marshal(map[string]any{
		"output_text": `{"decision":"pass","explanation":"` + long + `"}`,
	})
	if err != nil {
		t.Fatalf("marshal provider body: %v", err)
	}
	result, err := policy.ParseResponse(&SmartTagOpenAIResult{RawResponse: string(body)})
	if err != nil {
		t.Fatalf("ParseResponse() error = %v", err)
	}
	if len([]rune(result.Explanation)) != campaignReviewDefaultMaxExplanationChars {
		t.Fatalf("explanation length = %d, want %d", len([]rune(result.Explanation)), campaignReviewDefaultMaxExplanationChars)
	}
}

func TestConfiguredCampaignReviewPolicyParsesPassResponse(t *testing.T) {
	policy := mustConfiguredCampaignReviewPolicy(t, enabledCampaignReviewAIConfig())
	raw, err := json.Marshal(map[string]any{
		"id":          "resp-1",
		"output_text": `{"decision":"PASS","explanation":" Copy reads cleanly "}`,
	})
	if err != nil {
		t.Fatalf("marshal provider body: %v", err)
	}

	result, err := policy.ParseResponse(&SmartTagOpenAIResult{RawResponse: string(raw)})
	if err != nil {
		t.Fatalf("ParseResponse() error = %v", err)
	}
	if result.Decision != models.ReviewPass {
		t.Fatalf("Decision = %q, want %q", result.Decision, models.ReviewPass)
	}
	if result.Classification != models.CampaignReviewClassificationNotSuspicious {
		t.Fatalf("Classification = %q, want %q", result.Classification, models.CampaignReviewClassificationNotSuspicious)
	}
	if result.SuspiciousnessScore != nil {
		t.Fatalf("SuspiciousnessScore = %v, want nil when the model omits it", *result.SuspiciousnessScore)
	}
	if result.Explanation != "Copy reads cleanly" {
		t.Fatalf("Explanation = %q, want the trimmed explanation", result.Explanation)
	}
}

func TestConfiguredCampaignReviewPolicyParsesNestedSuspiciousResponse(t *testing.T) {
	policy := mustConfiguredCampaignReviewPolicy(t, enabledCampaignReviewAIConfig())
	body := map[string]any{
		"output": []any{
			map[string]any{"type": "reasoning", "content": []any{map[string]any{"type": "reasoning_text", "text": "not the answer"}}},
			map[string]any{"type": "message", "content": []any{
				map[string]any{"type": "output_text", "text": "```json\n{\"decision\":\"suspicious\",\"suspiciousness_score\":0.83,\"explanation\":\"Misleading claim\"}\n```"},
			}},
		},
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal provider body: %v", err)
	}

	result, err := policy.ParseResponse(&SmartTagOpenAIResult{RawResponse: string(raw)})
	if err != nil {
		t.Fatalf("ParseResponse() error = %v", err)
	}
	if result.Decision != models.ReviewSuspicious {
		t.Fatalf("Decision = %q, want %q", result.Decision, models.ReviewSuspicious)
	}
	if result.Classification != models.CampaignReviewClassificationSuspicious {
		t.Fatalf("Classification = %q, want %q", result.Classification, models.CampaignReviewClassificationSuspicious)
	}
	if result.SuspiciousnessScore == nil || *result.SuspiciousnessScore != 0.83 {
		t.Fatalf("SuspiciousnessScore = %v, want 0.83", result.SuspiciousnessScore)
	}
	if result.Explanation != "Misleading claim" {
		t.Fatalf("Explanation = %q, want the fenced JSON to be unwrapped", result.Explanation)
	}
}

func TestConfiguredCampaignReviewPolicyRejectsUnusableResponses(t *testing.T) {
	policy := mustConfiguredCampaignReviewPolicy(t, enabledCampaignReviewAIConfig())
	tests := []struct {
		name string
		body string
		want error
	}{
		{name: "nil result", body: "", want: ErrCampaignReviewResponseEmpty},
		{name: "missing text", body: `{"id":"resp-1"}`, want: ErrCampaignReviewResponseInvalid},
		{name: "not json", body: `{"output_text":"Simulated persona analysis for local testing."}`, want: ErrCampaignReviewResponseInvalid},
		{name: "truncated json", body: `{"output_text":"{\"decision\":\"pass\""}`, want: ErrCampaignReviewResponseInvalid},
		{name: "unknown decision", body: `{"output_text":"{\"decision\":\"approved\"}"}`, want: ErrCampaignReviewDecisionInvalid},
		{name: "self declared unconfigured", body: `{"output_text":"{\"decision\":\"unconfigured\"}"}`, want: ErrCampaignReviewDecisionInvalid},
		{name: "score above one", body: `{"output_text":"{\"decision\":\"suspicious\",\"suspiciousness_score\":1.4}"}`, want: ErrCampaignReviewResponseInvalid},
		{name: "negative score", body: `{"output_text":"{\"decision\":\"suspicious\",\"suspiciousness_score\":-0.1}"}`, want: ErrCampaignReviewResponseInvalid},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var result *SmartTagOpenAIResult
			if test.body != "" {
				result = &SmartTagOpenAIResult{RawResponse: test.body}
			}
			parsed, err := policy.ParseResponse(result)
			if !errors.Is(err, test.want) {
				t.Fatalf("ParseResponse() error = %v, want %v", err, test.want)
			}
			if parsed.Decision != "" || parsed.SuspiciousnessScore != nil {
				t.Fatalf("ParseResponse() = %#v, want an empty result on failure", parsed)
			}
		})
	}
}

func TestNewCampaignReviewAIReviewerFromConfigDisabledMakesNoProviderCall(t *testing.T) {
	reviewer, err := NewCampaignReviewAIReviewerFromConfig(config.CampaignReviewAIConfig{}, ExternalFactory{Mock: true})
	if err != nil {
		t.Fatalf("NewCampaignReviewAIReviewerFromConfig() error = %v", err)
	}

	result, err := reviewer.Review(context.Background(), models.CampaignReviewInput{CampaignID: 5})
	if err != nil {
		t.Fatalf("Review() error = %v", err)
	}
	if result.Decision != models.ReviewUnconfigured {
		t.Fatalf("Decision = %q, want %q", result.Decision, models.ReviewUnconfigured)
	}
	if result.SuspiciousnessScore != nil {
		t.Fatalf("SuspiciousnessScore = %v, want nil", *result.SuspiciousnessScore)
	}
}

func TestNewCampaignReviewAIReviewerFromConfigEnabledUsesMockTransport(t *testing.T) {
	reviewer, err := NewCampaignReviewAIReviewerFromConfig(enabledCampaignReviewAIConfig(), ExternalFactory{Mock: true})
	if err != nil {
		t.Fatalf("NewCampaignReviewAIReviewerFromConfig() error = %v", err)
	}

	result, err := reviewer.Review(context.Background(), models.CampaignReviewInput{CampaignID: 7})
	if !errors.Is(err, ErrCampaignReviewResponseInvalid) {
		t.Fatalf("Review() error = %v, want %v from the simulated provider body", err, ErrCampaignReviewResponseInvalid)
	}
	if result.Decision != models.ReviewUnconfigured {
		t.Fatalf("Decision = %q, want %q even when parsing fails", result.Decision, models.ReviewUnconfigured)
	}
	if result.Classification != models.CampaignReviewClassificationUnclassified {
		t.Fatalf("Classification = %q, want %q", result.Classification, models.CampaignReviewClassificationUnclassified)
	}
	if result.Error == nil || result.Error.Code != campaignReviewInvalidDecisionCode {
		t.Fatalf("Error = %v, want code %q", result.Error, campaignReviewInvalidDecisionCode)
	}
}

func TestNewCampaignReviewAIReviewerFromConfigEnabledRequiresAPICredential(t *testing.T) {
	cfg := enabledCampaignReviewAIConfig()
	t.Setenv(cfg.OpenAI.APIKeyEnv, "")

	reviewer, err := NewCampaignReviewAIReviewerFromConfig(cfg, ExternalFactory{})
	if err == nil || !strings.Contains(err.Error(), "OPENAI_API_KEY_NOT_CONFIGURED") {
		t.Fatalf("NewCampaignReviewAIReviewerFromConfig() error = %v, want a missing credential failure", err)
	}
	if reviewer != nil {
		t.Fatalf("reviewer = %#v, want nil when the transport cannot be built", reviewer)
	}
}

func TestUnavailableCampaignReviewAIReviewerReturnsTechnicalError(t *testing.T) {
	reviewer := NewUnavailableCampaignReviewAIReviewer("AI_CONFIGURATION_INVALID", "review settings are invalid")
	result, err := reviewer.Review(context.Background(), models.CampaignReviewInput{})
	if err == nil || result.Decision != models.ReviewUnconfigured || result.Error == nil || result.Error.Code != "AI_CONFIGURATION_INVALID" {
		t.Fatalf("unavailable reviewer = %+v, %v", result, err)
	}
}
