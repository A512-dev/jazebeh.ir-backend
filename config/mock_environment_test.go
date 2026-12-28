package config

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestDevelopmentTemplateLoadsWithMissingProviderCredentials(t *testing.T) {
	data, err := os.ReadFile("development.env.example")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if ok {
			t.Setenv(key, value)
		}
	}
	for _, key := range []string{
		"CAMPAIGN_REVIEW_ENABLED",
		"CAMPAIGN_REVIEW_TEST_ENABLED",
		"CAMPAIGN_REVIEW_AI_ENABLED",
		"CAMPAIGN_REVIEW_AI_TRANSPORT",
	} {
		t.Setenv(key, "")
	}
	t.Setenv("DB_PASSWORD", "test-password")
	t.Setenv("BALE_PROVIDER", "")
	t.Setenv("CAMPAIGN_REVIEW_POLICY_FILE", "./campaign-review/policy.development.json")
	t.Setenv("CAMPAIGN_REVIEW_AI_SYSTEM_PROMPT", "./campaign-review/system-prompt.development.txt")
	for _, key := range []string{"SMS_API_KEY", "ATIPAY_API_KEY", "PAYAM_SMS_ROOT_ACCESS_TOKEN", "BALE_API_ACCESS_KEY", "OPENAI_API_KEY", "EXTERNAL_SHORTLINK_API_TOKEN", "CANDOO_SMS_API_KEY"} {
		t.Setenv(key, "")
	}
	cfg, err := LoadProductionConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Bale.Provider != "safir" {
		t.Fatalf("default Bale provider = %q, want safir", cfg.Bale.Provider)
	}
	t.Setenv("BALE_PROVIDER", "najva")
	override, err := LoadProductionConfig()
	if err != nil {
		t.Fatal(err)
	}
	if override.Bale.Provider != "najva" {
		t.Fatalf("configured Bale provider = %q, want najva", override.Bale.Provider)
	}
	if !cfg.MockExternal || !cfg.Scheduler.MessageSendMockEnabled || !cfg.ExternalShortLink.Mock || !cfg.SmartTagEvaluation.OpenAI.Mock || !cfg.CampaignReview.AI.OpenAI.Mock || !cfg.Atipay.Mock {
		t.Fatal("mock integrations not selected")
	}
	if !cfg.CampaignReview.AI.Enabled || cfg.CampaignReview.AI.Transport != "mock" {
		t.Fatal("campaign review AI must default to enabled mock transport in the development template")
	}
	if !cfg.CampaignReview.Enabled || !cfg.CampaignReview.TestEnabled {
		t.Fatal("campaign review enforcement must default to enabled in the development template")
	}
	if cfg.CampaignReview.Policy == nil {
		t.Fatal("development policy fixture should load while enforcement is enabled")
	}
	if cfg.CampaignReview.TestTimeout != 120*time.Second {
		t.Fatalf("campaign review test timeout = %s, want 2m", cfg.CampaignReview.TestTimeout)
	}
	t.Setenv("CAMPAIGN_REVIEW_AI_TRANSPORT", "live")
	cfg, err = LoadProductionConfig()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.CampaignReview.AI.OpenAI.Mock {
		t.Fatal("live campaign review AI transport must stay mocked outside staging and production")
	}
	t.Setenv("CAMPAIGN_REVIEW_AI_TRANSPORT", "mock")
	t.Setenv("CAMPAIGN_REVIEW_TEST_ENABLED", "true")
	t.Setenv("CAMPAIGN_REVIEW_AI_ENABLED", "true")
	t.Setenv("CAMPAIGN_REVIEW_AI_SYSTEM_PROMPT", "")
	cfg, err = LoadProductionConfig()
	if err != nil {
		t.Fatalf("review configuration must not stop startup: %v", err)
	}
	if len(cfg.CampaignReview.Diagnostics) == 0 {
		t.Fatal("missing prompt must produce a review diagnostic")
	}
	t.Setenv("CAMPAIGN_REVIEW_POLICY_FILE", "campaign-review/policy.development.json")
	t.Setenv("CAMPAIGN_REVIEW_AI_SYSTEM_PROMPT", "campaign-review/system-prompt.development.txt")
	t.Setenv("CAMPAIGN_REVIEW_OPENAI_MODEL", "mock")
	validReviewConfig, err := LoadProductionConfig()
	if err != nil {
		t.Fatalf("valid mocked review configuration stopped startup: %v", err)
	}
	if validReviewConfig.CampaignReview.Policy == nil || validReviewConfig.CampaignReview.Policy.Profile != CampaignReviewProfileDevelopment {
		t.Fatalf("valid mocked review policy = %+v", validReviewConfig.CampaignReview.Policy)
	}
	if len(validReviewConfig.CampaignReview.Diagnostics) != 0 {
		t.Fatalf("valid mocked review configuration produced diagnostics: %+v", validReviewConfig.CampaignReview.Diagnostics)
	}
	for _, tc := range []struct{ name, key, value, code string }{
		{"missing policy", "CAMPAIGN_REVIEW_POLICY_FILE", "/missing/policy", "POLICY_CONFIGURATION_INVALID"},
		{"missing prompt", "CAMPAIGN_REVIEW_AI_SYSTEM_PROMPT", "/missing/prompt", "AI_CONFIGURATION_INVALID"},
		{"missing model", "CAMPAIGN_REVIEW_OPENAI_MODEL", "", "AI_CONFIGURATION_INVALID"},
		{"invalid timeout", "CAMPAIGN_REVIEW_TEST_TIMEOUT", "not-a-duration", CampaignReviewPreviewTimeoutInvalid},
		{"disabled ai", "CAMPAIGN_REVIEW_AI_ENABLED", "false", "AI_DISABLED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(tc.key, tc.value)
			loaded, err := LoadProductionConfig()
			if err != nil {
				t.Fatalf("review configuration stopped startup: %v", err)
			}
			if tc.code == CampaignReviewPreviewTimeoutInvalid && (len(loaded.CampaignReview.Diagnostics) != 1 || loaded.CampaignReview.EffectiveTestTimeout() != 120*time.Second) {
				t.Fatalf("invalid preview timeout affected shared settings: %+v", loaded.CampaignReview.Diagnostics)
			}
			for _, d := range loaded.CampaignReview.Diagnostics {
				if d.Code == tc.code {
					return
				}
			}
			t.Fatalf("missing %s: %+v", tc.code, loaded.CampaignReview.Diagnostics)
		})
	}
	t.Setenv("EXTERNAL_SERVICES_MODE", "live")
	if _, err := LoadProductionConfig(); err == nil {
		t.Fatal("development must reject live external services")
	}
}

func TestProductionRejectsMockExternalServices(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("EXTERNAL_SERVICES_MODE", "mock")

	_, err := LoadProductionConfig()
	if err == nil || !strings.Contains(err.Error(), "production requires EXTERNAL_SERVICES_MODE=live") {
		t.Fatalf("LoadProductionConfig() error = %v, want production mock-mode rejection", err)
	}
}

func TestStagingRequiresInternalGlitchTipDSN(t *testing.T) {
	data, err := os.ReadFile("staging.env.example")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if ok {
			t.Setenv(key, value)
		}
	}
	for _, key := range []string{
		"CAMPAIGN_REVIEW_ENABLED",
		"CAMPAIGN_REVIEW_TEST_ENABLED",
		"CAMPAIGN_REVIEW_AI_ENABLED",
		"CAMPAIGN_REVIEW_AI_TRANSPORT",
	} {
		t.Setenv(key, "")
	}
	t.Setenv("DB_PASSWORD", "test-password")
	t.Setenv("JWT_SECRET_KEY", "staging-test-secret-0123456789abcdef")
	t.Setenv("SMART_TAG_EVALUATION_OPENAI_MODEL", "mock")
	t.Setenv("SENTRY_DSN", "https://key@staging.jazebeh.ir/sentry/1")
	if _, err := LoadProductionConfig(); err == nil || !strings.Contains(err.Error(), "internal GlitchTip") {
		t.Fatalf("public staging DSN error = %v, want internal endpoint rejection", err)
	}
	t.Setenv("SENTRY_DSN", "http://key@sentry-beta:8000/sentry/1")
	cfg, err := LoadProductionConfig()
	if err != nil {
		t.Fatalf("internal staging DSN error = %v", err)
	}
	if !cfg.CampaignReview.Enabled || !cfg.CampaignReview.TestEnabled || !cfg.CampaignReview.AI.Enabled {
		t.Fatalf("staging campaign review defaults = enabled:%t preview:%t AI:%t; want all enabled", cfg.CampaignReview.Enabled, cfg.CampaignReview.TestEnabled, cfg.CampaignReview.AI.Enabled)
	}
	if cfg.CampaignReview.AI.Transport != "mock" || !cfg.CampaignReview.AI.OpenAI.Mock {
		t.Fatalf("staging campaign review transport = %q mock:%t; want mock transport", cfg.CampaignReview.AI.Transport, cfg.CampaignReview.AI.OpenAI.Mock)
	}
	t.Setenv("CAMPAIGN_REVIEW_ENABLED", "false")
	t.Setenv("CAMPAIGN_REVIEW_TEST_ENABLED", "false")
	t.Setenv("CAMPAIGN_REVIEW_AI_ENABLED", "false")
	cfg, err = LoadProductionConfig()
	if err != nil {
		t.Fatalf("explicit staging opt-out stopped startup: %v", err)
	}
	if cfg.CampaignReview.Enabled || cfg.CampaignReview.TestEnabled || cfg.CampaignReview.AI.Enabled {
		t.Fatalf("explicit staging opt-out was ignored: regular:%t preview:%t AI:%t", cfg.CampaignReview.Enabled, cfg.CampaignReview.TestEnabled, cfg.CampaignReview.AI.Enabled)
	}
}
