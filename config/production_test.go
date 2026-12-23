package config

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

var (
	productionConfigEnvCallPattern = regexp.MustCompile(
		`get(?:Optional)?Env(?:StringSlice|StringMap|Float64|Duration|String|Bool|Int)\("([A-Z0-9_]+)"`,
	)
	composeEnvironmentKeyPattern = regexp.MustCompile(`^      ([A-Z][A-Z0-9_]*)\s*:`)
	schedulerOmitPattern         = regexp.MustCompile(`omit\["([A-Z0-9_]+)"\]`)
	schedulerOverridePattern     = regexp.MustCompile(`override\["([A-Z0-9_]+)"\]`)

	schedulerIntentionalProductionConfigOmissions = map[string]struct{}{
		"ADMIN_2FA_MOBILES":              {},
		"ADMIN_DEPOSIT_REVIEWER":         {},
		"ADMIN_LOGIN_OTP_FORWARD_MOBILE": {},
		"ADMIN_OTP_BYPASS_MOBILES":       {},
		"ATIPAY_API_KEY":                 {},
		"ATIPAY_TERMINAL":                {},
		"BACKUP_S3_ACCESS_KEY":           {},
		"BACKUP_S3_BUCKET":               {},
		"BACKUP_S3_SECRET_KEY":           {},
		"CERTBOT_EMAIL":                  {},
		"GRAFANA_ADMIN_PASSWORD":         {},
		"OXA_API_KEY":                    {}, // CRYPTO_ENABLED is false in the scheduler.
		"REDIS_PASSWORD":                 {},
	}
)

func TestAppBetaComposePassesEveryProductionConfigEnvironmentVariable(t *testing.T) {
	_, testFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test file path")
	}
	testDirectory := filepath.Dir(testFile)

	productionConfig, err := os.ReadFile(filepath.Join(testDirectory, "production.go"))
	if err != nil {
		t.Fatalf("read production configuration: %v", err)
	}
	compose, err := os.ReadFile(filepath.Join(testDirectory, "..", "docker-compose.beta.yml"))
	if err != nil {
		t.Fatalf("read beta Compose file: %v", err)
	}

	appEnvironment, err := appBetaComposeEnvironmentKeys(compose)
	if err != nil {
		t.Fatalf("read app-beta environment: %v", err)
	}

	missing := make(map[string]struct{})
	for _, match := range productionConfigEnvCallPattern.FindAllStringSubmatch(string(productionConfig), -1) {
		if _, found := appEnvironment[match[1]]; !found {
			missing[match[1]] = struct{}{}
		}
	}
	if len(missing) == 0 {
		return
	}

	variables := make([]string, 0, len(missing))
	for variable := range missing {
		variables = append(variables, variable)
	}
	sort.Strings(variables)
	t.Fatalf("app-beta is missing production configuration environment variables: %s", strings.Join(variables, ", "))
}

func TestEnvTemplateIncludesEveryProductionConfigEnvironmentVariable(t *testing.T) {
	_, testFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test file path")
	}
	testDirectory := filepath.Dir(testFile)

	productionConfig, err := os.ReadFile(filepath.Join(testDirectory, "production.go"))
	if err != nil {
		t.Fatalf("read production configuration: %v", err)
	}
	template, err := os.ReadFile(filepath.Join(testDirectory, "..", "env.template"))
	if err != nil {
		t.Fatalf("read environment template: %v", err)
	}

	templateKeys := make(map[string]struct{})
	scanner := bufio.NewScanner(strings.NewReader(string(template)))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, _, found := strings.Cut(line, "=")
		if !found {
			continue
		}
		templateKeys[strings.TrimSpace(key)] = struct{}{}
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("read environment template: %v", err)
	}

	missing := make(map[string]struct{})
	for _, match := range productionConfigEnvCallPattern.FindAllStringSubmatch(string(productionConfig), -1) {
		if _, found := templateKeys[match[1]]; !found {
			missing[match[1]] = struct{}{}
		}
	}
	if len(missing) == 0 {
		return
	}

	variables := make([]string, 0, len(missing))
	for variable := range missing {
		variables = append(variables, variable)
	}
	sort.Strings(variables)
	t.Fatalf("env.template is missing production configuration environment variables: %s", strings.Join(variables, ", "))
}

func TestSchedulerDeploymentInheritsProductionConfigEnvironmentVariables(t *testing.T) {
	_, testFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test file path")
	}
	testDirectory := filepath.Dir(testFile)

	productionConfig, err := os.ReadFile(filepath.Join(testDirectory, "production.go"))
	if err != nil {
		t.Fatalf("read production configuration: %v", err)
	}
	schedulerDeployment, err := os.ReadFile(filepath.Join(testDirectory, "..", "scripts", "deploy-campaign-scheduler-beta.sh"))
	if err != nil {
		t.Fatalf("read scheduler deployment script: %v", err)
	}

	omitted := sourceEnvironmentKeys(schedulerOmitPattern, schedulerDeployment)
	overridden := sourceEnvironmentKeys(schedulerOverridePattern, schedulerDeployment)
	if _, isOverridden := overridden["EXTERNAL_SHORTLINK_ENABLED"]; !isOverridden {
		t.Fatal("scheduler deployment must override EXTERNAL_SHORTLINK_ENABLED")
	}
	if !strings.Contains(string(schedulerDeployment), "EXTERNAL_SHORTLINK_ENABLED=false\n") {
		t.Fatal("scheduler deployment must disable EXTERNAL_SHORTLINK_ENABLED")
	}
	if _, isOverridden := overridden["CLICK_RATE_SCHEDULER_ENABLED"]; !isOverridden ||
		!strings.Contains(string(schedulerDeployment), "CLICK_RATE_SCHEDULER_ENABLED=false\n") ||
		!strings.Contains(string(schedulerDeployment), "MAIN_CLICK_RATE_SETTING=\"$(source_env_value CLICK_RATE_SCHEDULER_ENABLED)\"") ||
		!strings.Contains(string(schedulerDeployment), "\"${MAIN_CLICK_RATE_SETTING,,}\" == \"true\"") {
		t.Fatal("click-rate scheduler must run only in the API container")
	}
	if _, isOverridden := overridden["SMART_TARGETING_EXECUTION_CALCULATION_SCHEDULER_ENABLED"]; !isOverridden ||
		!strings.Contains(string(schedulerDeployment), "SMART_TARGETING_EXECUTION_CALCULATION_SCHEDULER_ENABLED=false\n") ||
		!strings.Contains(string(schedulerDeployment), "MAIN_EXECUTION_CALCULATION_SETTING=\"$(source_env_value SMART_TARGETING_EXECUTION_CALCULATION_SCHEDULER_ENABLED)\"") ||
		!strings.Contains(string(schedulerDeployment), "\"${MAIN_EXECUTION_CALCULATION_SETTING,,}\" == \"true\"") {
		t.Fatal("Smart Targeting execution calculation must run only in the API container")
	}
	if !strings.Contains(string(schedulerDeployment), "[[ -n \"$expected\" && \"$expected\" != \\#* ]] || continue") {
		t.Fatal("scheduler deployment must ignore comments while verifying its Docker env file")
	}
	if !strings.Contains(
		string(schedulerDeployment),
		"MAIN_REFUND_SETTING=\"$(source_env_value CAMPAIGN_REFUND_RECONCILIATION_SCHEDULER_ENABLED)\"",
	) ||
		!strings.Contains(string(schedulerDeployment), "\"${MAIN_REFUND_SETTING,,}\" == \"true\"") ||
		!strings.Contains(string(schedulerDeployment), "CAMPAIGN_REFUND_RECONCILIATION_SCHEDULER_ENABLED=false\n") {
		t.Fatal("scheduler deployment must keep refund reconciliation in the API container")
	}
	for _, scheduler := range []string{
		"CAMPAIGN_AUDIENCE_REPORT_SCHEDULER_ENABLED",
		"BUNDLE_ACTION_FILE_SCHEDULER_ENABLED",
	} {
		if _, isOverridden := overridden[scheduler]; !isOverridden ||
			!strings.Contains(string(schedulerDeployment), scheduler+"=false\n") ||
			!strings.Contains(string(schedulerDeployment), "source_env_value "+scheduler) {
			t.Fatalf("scheduler deployment must keep %s in the API container", scheduler)
		}
	}
	missing := make(map[string]struct{})
	for _, match := range productionConfigEnvCallPattern.FindAllStringSubmatch(string(productionConfig), -1) {
		variable := match[1]
		if _, isIntentionallyOmitted := schedulerIntentionalProductionConfigOmissions[variable]; isIntentionallyOmitted {
			continue
		}
		if _, isOmitted := omitted[variable]; isOmitted {
			missing[variable] = struct{}{}
		}
		if strings.HasPrefix(variable, "EXTERNAL_SHORTLINK_") && variable != "EXTERNAL_SHORTLINK_ENABLED" {
			if _, isOverridden := overridden[variable]; isOverridden {
				missing[variable] = struct{}{}
			}
		}
	}
	if len(missing) == 0 {
		return
	}

	variables := make([]string, 0, len(missing))
	for variable := range missing {
		variables = append(variables, variable)
	}
	sort.Strings(variables)
	t.Fatalf("scheduler deployment does not preserve production configuration environment variables: %s", strings.Join(variables, ", "))
}

func TestSchedulerDeploymentDisablesCampaignReview(t *testing.T) {
	_, testFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test file path")
	}
	script, err := os.ReadFile(filepath.Join(filepath.Dir(testFile), "..", "scripts", "deploy-campaign-scheduler-beta.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(script), `$1 !~ /^CAMPAIGN_REVIEW_/`) {
		t.Fatal("scheduler must exclude review settings inherited from the API")
	}
	if strings.Contains(string(script), "CAMPAIGN_REVIEW_CONFIG_SOURCE") {
		t.Fatal("scheduler must not mount review configuration")
	}
}

func TestCampaignReviewPreviewUsesGenericAPIProxyDefaults(t *testing.T) {
	_, testFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test file path")
	}
	root := filepath.Join(filepath.Dir(testFile), "..")
	for _, name := range []string{"yamata-beta.conf", "staging.conf.template"} {
		path := filepath.Join(root, "docker", "nginx", "sites-available", name)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		contents := string(data)
		previewRoute := regexp.MustCompile(`location ~ \^/api/v1/campaigns/\[\^/\]\+/test-send\$`)
		if previewRoute.MatchString(contents) {
			t.Fatalf("%s must let /test-send use the generic API proxy defaults", name)
		}
		catchAll := regexp.MustCompile(`(?s)location ~ \^/api/ \{([^}]*)\}`).FindStringSubmatch(contents)
		if len(catchAll) != 2 {
			t.Fatalf("%s is missing the generic API proxy route", name)
		}
		if strings.Contains(catchAll[1], "proxy_read_timeout") || strings.Contains(catchAll[1], "proxy_send_timeout") {
			t.Fatalf("%s changes the existing generic API proxy timeout", name)
		}
	}
}

func TestCampaignReviewBundleMountAllowsMissingHostDirectory(t *testing.T) {
	_, testFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test file path")
	}
	compose, err := os.ReadFile(filepath.Join(filepath.Dir(testFile), "..", "docker-compose.beta.yml"))
	if err != nil {
		t.Fatal(err)
	}
	contents := string(compose)
	if !strings.Contains(contents, "source: ${CAMPAIGN_REVIEW_CONFIG_DIR:-/etc/yamata/campaign-review}\n        target: /etc/yamata/campaign-review\n        read_only: true\n        bind:\n          create_host_path: true") {
		t.Fatal("production review bundle mount must create a missing host directory and remain read-only")
	}
}

func sourceEnvironmentKeys(pattern *regexp.Regexp, source []byte) map[string]struct{} {
	keys := make(map[string]struct{})
	for _, match := range pattern.FindAllStringSubmatch(string(source), -1) {
		keys[match[1]] = struct{}{}
	}
	return keys
}

func appBetaComposeEnvironmentKeys(compose []byte) (map[string]struct{}, error) {
	keys := make(map[string]struct{})
	scanner := bufio.NewScanner(strings.NewReader(string(compose)))
	inAppService := false
	inEnvironment := false

	for scanner.Scan() {
		line := scanner.Text()
		if line == "  app-beta:" {
			inAppService = true
			continue
		}
		if !inAppService {
			continue
		}
		if line == "    environment:" {
			inEnvironment = true
			continue
		}
		if inEnvironment && strings.HasPrefix(line, "    ") && !strings.HasPrefix(line, "      ") {
			break
		}
		if !inEnvironment {
			continue
		}
		if match := composeEnvironmentKeyPattern.FindStringSubmatch(line); match != nil {
			keys[match[1]] = struct{}{}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return keys, nil
}

func TestLoadSchedulerConfigReadsTagTestPerformanceSettings(t *testing.T) {
	t.Setenv("CAMPAIGN_EXECUTION_MAX_PARALLEL_RUNS", "3")
	t.Setenv("SMS_CAMPAIGN_BATCH_SEND_CONCURRENCY", "5")
	t.Setenv("TAG_TEST_PERFORMANCE_SCHEDULER_ENABLED", "true")
	t.Setenv("TAG_TEST_PERFORMANCE_SCHEDULER_INTERVAL", "45s")
	t.Setenv("TAG_TEST_PERFORMANCE_SCHEDULER_BATCH_SIZE", "17")

	cfg := loadSchedulerConfig()
	if cfg.CampaignExecutionMaxParallelRuns != 3 {
		t.Fatalf("CampaignExecutionMaxParallelRuns = %d, want 3", cfg.CampaignExecutionMaxParallelRuns)
	}
	if cfg.SMSCampaignBatchSendConcurrency != 5 {
		t.Fatalf("SMSCampaignBatchSendConcurrency = %d, want 5", cfg.SMSCampaignBatchSendConcurrency)
	}
	if !cfg.TagTestPerformanceSchedulerEnabled {
		t.Fatal("TagTestPerformanceSchedulerEnabled = false, want true")
	}
	if cfg.TagTestPerformanceSchedulerInterval != 45*time.Second {
		t.Fatalf("TagTestPerformanceSchedulerInterval = %s, want 45s", cfg.TagTestPerformanceSchedulerInterval)
	}
	if cfg.TagTestPerformanceSchedulerBatchSize != 17 {
		t.Fatalf("TagTestPerformanceSchedulerBatchSize = %d, want 17", cfg.TagTestPerformanceSchedulerBatchSize)
	}
}

func TestLoadSchedulerConfigReadsPlatformBatchSendConcurrency(t *testing.T) {
	t.Setenv("BALE_CAMPAIGN_BATCH_SEND_CONCURRENCY", "2")
	t.Setenv("RUBIKA_CAMPAIGN_BATCH_SEND_CONCURRENCY", "3")
	t.Setenv("SPLUS_CAMPAIGN_BATCH_SEND_CONCURRENCY", "4")

	cfg := loadSchedulerConfig()
	if cfg.BaleCampaignBatchSendConcurrency != 2 ||
		cfg.RubikaCampaignBatchSendConcurrency != 3 ||
		cfg.SplusCampaignBatchSendConcurrency != 4 {
		t.Fatalf("platform batch concurrency = Bale:%d Rubika:%d Splus:%d, want 2/3/4",
			cfg.BaleCampaignBatchSendConcurrency,
			cfg.RubikaCampaignBatchSendConcurrency,
			cfg.SplusCampaignBatchSendConcurrency,
		)
	}
}

func TestPlatformBatchSendConcurrencyDefaultsToOne(t *testing.T) {
	for _, key := range []string{
		"BALE_CAMPAIGN_BATCH_SEND_CONCURRENCY",
		"RUBIKA_CAMPAIGN_BATCH_SEND_CONCURRENCY",
		"SPLUS_CAMPAIGN_BATCH_SEND_CONCURRENCY",
	} {
		t.Setenv(key, "")
	}
	cfg := loadSchedulerConfig()
	if cfg.BaleCampaignBatchSendConcurrency != 1 ||
		cfg.RubikaCampaignBatchSendConcurrency != 1 ||
		cfg.SplusCampaignBatchSendConcurrency != 1 {
		t.Fatalf("platform batch concurrency defaults = Bale:%d Rubika:%d Splus:%d, want 1/1/1",
			cfg.BaleCampaignBatchSendConcurrency,
			cfg.RubikaCampaignBatchSendConcurrency,
			cfg.SplusCampaignBatchSendConcurrency,
		)
	}
}

func TestLoadSchedulerConfigReadsClickRateSettings(t *testing.T) {
	t.Setenv("CLICK_RATE_SCHEDULER_ENABLED", "true")
	t.Setenv("CLICK_RATE_SCHEDULER_INTERVAL", "37s")
	t.Setenv("CLICK_RATE_SCHEDULER_BATCH_SIZE", "777")
	t.Setenv("CLICK_RATE_SCHEDULER_MAX_BATCHES_PER_RUN", "13")
	t.Setenv("CLICK_RATE_SCHEDULER_JOB_TIMEOUT", "11s")

	cfg := loadSchedulerConfig()
	if !cfg.ClickRateSchedulerEnabled ||
		cfg.ClickRateSchedulerInterval != 37*time.Second ||
		cfg.ClickRateSchedulerBatchSize != 777 ||
		cfg.ClickRateSchedulerMaxBatchesPerRun != 13 ||
		cfg.ClickRateSchedulerJobTimeout != 11*time.Second {
		t.Fatalf("click rate scheduler config = %+v", cfg)
	}
}

func TestClickRateSchedulerEnabledByDefault(t *testing.T) {
	t.Setenv("CLICK_RATE_SCHEDULER_ENABLED", "")
	if !loadSchedulerConfig().ClickRateSchedulerEnabled {
		t.Fatal("click rate scheduler must be enabled by default")
	}
	t.Setenv("CLICK_RATE_SCHEDULER_ENABLED", "false")
	if loadSchedulerConfig().ClickRateSchedulerEnabled {
		t.Fatal("explicit false must disable the click rate scheduler")
	}
}

func TestValidateProductionConfigRejectsInvalidSMSBatchSendConcurrency(t *testing.T) {
	cfg := &ProductionConfig{Scheduler: SchedulerConfig{SMSCampaignBatchSendConcurrency: 6}}
	err := ValidateProductionConfig(cfg)
	if err == nil || !strings.Contains(err.Error(), "SMS_CAMPAIGN_BATCH_SEND_CONCURRENCY") {
		t.Fatalf("validation error = %v, want SMS batch concurrency range failure", err)
	}
}

func TestValidateProductionConfigRejectsInvalidPlatformBatchSendConcurrency(t *testing.T) {
	for _, tc := range []struct {
		name  string
		key   string
		apply func(*SchedulerConfig)
	}{
		{name: "Bale", key: "BALE_CAMPAIGN_BATCH_SEND_CONCURRENCY", apply: func(cfg *SchedulerConfig) {
			cfg.BaleCampaignBatchSendConcurrency = 6
		}},
		{name: "Rubika", key: "RUBIKA_CAMPAIGN_BATCH_SEND_CONCURRENCY", apply: func(cfg *SchedulerConfig) {
			cfg.RubikaCampaignBatchSendConcurrency = 6
		}},
		{name: "Splus", key: "SPLUS_CAMPAIGN_BATCH_SEND_CONCURRENCY", apply: func(cfg *SchedulerConfig) {
			cfg.SplusCampaignBatchSendConcurrency = 6
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			schedulerCfg := SchedulerConfig{
				SMSCampaignBatchSendConcurrency:    1,
				BaleCampaignBatchSendConcurrency:   1,
				RubikaCampaignBatchSendConcurrency: 1,
				SplusCampaignBatchSendConcurrency:  1,
			}
			tc.apply(&schedulerCfg)
			err := ValidateProductionConfig(&ProductionConfig{Scheduler: schedulerCfg})
			if err == nil || !strings.Contains(err.Error(), tc.key) {
				t.Fatalf("validation error = %v, want %s range failure", err, tc.key)
			}
		})
	}
}

func TestLoadSchedulerConfigReadsCampaignRefundReconciliationSettings(t *testing.T) {
	t.Setenv("CAMPAIGN_REFUND_RECONCILIATION_SCHEDULER_ENABLED", "true")
	t.Setenv("CAMPAIGN_REFUND_RECONCILIATION_POLL_INTERVAL", "17s")
	t.Setenv("CAMPAIGN_REFUND_RECONCILIATION_ELIGIBILITY_DELAY", "73h")
	t.Setenv("CAMPAIGN_REFUND_RECONCILIATION_JOB_TIMEOUT", "21s")
	t.Setenv("CAMPAIGN_REFUND_RECONCILIATION_LEASE_DURATION", "2m")
	t.Setenv("CAMPAIGN_REFUND_RECONCILIATION_DISCOVERY_BATCH_SIZE", "123")
	t.Setenv("CAMPAIGN_REFUND_RECONCILIATION_MAX_PARALLEL_RUNS", "2")
	t.Setenv("CAMPAIGN_REFUND_RECONCILIATION_MAX_ATTEMPTS", "5")
	t.Setenv("CAMPAIGN_REFUND_RECONCILIATION_RETRY_BASE", "3m")
	t.Setenv("CAMPAIGN_REFUND_RECONCILIATION_RETRY_MAX", "19m")

	cfg := loadSchedulerConfig()
	if !cfg.CampaignRefundReconciliationSchedulerEnabled || cfg.CampaignRefundReconciliationPollInterval != 17*time.Second ||
		cfg.CampaignRefundReconciliationEligibilityDelay != 73*time.Hour ||
		cfg.CampaignRefundReconciliationJobTimeout != 21*time.Second ||
		cfg.CampaignRefundReconciliationLeaseDuration != 2*time.Minute ||
		cfg.CampaignRefundReconciliationDiscoveryBatchSize != 123 ||
		cfg.CampaignRefundReconciliationMaxParallelRuns != 2 ||
		cfg.CampaignRefundReconciliationMaxAttempts != 5 ||
		cfg.CampaignRefundReconciliationRetryBase != 3*time.Minute ||
		cfg.CampaignRefundReconciliationRetryMax != 19*time.Minute {
		t.Fatalf("campaign refund scheduler config = %+v", cfg)
	}
}

func TestLoadSchedulerConfigDefaultsRefundEligibilityToNinetySixHours(t *testing.T) {
	t.Setenv("CAMPAIGN_REFUND_RECONCILIATION_ELIGIBILITY_DELAY", "")
	if got := loadSchedulerConfig().CampaignRefundReconciliationEligibilityDelay; got != 96*time.Hour {
		t.Fatalf("CampaignRefundReconciliationEligibilityDelay = %s, want 96h", got)
	}
}

func TestLoadSchedulerConfigReadsPayamBalanceMonitorSettings(t *testing.T) {
	t.Setenv("PAYAM_BALANCE_MONITOR_ENABLED", "false")
	t.Setenv("PAYAM_BALANCE_MONITOR_INTERVAL", "17m")
	t.Setenv("PAYAM_BALANCE_MONITOR_THRESHOLD_TOMANS", "123456789")
	t.Setenv("PAYAM_BALANCE_MONITOR_MAX_ALERT_INTERVAL", "3h")

	cfg := loadSchedulerConfig()
	if cfg.PayamBalanceMonitorEnabled {
		t.Fatal("PayamBalanceMonitorEnabled = true, want false")
	}
	if cfg.PayamBalanceMonitorInterval != 17*time.Minute {
		t.Fatalf("PayamBalanceMonitorInterval = %s, want 17m", cfg.PayamBalanceMonitorInterval)
	}
	if cfg.PayamBalanceMonitorThresholdTomans != 123456789 {
		t.Fatalf("PayamBalanceMonitorThresholdTomans = %d, want 123456789", cfg.PayamBalanceMonitorThresholdTomans)
	}
	if cfg.PayamBalanceMonitorMaxAlertInterval != 3*time.Hour {
		t.Fatalf("PayamBalanceMonitorMaxAlertInterval = %s, want 3h", cfg.PayamBalanceMonitorMaxAlertInterval)
	}
}

func TestLoadSchedulerConfigReadsCandooBalanceMonitorSettings(t *testing.T) {
	t.Setenv("CANDOO_BALANCE_MONITOR_ENABLED", "false")
	t.Setenv("CANDOO_BALANCE_MONITOR_INTERVAL", "19m")
	t.Setenv("CANDOO_BALANCE_MONITOR_THRESHOLD_TOMANS", "987654321")
	t.Setenv("CANDOO_BALANCE_MONITOR_MAX_ALERT_INTERVAL", "4h")

	cfg := loadSchedulerConfig()
	if cfg.CandooBalanceMonitorEnabled {
		t.Fatal("CandooBalanceMonitorEnabled = true, want false")
	}
	if cfg.CandooBalanceMonitorInterval != 19*time.Minute {
		t.Fatalf("CandooBalanceMonitorInterval = %s, want 19m", cfg.CandooBalanceMonitorInterval)
	}
	if cfg.CandooBalanceMonitorThresholdTomans != 987654321 {
		t.Fatalf("CandooBalanceMonitorThresholdTomans = %d, want 987654321", cfg.CandooBalanceMonitorThresholdTomans)
	}
	if cfg.CandooBalanceMonitorMaxAlertInterval != 4*time.Hour {
		t.Fatalf("CandooBalanceMonitorMaxAlertInterval = %s, want 4h", cfg.CandooBalanceMonitorMaxAlertInterval)
	}
}

func TestCandooBalanceMonitorDefaultsToCandooSMSState(t *testing.T) {
	t.Setenv("CANDOO_SMS_ENABLED", "true")
	t.Setenv("CANDOO_BALANCE_MONITOR_ENABLED", "")
	if !loadSchedulerConfig().CandooBalanceMonitorEnabled {
		t.Fatal("CandooBalanceMonitorEnabled = false, want Candoo SMS default true")
	}

	t.Setenv("CANDOO_BALANCE_MONITOR_ENABLED", "false")
	if loadSchedulerConfig().CandooBalanceMonitorEnabled {
		t.Fatal("CandooBalanceMonitorEnabled = true, want explicit false")
	}
}

func TestReadConfigTextFilePreservesMultilineContent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prompt")
	want := "first line\n\n  indented line\nlast line\n"
	if err := os.WriteFile(path, []byte(want), 0o600); err != nil {
		t.Fatalf("write prompt fixture: %v", err)
	}

	got, err := readConfigTextFile(path, true)
	if err != nil {
		t.Fatalf("readConfigTextFile() error = %v", err)
	}
	if got != want {
		t.Fatalf("readConfigTextFile() = %q, want %q", got, want)
	}
}

func TestReadConfigTextFileAllowsMissingOptionalFile(t *testing.T) {
	got, err := readConfigTextFile(filepath.Join(t.TempDir(), "missing"), false)
	if err != nil {
		t.Fatalf("readConfigTextFile() error = %v", err)
	}
	if got != "" {
		t.Fatalf("readConfigTextFile() = %q, want empty string", got)
	}
}

func TestReadConfigTextFileRejectsMissingRequiredFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing")
	_, err := readConfigTextFile(path, true)
	if err == nil {
		t.Fatal("readConfigTextFile() error = nil, want an error")
	}
	if !strings.Contains(err.Error(), path) {
		t.Fatalf("readConfigTextFile() error = %q, want path %q", err, path)
	}
}

func TestOptionalOpenAIEnvironmentValues(t *testing.T) {
	t.Run("unset values return nil", func(t *testing.T) {
		t.Setenv("TEST_OPTIONAL_STRING", "")
		t.Setenv("TEST_OPTIONAL_FLOAT", "")
		if got := getOptionalEnvString("TEST_OPTIONAL_STRING"); got != nil {
			t.Fatalf("getOptionalEnvString() = %q, want nil", *got)
		}
		if got := getOptionalEnvFloat64("TEST_OPTIONAL_FLOAT"); got != nil {
			t.Fatalf("getOptionalEnvFloat64() = %v, want nil", *got)
		}
	})

	t.Run("configured values return pointers", func(t *testing.T) {
		t.Setenv("TEST_OPTIONAL_STRING", "high")
		t.Setenv("TEST_OPTIONAL_FLOAT", "0")
		if got := getOptionalEnvString("TEST_OPTIONAL_STRING"); got == nil || *got != "high" {
			t.Fatalf("getOptionalEnvString() = %v, want high", got)
		}
		if got := getOptionalEnvFloat64("TEST_OPTIONAL_FLOAT"); got == nil || *got != 0 {
			t.Fatalf("getOptionalEnvFloat64() = %v, want 0", got)
		}
	})
}

func TestLoadSchedulerConfigReadsSmartTargetingCapacitySchedulerFlag(t *testing.T) {
	t.Run("disabled by default", func(t *testing.T) {
		t.Setenv("SMART_TARGETING_CAPACITY_SCHEDULER_ENABLED", "")
		if loadSchedulerConfig().SmartTargetingCapacitySchedulerEnabled {
			t.Fatal("SmartTargetingCapacitySchedulerEnabled = true, want false")
		}
	})

	t.Run("enabled explicitly", func(t *testing.T) {
		t.Setenv("SMART_TARGETING_CAPACITY_SCHEDULER_ENABLED", "true")
		if !loadSchedulerConfig().SmartTargetingCapacitySchedulerEnabled {
			t.Fatal("SmartTargetingCapacitySchedulerEnabled = false, want true")
		}
	})
}

func TestLoadSchedulerConfigReadsIndependentSmartTargetingTestSamplingSchedulerFlag(t *testing.T) {
	t.Run("sampling concurrency defaults to one", func(t *testing.T) {
		t.Setenv("SMART_TARGETING_TEST_SAMPLING_MAX_PARALLEL_RUNS", "")
		if got := loadSchedulerConfig().SmartTargetingTestSamplingMaxParallelRuns; got != 1 {
			t.Fatalf("SmartTargetingTestSamplingMaxParallelRuns = %d, want 1", got)
		}
	})

	t.Run("sampling concurrency can be increased explicitly", func(t *testing.T) {
		t.Setenv("SMART_TARGETING_TEST_SAMPLING_MAX_PARALLEL_RUNS", "2")
		if got := loadSchedulerConfig().SmartTargetingTestSamplingMaxParallelRuns; got != 2 {
			t.Fatalf("SmartTargetingTestSamplingMaxParallelRuns = %d, want 2", got)
		}
	})

	t.Run("inherits capacity flag when unset", func(t *testing.T) {
		t.Setenv("SMART_TARGETING_CAPACITY_SCHEDULER_ENABLED", "true")
		t.Setenv("SMART_TARGETING_TEST_SAMPLING_SCHEDULER_ENABLED", "")
		if !loadSchedulerConfig().SmartTargetingTestSamplingSchedulerEnabled {
			t.Fatal("SmartTargetingTestSamplingSchedulerEnabled = false, want backward-compatible true")
		}
	})

	t.Run("sampling can run without capacity", func(t *testing.T) {
		t.Setenv("SMART_TARGETING_CAPACITY_SCHEDULER_ENABLED", "false")
		t.Setenv("SMART_TARGETING_TEST_SAMPLING_SCHEDULER_ENABLED", "true")
		cfg := loadSchedulerConfig()
		if cfg.SmartTargetingCapacitySchedulerEnabled || !cfg.SmartTargetingTestSamplingSchedulerEnabled {
			t.Fatalf(
				"scheduler flags = capacity:%t sampling:%t, want false/true",
				cfg.SmartTargetingCapacitySchedulerEnabled,
				cfg.SmartTargetingTestSamplingSchedulerEnabled,
			)
		}
	})

	t.Run("sampling can be disabled while capacity runs", func(t *testing.T) {
		t.Setenv("SMART_TARGETING_CAPACITY_SCHEDULER_ENABLED", "true")
		t.Setenv("SMART_TARGETING_TEST_SAMPLING_SCHEDULER_ENABLED", "false")
		cfg := loadSchedulerConfig()
		if !cfg.SmartTargetingCapacitySchedulerEnabled || cfg.SmartTargetingTestSamplingSchedulerEnabled {
			t.Fatalf(
				"scheduler flags = capacity:%t sampling:%t, want true/false",
				cfg.SmartTargetingCapacitySchedulerEnabled,
				cfg.SmartTargetingTestSamplingSchedulerEnabled,
			)
		}
	})
}

func TestLoadSchedulerConfigReadsMessageSendMockFlag(t *testing.T) {
	t.Run("disabled by default", func(t *testing.T) {
		t.Setenv("CAMPAIGN_MESSAGE_SEND_MOCK_ENABLED", "")
		if loadSchedulerConfig().MessageSendMockEnabled {
			t.Fatal("MessageSendMockEnabled = true, want false")
		}
	})

	t.Run("enabled explicitly", func(t *testing.T) {
		t.Setenv("CAMPAIGN_MESSAGE_SEND_MOCK_ENABLED", "true")
		if !loadSchedulerConfig().MessageSendMockEnabled {
			t.Fatal("MessageSendMockEnabled = false, want true")
		}
	})
}

func TestLoadProductionConfigReadsCandooSMSSettings(t *testing.T) {
	t.Setenv("CANDOO_SMS_ENABLED", "true")
	t.Setenv("CANDOO_SMS_API_KEY", "candoo-key")
	t.Setenv("CANDOO_SMS_MESSAGE_TYPE", "2")
	t.Setenv("CANDOO_SMS_RETRY_COUNT", "4")
	t.Setenv("CANDOO_SMS_VALIDITY_PERIOD", "300")
	t.Setenv("CANDOO_SMS_MAX_REQUESTS_PER_SECOND", "7")
	t.Setenv("CANDOO_SMS_STATUS_MAP", "-1:pending,100:successful,200:unsuccessful")

	cfg := loadCandooSMSConfig()
	if !cfg.Enabled || cfg.APIKey != "candoo-key" || cfg.MessageType != 2 || cfg.RetryCount != 4 || cfg.ValidityPeriod != 300 ||
		cfg.MaxRequestsPerSecond != 7 ||
		cfg.StatusCodeMap["100"] != "successful" {
		t.Fatalf("Candoo config = %+v", cfg)
	}
}

func TestLoadCandooSMSConfigDefaultsToTwentyRequestsPerSecond(t *testing.T) {
	t.Setenv("CANDOO_SMS_MAX_REQUESTS_PER_SECOND", "")
	if got := loadCandooSMSConfig().MaxRequestsPerSecond; got != 20 {
		t.Fatalf("MaxRequestsPerSecond = %d, want 20", got)
	}
}

func TestValidateProductionConfigRejectsInvalidEnabledCandooSettings(t *testing.T) {
	cfg := &ProductionConfig{CandooSMS: CandooSMSConfig{
		Enabled:              true,
		MessageType:          5,
		RetryCount:           11,
		ValidityPeriod:       172801,
		Timeout:              0,
		MaxRequestsPerSecond: 0,
		HTTPMaxAttempts:      0,
	}}
	err := ValidateProductionConfig(cfg)
	if err == nil {
		t.Fatal("invalid Candoo configuration unexpectedly passed validation")
	}
	for _, want := range []string{"CANDOO_SMS_API_KEY", "CANDOO_SMS_MESSAGE_TYPE", "CANDOO_SMS_RETRY_COUNT", "CANDOO_SMS_VALIDITY_PERIOD", "CANDOO_SMS_TIMEOUT", "CANDOO_SMS_MAX_REQUESTS_PER_SECOND", "CANDOO_SMS_HTTP_MAX_ATTEMPTS", "CANDOO_SMS_STATUS_MAP"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("validation error %q does not include %q", err, want)
		}
	}
}

func TestValidateProductionConfigRequiresPayamBalanceMonitorCredentials(t *testing.T) {
	cfg := &ProductionConfig{Scheduler: SchedulerConfig{
		CampaignExecutionEnabled:           true,
		PayamBalanceMonitorEnabled:         true,
		PayamBalanceMonitorThresholdTomans: 100_000_000,
	}}
	err := ValidateProductionConfig(cfg)
	if err == nil {
		t.Fatal("missing Payam balance-monitor credentials unexpectedly passed validation")
	}
	for _, want := range []string{"PAYAM_SMS_ROOT_ACCESS_TOKEN", "PAYAM_SMS_USERNAME", "PAYAM_SMS_PASSWORD"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("validation error %q does not include %q", err, want)
		}
	}
}

func TestValidateProductionConfigRejectsOverflowingPayamBalanceThreshold(t *testing.T) {
	cfg := &ProductionConfig{
		PayamSMS: PayamSMSConfig{RootAccessToken: "root", Username: "user", Password: "password"},
		Scheduler: SchedulerConfig{
			CampaignExecutionEnabled:           true,
			PayamBalanceMonitorEnabled:         true,
			PayamBalanceMonitorThresholdTomans: 922_337_203_685_477_581,
		},
	}
	err := ValidateProductionConfig(cfg)
	if err == nil || !strings.Contains(err.Error(), "PAYAM_BALANCE_MONITOR_THRESHOLD_TOMANS") {
		t.Fatalf("validation error = %v, want threshold range failure", err)
	}
}

func TestValidateProductionConfigRejectsInvalidCandooBalanceMonitorSettings(t *testing.T) {
	cfg := &ProductionConfig{Scheduler: SchedulerConfig{
		CampaignExecutionEnabled:            true,
		CandooBalanceMonitorEnabled:         true,
		CandooBalanceMonitorThresholdTomans: 922_337_203_685_477_581,
	}}
	err := ValidateProductionConfig(cfg)
	if err == nil {
		t.Fatal("invalid Candoo balance-monitor configuration unexpectedly passed validation")
	}
	for _, want := range []string{"CANDOO_SMS_API_KEY", "CANDOO_BALANCE_MONITOR_THRESHOLD_TOMANS"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("validation error %q does not include %q", err, want)
		}
	}
}

func TestValidateProductionConfigRejectsNonpositiveSmartTagDailyLimit(t *testing.T) {
	cfg := &ProductionConfig{SmartTagEvaluation: SmartTagEvaluationConfig{
		Enabled:               true,
		DailyLimitPerCustomer: 0,
	}}
	err := ValidateProductionConfig(cfg)
	if err == nil || !strings.Contains(err.Error(), "SMART_TAG_EVALUATION_DAILY_LIMIT_PER_CUSTOMER") {
		t.Fatalf("validation error = %v, want daily-limit validation failure", err)
	}
}

func TestValidateProductionConfigRejectsIncompleteCampaignReviewAI(t *testing.T) {
	cfg := &ProductionConfig{CampaignReview: CampaignReviewConfig{AI: CampaignReviewAIConfig{Enabled: true}}}

	err := campaignReviewDiagnosticsError(cfg)
	if err == nil {
		t.Fatal("validation error = nil, want campaign review validation failures")
	}
	for _, want := range []string{
		"CAMPAIGN_REVIEW_AI_SYSTEM_PROMPT",
		"CAMPAIGN_REVIEW_OPENAI_MODEL",
		"CAMPAIGN_REVIEW_OPENAI_TIMEOUT",
		"CAMPAIGN_REVIEW_OPENAI_MAX_OUTPUT_TOKENS",
		"CAMPAIGN_REVIEW_AI_MAX_EXPLANATION_CHARS",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("validation error %q does not include %q", err, want)
		}
	}
}

func TestValidateProductionConfigAcceptsConfiguredCampaignReviewAI(t *testing.T) {
	cfg := &ProductionConfig{MockExternal: true, CampaignReview: CampaignReviewConfig{AI: CampaignReviewAIConfig{
		Enabled:             true,
		SystemPrompt:        "Review this campaign.",
		MaxExplanationChars: 500,
		OpenAI: SmartTagOpenAIConfig{
			Model:           "review-model",
			Timeout:         time.Minute,
			MaxOutputTokens: 500,
		},
	}}}

	err := campaignReviewDiagnosticsError(cfg)
	if err != nil && strings.Contains(err.Error(), "CAMPAIGN_REVIEW") {
		t.Fatalf("validation error = %v, want no campaign review failures", err)
	}
}

func TestValidateProductionConfigSkipsDisabledCampaignReviewAI(t *testing.T) {
	err := campaignReviewDiagnosticsError(&ProductionConfig{})
	if err != nil && strings.Contains(err.Error(), "CAMPAIGN_REVIEW") {
		t.Fatalf("validation error = %v, want the disabled stage to skip validation", err)
	}
}

func TestCampaignReviewTransportRequiresExplicitValidValue(t *testing.T) {
	t.Setenv("APP_ENV", "staging")
	cfg := &ProductionConfig{MockExternal: true, CampaignReview: CampaignReviewConfig{AI: CampaignReviewAIConfig{
		Enabled: true, Transport: "smtp", SystemPrompt: "valid prompt", MaxExplanationChars: 100,
		OpenAI: SmartTagOpenAIConfig{Model: "mock", Timeout: time.Minute, MaxOutputTokens: 100},
	}}}
	if got := CampaignReviewDiagnostics(cfg, nil, nil); len(got) == 0 || !strings.Contains(got[0].Message, "CAMPAIGN_REVIEW_AI_TRANSPORT") {
		t.Fatalf("diagnostics = %+v, want invalid transport diagnostic", got)
	}
}

func TestValidateProductionConfigRejectsInvalidCandooStatusCodeMap(t *testing.T) {
	cfg := &ProductionConfig{CandooSMS: CandooSMSConfig{
		Enabled:              true,
		APIKey:               "candoo-key",
		MessageType:          0,
		RetryCount:           0,
		ValidityPeriod:       0,
		Timeout:              time.Second,
		MaxRequestsPerSecond: 1,
		HTTPMaxAttempts:      1,
		StatusCodeMap: map[string]string{
			"not-a-code": "delivered",
			"-1":         "pending",
		},
	}}
	err := ValidateProductionConfig(cfg)
	if err == nil || !strings.Contains(err.Error(), "CANDOO_SMS_STATUS_MAP") {
		t.Fatalf("validation error = %v, want invalid CANDOO_SMS_STATUS_MAP", err)
	}
}

func TestValidateCryptoConfigAllowsDisabledCryptoWithoutProviderCredentials(t *testing.T) {
	if errors := validateCryptoConfig(CryptoConfig{Enabled: false}); len(errors) != 0 {
		t.Fatalf("validateCryptoConfig() errors = %v, want none", errors)
	}
}

func TestValidateCryptoConfigRequiresOxapayKeyWhenCryptoEnabled(t *testing.T) {
	errors := validateCryptoConfig(CryptoConfig{
		Enabled:         true,
		DefaultPlatform: "oxapay",
		Oxapay:          OxapayConfig{BaseURL: "https://api.oxapay.com"},
	})
	if len(errors) != 1 || !strings.Contains(errors[0], "OXA_API_KEY is required") {
		t.Fatalf("validateCryptoConfig() errors = %v, want missing OXA_API_KEY error", errors)
	}
}

func TestValidateExternalShortLinkConfig(t *testing.T) {
	valid := ExternalShortLinkConfig{
		Enabled:             true,
		BaseURL:             "https://links.example.com",
		APIToken:            strings.Repeat("x", 32),
		RequestTimeout:      30 * time.Second,
		MappingSyncInterval: time.Minute,
		ClickSyncInterval:   5 * time.Minute,
		MappingBatchSize:    500,
		MappingParallelism:  4,
		ClickPageSize:       1000,
		MaxClickPagesPerRun: 100,
	}
	if errors := validateExternalShortLinkConfig(valid); len(errors) != 0 {
		t.Fatalf("valid external short-link config errors = %v", errors)
	}

	invalid := valid
	invalid.BaseURL = "http://links.example.com"
	invalid.APIToken = strings.Repeat("x", 31) + "!"
	errors := validateExternalShortLinkConfig(invalid)
	if len(errors) != 2 {
		t.Fatalf("invalid external short-link config errors = %v, want HTTPS and URL-safe token errors", errors)
	}
	if errors := validateExternalShortLinkConfig(ExternalShortLinkConfig{}); len(errors) != 0 {
		t.Fatalf("disabled external short-link config errors = %v", errors)
	}

	invalidOrigin := valid
	invalidOrigin.BaseURL = "https://links.example.com/api?token=leak"
	if errors := validateExternalShortLinkConfig(invalidOrigin); len(errors) != 1 || !strings.Contains(errors[0], "origin URL") {
		t.Fatalf("invalid origin errors = %v, want one origin URL error", errors)
	}
}

func TestAppBetaComposePassesStandardProxyEnvironment(t *testing.T) {
	compose, err := os.ReadFile(filepath.Join("..", "docker-compose.beta.yml"))
	if err != nil {
		t.Fatal(err)
	}
	content := string(compose)
	for _, expected := range []string{
		"HTTP_PROXY: ${HTTP_PROXY:-}",
		"HTTPS_PROXY: ${HTTPS_PROXY:-}",
		"http_proxy: ${http_proxy:-}",
		"https_proxy: ${https_proxy:-}",
		"NO_PROXY:",
		"no_proxy:",
	} {
		if !strings.Contains(content, expected) {
			t.Errorf("docker-compose.beta.yml is missing %q", expected)
		}
	}
	if strings.Contains(content, "HTTPS_PROXY: ''") {
		t.Fatal("docker-compose.beta.yml must not force HTTPS_PROXY empty")
	}
}

func TestNormalizeHTTPProxyEnvironment(t *testing.T) {
	t.Setenv("HTTP_PROXY", " http://proxy.example:8080 ")
	t.Setenv("HTTPS_PROXY", "null")
	t.Setenv("http_proxy", "  ")
	t.Setenv("https_proxy", "NULL")

	if err := normalizeHTTPProxyEnvironment(); err != nil {
		t.Fatal(err)
	}

	if got := os.Getenv("HTTP_PROXY"); got != "http://proxy.example:8080" {
		t.Fatalf("HTTP_PROXY = %q, want trimmed proxy URL", got)
	}
	for _, key := range []string{"HTTPS_PROXY", "http_proxy", "https_proxy"} {
		if value, present := os.LookupEnv(key); present {
			t.Errorf("%s = %q, want unset", key, value)
		}
	}
}

func TestNormalizeHTTPProxyEnvironmentRejectsInvalidValue(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "proxy.example:8080")
	if err := normalizeHTTPProxyEnvironment(); err == nil || !strings.Contains(err.Error(), "HTTPS_PROXY is invalid") {
		t.Fatalf("normalizeHTTPProxyEnvironment() error = %v, want invalid HTTPS_PROXY", err)
	}
}

func TestGetOptionalEnvHTTPProxy(t *testing.T) {
	for _, value := range []string{"", "  ", "null", "NULL"} {
		t.Setenv("TEST_HTTP_PROXY", value)
		if got := getOptionalEnvHTTPProxy("TEST_HTTP_PROXY"); got != nil {
			t.Errorf("getOptionalEnvHTTPProxy(%q) = %q, want nil", value, *got)
		}
	}
	t.Setenv("TEST_HTTP_PROXY", " http://proxy.example:8080 ")
	got := getOptionalEnvHTTPProxy("TEST_HTTP_PROXY")
	if got == nil || *got != "http://proxy.example:8080" {
		t.Fatalf("getOptionalEnvHTTPProxy() = %v, want trimmed proxy URL", got)
	}
}

func TestValidateProductionConfigRejectsInvalidProxies(t *testing.T) {
	t.Run("IR HTTPS proxy", func(t *testing.T) {
		err := ValidateProductionConfig(&ProductionConfig{MockExternal: true, IRHTTPSProxy: "proxy.example:8080"})
		if err == nil || !strings.Contains(err.Error(), "IR_HTTPS_PROXY is invalid") {
			t.Fatalf("ValidateProductionConfig() error = %v, want invalid IR_HTTPS_PROXY", err)
		}
	})

	t.Run("OpenAI HTTP proxy", func(t *testing.T) {
		proxy := "ftp://proxy.example:21"
		cfg := &ProductionConfig{MockExternal: true}
		cfg.SmartTagEvaluation.OpenAI.HTTPProxy = &proxy
		err := ValidateProductionConfig(cfg)
		if err == nil || !strings.Contains(err.Error(), "SMART_TAG_EVALUATION_OPENAI_HTTP_PROXY is invalid") {
			t.Fatalf("ValidateProductionConfig() error = %v, want invalid OpenAI proxy", err)
		}
	})
}

func TestLoadBaleAdminConfigReadsSettings(t *testing.T) {
	t.Setenv("BALE_ADMIN_ENABLED", "true")
	t.Setenv("BALE_ADMIN_FORCE_LIVE", "true")
	t.Setenv("BALE_ADMIN_BOT_TOKEN", "test-bot-token")
	t.Setenv("BALE_ADMIN_CHAT_ID", "@campaign-alerts")
	t.Setenv("BALE_ADMIN_BASE_URL", "https://tapi.bale.ai")
	t.Setenv("BALE_ADMIN_TIMEOUT", "7s")

	cfg := loadBaleAdminConfig()
	if !cfg.Enabled || !cfg.ForceLive || cfg.BotToken != "test-bot-token" || cfg.ChatID != "@campaign-alerts" ||
		cfg.BaseURL != "https://tapi.bale.ai" || cfg.Timeout != 7*time.Second {
		t.Fatalf("loadBaleAdminConfig() = %+v", cfg)
	}
}

func TestLoadBaleAdminConfigDefaults(t *testing.T) {
	t.Setenv("BALE_ADMIN_ENABLED", "")
	t.Setenv("BALE_ADMIN_FORCE_LIVE", "")
	t.Setenv("BALE_ADMIN_BOT_TOKEN", "")
	t.Setenv("BALE_ADMIN_CHAT_ID", "")
	t.Setenv("BALE_ADMIN_BASE_URL", "")
	t.Setenv("BALE_ADMIN_TIMEOUT", "")

	cfg := loadBaleAdminConfig()
	if cfg.Enabled || cfg.ForceLive || cfg.BotToken != "" || cfg.ChatID != "" ||
		cfg.BaseURL != "https://tapi.bale.ai" || cfg.Timeout != 10*time.Second {
		t.Fatalf("loadBaleAdminConfig() defaults = %+v", cfg)
	}
}

func TestValidateBaleAdminConfig(t *testing.T) {
	t.Run("valid live config", func(t *testing.T) {
		errs := validateBaleAdminConfig(BaleAdminConfig{
			Enabled: true, BotToken: "token", ChatID: "@group",
			BaseURL: "https://tapi.bale.ai", Timeout: time.Second,
		}, false)
		if len(errs) != 0 {
			t.Fatalf("validateBaleAdminConfig() errors = %v, want none", errs)
		}
	})

	t.Run("disabled config skips validation", func(t *testing.T) {
		if errs := validateBaleAdminConfig(BaleAdminConfig{}, false); len(errs) != 0 {
			t.Fatalf("validateBaleAdminConfig() errors = %v, want none", errs)
		}
	})

	t.Run("mock config skips live credentials", func(t *testing.T) {
		errs := validateBaleAdminConfig(BaleAdminConfig{
			Enabled: true, BaseURL: "https://tapi.bale.ai", Timeout: time.Second,
		}, true)
		if len(errs) != 0 {
			t.Fatalf("validateBaleAdminConfig() errors = %v, want none", errs)
		}
	})

	t.Run("force live requires credentials in mock", func(t *testing.T) {
		errs := validateBaleAdminConfig(BaleAdminConfig{
			Enabled: true, ForceLive: true, BaseURL: "https://tapi.bale.ai", Timeout: time.Second,
		}, true)
		if len(errs) != 2 {
			t.Fatalf("validateBaleAdminConfig() errors = %v, want 2", errs)
		}
	})

	t.Run("force live with credentials passes in mock", func(t *testing.T) {
		errs := validateBaleAdminConfig(BaleAdminConfig{
			Enabled: true, ForceLive: true, BotToken: "t", ChatID: "@g",
			BaseURL: "https://tapi.bale.ai", Timeout: time.Second,
		}, true)
		if len(errs) != 0 {
			t.Fatalf("validateBaleAdminConfig() errors = %v, want none", errs)
		}
	})

	t.Run("rejects nonpositive timeout and invalid base URL", func(t *testing.T) {
		errs := validateBaleAdminConfig(BaleAdminConfig{
			Enabled: true, BaseURL: "ftp://example.com", Timeout: 0,
		}, true)
		if len(errs) != 2 {
			t.Fatalf("validateBaleAdminConfig() errors = %v, want 2", errs)
		}
	})

	t.Run("requires live credentials", func(t *testing.T) {
		errs := validateBaleAdminConfig(BaleAdminConfig{
			Enabled: true, BaseURL: "https://tapi.bale.ai", Timeout: time.Second,
		}, false)
		if len(errs) != 2 {
			t.Fatalf("validateBaleAdminConfig() errors = %v, want 2", errs)
		}
		for _, err := range errs {
			if !strings.Contains(err, "BALE_ADMIN_BOT_TOKEN") && !strings.Contains(err, "BALE_ADMIN_CHAT_ID") {
				t.Fatalf("validateBaleAdminConfig() error %q, want credential errors", err)
			}
		}
	})
}

func TestValidateProductionConfigRequiresBaleAdminCredentialsForLive(t *testing.T) {
	cfg := &ProductionConfig{MockExternal: false, BaleAdmin: BaleAdminConfig{
		Enabled: true,
		BaseURL: "https://tapi.bale.ai",
		Timeout: time.Second,
	}}
	err := ValidateProductionConfig(cfg)
	if err == nil {
		t.Fatal("live Bale admin without credentials unexpectedly passed validation")
	}
	for _, want := range []string{"BALE_ADMIN_BOT_TOKEN", "BALE_ADMIN_CHAT_ID"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("validation error %q does not include %q", err, want)
		}
	}
}

func TestValidateProductionConfigBaleAdminErrorDoesNotLeakToken(t *testing.T) {
	const secret = "super-secret-bot-token"
	cfg := &ProductionConfig{MockExternal: true, BaleAdmin: BaleAdminConfig{
		Enabled:  true,
		BaseURL:  "https://tapi.bale.ai",
		Timeout:  0,
		BotToken: secret,
	}}
	err := ValidateProductionConfig(cfg)
	if err == nil {
		t.Fatal("invalid Bale admin configuration unexpectedly passed validation")
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("validation error %q leaks the bot token", err)
	}
}

func TestBaleAdminBotTokenIsExcludedFromConfigJSON(t *testing.T) {
	const secret = "super-secret-bot-token"
	cfg := &ProductionConfig{BaleAdmin: BaleAdminConfig{
		Enabled:  true,
		BotToken: secret,
		ChatID:   "@group",
		BaseURL:  "https://tapi.bale.ai",
		Timeout:  time.Second,
	}}
	encoded, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal config: %v", err)
	}
	if strings.Contains(string(encoded), secret) {
		t.Fatalf("config JSON leaks the bot token: %s", encoded)
	}
}

func TestPersiaFavaConfigurationRequiresHTTPSAndCredentials(t *testing.T) {
	cfg := &ProductionConfig{PersiaFavaSMS: PersiaFavaSMSConfig{Enabled: true, BaseURL: "http://provider.example"}}
	err := ValidateProductionConfig(cfg)
	if err == nil || !strings.Contains(err.Error(), "PERSIAFAVA_SMS_API_KEY") || !strings.Contains(err.Error(), "PERSIAFAVA_SMS_BASE_URL") {
		t.Fatalf("unexpected validation: %v", err)
	}
}
