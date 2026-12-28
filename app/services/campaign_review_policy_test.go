package services

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/config"
	"github.com/amirphl/Yamata-no-Orochi/models"
)

func enabledCampaignReviewAIConfig() config.CampaignReviewAIConfig {
	prompt, err := os.ReadFile("../../config/campaign-review/system-prompt.v1.txt")
	if err != nil {
		panic(err)
	}
	return config.CampaignReviewAIConfig{
		Enabled:             true,
		SystemPrompt:        string(prompt),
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
	body := "message"
	payload, err := policy.BuildPayload(models.CampaignReviewInput{RenderedBody: &body})
	if err != nil {
		t.Fatal(err)
	}
	if payload["model"] != "review-model" || payload["max_output_tokens"] != 700 || payload["temperature"] != temperature {
		t.Fatalf("payload=%v", payload)
	}
	reasoning, ok := payload["reasoning"].(map[string]any)
	if !ok || reasoning["effort"] != "low" {
		t.Fatalf("reasoning=%v", payload["reasoning"])
	}
	messages := campaignReviewPayloadMessages(t, payload)
	if messages[0]["role"] != "system" || campaignReviewMessageText(t, messages[0]) != strings.TrimSpace(cfg.SystemPrompt) || messages[1]["role"] != "user" {
		t.Fatalf("messages=%v", messages)
	}
}

func TestConfiguredCampaignReviewPolicyOmitsOptionalSamplingSettings(t *testing.T) {
	policy := mustConfiguredCampaignReviewPolicy(t, enabledCampaignReviewAIConfig())
	body := "message"
	payload, err := policy.BuildPayload(models.CampaignReviewInput{RenderedBody: &body})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := payload["temperature"]; ok {
		t.Fatal("temperature must be omitted")
	}
	if _, ok := payload["reasoning"]; ok {
		t.Fatal("reasoning must be omitted")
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

func TestConfiguredCampaignReviewPolicyRejectsLegacyDecisions(t *testing.T) {
	policy := mustConfiguredCampaignReviewPolicy(t, enabledCampaignReviewAIConfig())
	result, err := policy.ParseResponse(&SmartTagOpenAIResult{RawResponse: `{"output_text":"{\"decision\":\"pass\"}"}`}, models.CampaignReviewInput{})
	if !errors.Is(err, ErrCampaignReviewResponseInvalid) || result.Decision != "" {
		t.Fatalf("result=%+v err=%v", result, err)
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

func TestExplicitMockReviewTransportWithLiveFactory(t *testing.T) {
	cfg := enabledCampaignReviewAIConfig()
	cfg.Transport = "mock"
	t.Setenv(cfg.OpenAI.APIKeyEnv, "")
	reviewer, err := NewCampaignReviewAIReviewerFromConfig(cfg, ExternalFactory{Mock: false})
	if err != nil {
		t.Fatal(err)
	}
	client := reviewer.(*CampaignReviewOpenAIReviewer).client
	if _, ok := client.(mockSmartTagOpenAIClient); !ok {
		t.Fatalf("mock transport constructed %T", client)
	}
}
