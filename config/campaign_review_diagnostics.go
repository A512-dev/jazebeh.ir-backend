package config

import (
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const CampaignReviewPreviewTimeoutInvalid = "PREVIEW_TIMEOUT_INVALID"

func (c CampaignReviewConfig) PreviewTimeoutInvalid() bool {
	for _, d := range c.Diagnostics {
		if d.Code == CampaignReviewPreviewTimeoutInvalid {
			return true
		}
	}
	return false
}

// EffectiveTestTimeout keeps replay and recovery available when new previews are disabled.
func (c CampaignReviewConfig) EffectiveTestTimeout() time.Duration {
	if c.PreviewTimeoutInvalid() {
		return 120 * time.Second
	}
	return c.TestTimeout
}

// CampaignReviewDiagnostic is safe to log and persist; it contains no file
// contents, paths, credentials, or provider responses.
type CampaignReviewDiagnostic struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// CampaignReviewDiagnostics reports invalid review configuration separately
// from application startup validation. Unusable bundles never become policies.
func CampaignReviewDiagnostics(cfg *ProductionConfig, promptErr, policyErr error) []CampaignReviewDiagnostic {
	return campaignReviewDiagnostics(cfg, promptErr, policyErr)
}

func campaignReviewDiagnostics(cfg *ProductionConfig, promptErr, policyErr error) []CampaignReviewDiagnostic {
	var result []CampaignReviewDiagnostic
	add := func(code, message string) {
		result = append(result, CampaignReviewDiagnostic{Code: code, Message: message})
	}
	review := cfg.CampaignReview
	enabled := review.Enabled || review.TestEnabled
	if enabled && (policyErr != nil || review.Policy == nil) {
		add("POLICY_CONFIGURATION_INVALID", "CAMPAIGN_REVIEW_POLICY_FILE is missing or invalid for this environment")
	}
	if enabled && !review.AI.Enabled {
		add("AI_DISABLED", "CAMPAIGN_REVIEW_AI_ENABLED must be true for review")
	}
	if review.AI.Enabled {
		ai := review.AI
		transport := ai.Transport
		if transport == "" {
			if cfg.MockExternal {
				transport = "mock"
			} else {
				transport = "live"
			}
		}
		if transport != "mock" && transport != "live" {
			add("AI_CONFIGURATION_INVALID", "CAMPAIGN_REVIEW_AI_TRANSPORT must be mock or live")
		}
		if transport == "live" && cfg.MockExternal && os.Getenv("APP_ENV") != "staging" {
			add("AI_CONFIGURATION_INVALID", "live campaign review AI transport is supported only in staging when external services are mocked")
		}
		if promptErr != nil || strings.TrimSpace(ai.SystemPrompt) == "" || !utf8.ValidString(ai.SystemPrompt) || strings.ContainsRune(ai.SystemPrompt, '\x00') || strings.HasPrefix(strings.TrimSpace(ai.SystemPrompt), "TEMPLATE_NOT_CONFIGURED") {
			add("AI_CONFIGURATION_INVALID", "CAMPAIGN_REVIEW_AI_SYSTEM_PROMPT is missing or invalid")
		}
		if strings.TrimSpace(ai.OpenAI.Model) == "" {
			add("AI_CONFIGURATION_INVALID", "CAMPAIGN_REVIEW_OPENAI_MODEL is required")
		}
		if ai.OpenAI.Timeout <= 0 || invalidReviewDuration("CAMPAIGN_REVIEW_OPENAI_TIMEOUT") {
			add("AI_CONFIGURATION_INVALID", "CAMPAIGN_REVIEW_OPENAI_TIMEOUT must be a positive duration")
		}
		if ai.OpenAI.MaxOutputTokens <= 0 || invalidReviewInt("CAMPAIGN_REVIEW_OPENAI_MAX_OUTPUT_TOKENS") {
			add("AI_CONFIGURATION_INVALID", "CAMPAIGN_REVIEW_OPENAI_MAX_OUTPUT_TOKENS must be positive")
		}
		if ai.MaxExplanationChars <= 0 || invalidReviewInt("CAMPAIGN_REVIEW_AI_MAX_EXPLANATION_CHARS") {
			add("AI_CONFIGURATION_INVALID", "CAMPAIGN_REVIEW_AI_MAX_EXPLANATION_CHARS must be positive")
		}
		if transport == "live" {
			key := strings.TrimSpace(ai.OpenAI.APIKeyEnv)
			if key == "" {
				key = "OPENAI_API_KEY"
			}
			if strings.TrimSpace(os.Getenv(key)) == "" {
				add("AI_CONFIGURATION_INVALID", "campaign review provider credential is missing")
			}
			u, err := url.Parse(ai.OpenAI.BaseURL)
			if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
				add("AI_CONFIGURATION_INVALID", "CAMPAIGN_REVIEW_OPENAI_BASE_URL is invalid")
			}
		}
	}
	if review.TestEnabled && (review.TestTimeout <= 0 || invalidReviewDuration("CAMPAIGN_REVIEW_TEST_TIMEOUT") || (review.AI.OpenAI.Timeout > 0 && cfg.SMS.Timeout > 0 && review.TestTimeout <= review.AI.OpenAI.Timeout+cfg.SMS.Timeout) || (cfg.Server.WriteTimeout > 0 && review.TestTimeout >= cfg.Server.WriteTimeout)) {
		add(CampaignReviewPreviewTimeoutInvalid, "CAMPAIGN_REVIEW_TEST_TIMEOUT must exceed the AI and SMS timeouts and remain below the server write timeout")
	}
	return result
}

func invalidReviewDuration(key string) bool {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return false
	}
	_, err := time.ParseDuration(value)
	return err != nil
}

func invalidReviewInt(key string) bool {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return false
	}
	_, err := strconv.Atoi(value)
	return err != nil
}
