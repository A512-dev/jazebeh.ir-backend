package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const campaignReviewDevelopmentManifest = `{
  "version": "test-v1",
  "profile": "development",
  "regular_exempt_account_uuids": ["11111111-1111-4111-8111-111111111111"],
  "coefficient_1_5_exempt_account_uuids": ["22222222-2222-4222-8222-222222222222"],
  "authorized_shortener_hosts": ["JZBE.IR."],
  "tracking": {"placeholder": "{uid}", "allowed_components": ["path", "query_value"]},
  "prohibited_phrases": {"file": "prohibited.txt", "version": "phrases-v1"},
  "brand_domains": {"Brand": ["Shop.Example.COM"]}
}`

func writeCampaignReviewPolicyFixture(t *testing.T, manifest string, phrases []byte) string {
	t.Helper()

	directory := t.TempDir()
	if phrases != nil {
		if err := os.WriteFile(filepath.Join(directory, "prohibited.txt"), phrases, 0o600); err != nil {
			t.Fatalf("write prohibited phrases: %v", err)
		}
	}
	path := filepath.Join(directory, "policy.json")
	if err := os.WriteFile(path, []byte(manifest), 0o600); err != nil {
		t.Fatalf("write campaign review policy: %v", err)
	}
	return path
}

func TestLoadCampaignReviewPolicyNormalizesDevelopmentManifest(t *testing.T) {
	path := writeCampaignReviewPolicyFixture(t, campaignReviewDevelopmentManifest, []byte("foo, !bar\nfoo\n"))

	policy, err := LoadCampaignReviewPolicy(path)
	if err != nil {
		t.Fatalf("load policy: %v", err)
	}

	if policy.Profile != CampaignReviewProfileDevelopment {
		t.Fatalf("profile = %q, want development", policy.Profile)
	}
	if got := strings.Join(policy.AuthorizedShortenerHosts, ","); got != "jzbe.ir" {
		t.Fatalf("authorized hosts = %q, want jzbe.ir", got)
	}
	if got := strings.Join(policy.BrandDomains["brand"], ","); got != "shop.example.com" {
		t.Fatalf("brand domains = %q, want shop.example.com", got)
	}
	if got := strings.Join(policy.Phrases, ","); got != "foo,bar" {
		t.Fatalf("phrases = %q, want foo,bar", got)
	}
}

func TestLoadCampaignReviewPolicyLoadsTrackedFixtures(t *testing.T) {
	developmentPath := filepath.Join("campaign-review", "policy.development.json")
	development, err := LoadCampaignReviewPolicy(developmentPath)
	if err != nil {
		t.Fatalf("load development fixture: %v", err)
	}
	if len(development.Phrases) == 0 {
		t.Fatal("development fixture loaded no prohibited phrases")
	}

	template, err := LoadCampaignReviewPolicy(filepath.Join("campaign-review", "policy.example.json"))
	if err != nil {
		t.Fatalf("load template fixture: %v", err)
	}
	if template.Profile != CampaignReviewProfileTemplate {
		t.Fatalf("template profile = %q", template.Profile)
	}
	if len(template.Phrases) != 0 {
		t.Fatalf("template phrases = %v, want none", template.Phrases)
	}
}

func TestLoadCampaignReviewPolicyRejectsMalformedManifests(t *testing.T) {
	tests := []struct {
		name     string
		manifest string
		want     string
	}{
		{
			name:     "unknown field",
			manifest: strings.Replace(campaignReviewDevelopmentManifest, `"version"`, `"unexpected": true, "version"`, 1),
			want:     "unknown field",
		},
		{
			name:     "trailing value",
			manifest: campaignReviewDevelopmentManifest + "\n{}",
			want:     "more than one JSON value",
		},
		{
			name:     "development placeholder version",
			manifest: strings.Replace(campaignReviewDevelopmentManifest, `"test-v1"`, `"REPLACE_ME"`, 1),
			want:     "REPLACE_ME",
		},
		{
			name:     "unsupported profile",
			manifest: strings.Replace(campaignReviewDevelopmentManifest, `"development"`, `"staging"`, 1),
			want:     `profile "staging"`,
		},
		{
			name:     "empty host list",
			manifest: strings.Replace(campaignReviewDevelopmentManifest, `["JZBE.IR."]`, `[]`, 1),
			want:     "authorized_shortener_hosts must not be empty",
		},
		{
			name:     "host with scheme",
			manifest: strings.Replace(campaignReviewDevelopmentManifest, `"JZBE.IR."`, `"https://jzbe.ir"`, 1),
			want:     "bare hostname",
		},
		{
			name:     "non-version-4 uuid",
			manifest: strings.Replace(campaignReviewDevelopmentManifest, `11111111-1111-4111-8111-111111111111`, `11111111-1111-1111-1111-111111111111`, 1),
			want:     "version 4 UUID",
		},
		{
			name:     "phrase version placeholder",
			manifest: strings.Replace(campaignReviewDevelopmentManifest, `"phrases-v1"`, `"REPLACE_ME"`, 1),
			want:     "prohibited_phrases.version contains unresolved REPLACE_ME",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := writeCampaignReviewPolicyFixture(t, test.manifest, []byte("foo\n"))
			_, err := LoadCampaignReviewPolicy(path)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("load error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestLoadCampaignReviewPolicyRejectsMissingAndUnreadableFiles(t *testing.T) {
	if _, err := LoadCampaignReviewPolicy("   "); err == nil || !strings.Contains(err.Error(), "path is empty") {
		t.Fatalf("empty path error = %v", err)
	}

	missingManifest := filepath.Join(t.TempDir(), "missing.json")
	if _, err := LoadCampaignReviewPolicy(missingManifest); err == nil || !strings.Contains(err.Error(), "read campaign review policy") {
		t.Fatalf("missing manifest error = %v", err)
	}

	manifest := strings.Replace(campaignReviewDevelopmentManifest, `"prohibited.txt"`, `"missing.txt"`, 1)
	path := writeCampaignReviewPolicyFixture(t, manifest, nil)
	if _, err := LoadCampaignReviewPolicy(path); err == nil || !strings.Contains(err.Error(), "read prohibited phrases") {
		t.Fatalf("missing phrase file error = %v", err)
	}
}

func TestLoadCampaignReviewPolicyRejectsTemplateExemptAccounts(t *testing.T) {
	manifest := `{
  "version": "REPLACE_ME",
  "profile": "template",
  "regular_exempt_account_uuids": ["11111111-1111-4111-8111-111111111111"],
  "coefficient_1_5_exempt_account_uuids": [],
  "authorized_shortener_hosts": [],
  "tracking": {"placeholder": "{uid}", "allowed_components": ["path"]},
  "prohibited_phrases": {"file": "prohibited.txt", "version": "REPLACE_ME"},
  "brand_domains": {}
}`
	path := writeCampaignReviewPolicyFixture(t, manifest, nil)
	_, err := LoadCampaignReviewPolicy(path)
	if err == nil || !strings.Contains(err.Error(), "template profile must keep both exempt account UUID lists empty") {
		t.Fatalf("template exempt-account error = %v", err)
	}
}

func TestLoadCampaignReviewPolicyRejectsProductionPlaceholders(t *testing.T) {
	manifest := strings.ReplaceAll(campaignReviewDevelopmentManifest, `"development"`, `"production"`)
	manifest = strings.Replace(manifest, `"test-v1"`, `"REPLACE_ME"`, 1)
	path := writeCampaignReviewPolicyFixture(t, manifest, []byte("foo\n"))

	_, err := LoadCampaignReviewPolicy(path)
	if err == nil || !strings.Contains(err.Error(), "version contains unresolved REPLACE_ME") {
		t.Fatalf("production placeholder error = %v", err)
	}
}

func TestParseCampaignReviewProhibitedPhrases(t *testing.T) {
	phrases, err := parseCampaignReviewProhibitedPhrases("phrases.txt", []byte("\r\n foo , !bar\r\nfoo\n!  baz  \n"))
	if err != nil {
		t.Fatalf("parse phrases: %v", err)
	}
	if got := strings.Join(phrases, "|"); got != "foo|bar|baz" {
		t.Fatalf("phrases = %q, want foo|bar|baz", got)
	}
}

func TestParseCampaignReviewProhibitedPhrasesRejectsCorruptFiles(t *testing.T) {
	tests := []struct {
		name    string
		content []byte
		want    string
	}{
		{name: "invalid utf8", content: []byte("ok\n\xff\n"), want: "phrases.txt:2: prohibited phrase file is not valid UTF-8"},
		{name: "nul byte", content: []byte("ok\n\x00\n"), want: "phrases.txt:2: prohibited phrase file contains a NUL byte"},
		{name: "empty segment", content: []byte("ok\nfoo,,bar\n"), want: "phrases.txt:2: prohibited phrase entry is empty"},
		{name: "empty after bang", content: []byte("ok\n!\n"), want: "phrases.txt:2: prohibited phrase entry is empty after removing '!'"},
		{name: "only separators", content: []byte("\n , \n"), want: "phrases.txt:2: prohibited phrase entry is empty"},
		{name: "no phrases", content: []byte("\n\n"), want: "phrases.txt: prohibited phrase file contains no phrases"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := parseCampaignReviewProhibitedPhrases("phrases.txt", test.content)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("parse error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestValidateCampaignReviewPolicyEnvironment(t *testing.T) {
	tests := []struct {
		name         string
		policy       *CampaignReviewPolicy
		environment  string
		mockExternal bool
		wantErr      string
	}{
		{name: "nil policy", wantErr: "not loaded"},
		{name: "template cannot enforce", policy: &CampaignReviewPolicy{Profile: CampaignReviewProfileTemplate}, wantErr: "cannot enable review"},
		{name: "development needs mocks", policy: &CampaignReviewPolicy{Profile: CampaignReviewProfileDevelopment}, wantErr: "external services are live"},
		{name: "development with mocks", policy: &CampaignReviewPolicy{Profile: CampaignReviewProfileDevelopment}, environment: "staging", mockExternal: true},
		{name: "development fixture allowed for development", policy: &CampaignReviewPolicy{Profile: CampaignReviewProfileDevelopment}, environment: "development", mockExternal: true},
		{name: "development fixture rejected in production", policy: &CampaignReviewPolicy{Profile: CampaignReviewProfileDevelopment}, environment: "production", mockExternal: true, wantErr: "not allowed in production"},
		{name: "production needs live services", policy: &CampaignReviewPolicy{Profile: CampaignReviewProfileProduction}, environment: "production", mockExternal: true, wantErr: "external services are mocked"},
		{name: "production needs production environment", policy: &CampaignReviewPolicy{Profile: CampaignReviewProfileProduction}, environment: "staging", wantErr: "APP_ENV"},
		{name: "production ready", policy: &CampaignReviewPolicy{Profile: CampaignReviewProfileProduction}, environment: "production"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := ValidateCampaignReviewPolicyEnvironment(test.policy, test.environment, test.mockExternal)
			if test.wantErr == "" {
				if err != nil {
					t.Fatalf("validation error = %v, want nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("validation error = %v, want %q", err, test.wantErr)
			}
		})
	}
}

func TestValidateProductionConfigRequiresPolicyWhenReviewEnforcementIsEnabled(t *testing.T) {
	cfg := &ProductionConfig{CampaignReview: CampaignReviewConfig{
		Enabled:     true,
		TestTimeout: time.Minute,
		AI: CampaignReviewAIConfig{
			SystemPrompt: "Review this campaign.",
		},
	}}

	err := campaignReviewDiagnosticsError(cfg)
	if err == nil {
		t.Fatal("enforcement without a policy unexpectedly passed validation")
	}
	for _, want := range []string{"CAMPAIGN_REVIEW_POLICY_FILE", "CAMPAIGN_REVIEW_AI_ENABLED"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("validation error %q does not include %q", err, want)
		}
	}
}

func TestValidateProductionConfigRequiresTestTimeoutToCoverStages(t *testing.T) {
	cfg := &ProductionConfig{CampaignReview: CampaignReviewConfig{
		TestEnabled: true,
		Policy:      &CampaignReviewPolicy{Profile: CampaignReviewProfileDevelopment},
		TestTimeout: 90 * time.Second,
		AI: CampaignReviewAIConfig{
			Enabled:      true,
			SystemPrompt: "Review this campaign.",
			OpenAI: SmartTagOpenAIConfig{
				Model:           "review-model",
				Timeout:         60 * time.Second,
				MaxOutputTokens: 500,
			},
			MaxExplanationChars: 500,
		},
	}, SMS: SMSConfig{Timeout: 30 * time.Second}}

	err := campaignReviewDiagnosticsError(cfg)
	if err == nil || !strings.Contains(err.Error(), "CAMPAIGN_REVIEW_TEST_TIMEOUT") {
		t.Fatalf("validation error = %v, want test-timeout coverage failure", err)
	}
}

func campaignReviewDiagnosticsError(cfg *ProductionConfig) error {
	diagnostics := CampaignReviewDiagnostics(cfg, nil, nil)
	if len(diagnostics) == 0 {
		return nil
	}
	var messages []string
	for _, d := range diagnostics {
		messages = append(messages, d.Message)
	}
	return fmt.Errorf("%s", strings.Join(messages, "; "))
}

func TestCampaignReviewDiagnosticsAreSanitized(t *testing.T) {
	cfg := &ProductionConfig{MockExternal: true, SMS: SMSConfig{Timeout: 30 * time.Second}, CampaignReview: CampaignReviewConfig{
		Enabled: true, TestEnabled: true, TestTimeout: 120 * time.Second,
		AI: CampaignReviewAIConfig{Enabled: true, SystemPrompt: "TEMPLATE_NOT_CONFIGURED private", MaxExplanationChars: 1000, OpenAI: SmartTagOpenAIConfig{Timeout: time.Minute, MaxOutputTokens: 2000}},
	}}
	diagnostics := CampaignReviewDiagnostics(cfg, fmt.Errorf("secret prompt path"), fmt.Errorf("secret policy path"))
	codes := map[string]bool{}
	for _, d := range diagnostics {
		codes[d.Code] = true
		if strings.Contains(d.Message, "secret") || strings.Contains(d.Message, "private") {
			t.Fatalf("diagnostic exposed private data: %q", d.Message)
		}
	}
	if !codes["POLICY_CONFIGURATION_INVALID"] || !codes["AI_CONFIGURATION_INVALID"] {
		t.Fatalf("missing diagnostics: %+v", diagnostics)
	}
}

func TestCampaignReviewDiagnosticsRejectCorruptPromptAndMissingCredential(t *testing.T) {
	t.Setenv("CAMPAIGN_REVIEW_OPENAI_API_KEY_ENV", "CAMPAIGN_REVIEW_TEST_SECRET")
	t.Setenv("CAMPAIGN_REVIEW_TEST_SECRET", "")
	cfg := &ProductionConfig{CampaignReview: CampaignReviewConfig{AI: CampaignReviewAIConfig{
		Enabled: true, SystemPrompt: "valid prefix\x00invalid", MaxExplanationChars: 100,
		OpenAI: SmartTagOpenAIConfig{APIKeyEnv: "CAMPAIGN_REVIEW_TEST_SECRET", BaseURL: "https://api.example.test/v1", Model: "review-model", Timeout: time.Minute, MaxOutputTokens: 100},
	}}}
	diagnostics := CampaignReviewDiagnostics(cfg, nil, nil)
	codes := map[string]bool{}
	for _, diagnostic := range diagnostics {
		codes[diagnostic.Code] = true
		if strings.Contains(diagnostic.Message, "CAMPAIGN_REVIEW_TEST_SECRET") {
			t.Fatalf("diagnostic exposed credential variable name: %q", diagnostic.Message)
		}
	}
	if !codes["AI_CONFIGURATION_INVALID"] {
		t.Fatalf("missing invalid-AI diagnostic: %+v", diagnostics)
	}
}

func TestCampaignReviewDiagnosticsDetectInvalidTimeoutAndDisabledAI(t *testing.T) {
	t.Setenv("CAMPAIGN_REVIEW_TEST_TIMEOUT", "garbage")
	cfg := &ProductionConfig{MockExternal: true, CampaignReview: CampaignReviewConfig{TestEnabled: true, Policy: &CampaignReviewPolicy{}, TestTimeout: 120 * time.Second}}
	diagnostics := CampaignReviewDiagnostics(cfg, nil, nil)
	codes := map[string]bool{}
	for _, d := range diagnostics {
		codes[d.Code] = true
	}
	if !codes["AI_DISABLED"] || !codes[CampaignReviewPreviewTimeoutInvalid] || codes["AI_CONFIGURATION_INVALID"] {
		t.Fatalf("missing diagnostics: %+v", diagnostics)
	}
}
