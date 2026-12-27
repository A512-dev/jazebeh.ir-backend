// Package config provides configuration management and environment variable handling for the application
package config

import (
	"bufio"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/utils"
	"github.com/google/uuid"
)

// ProductionConfig holds all configuration for production environment
type ProductionConfig struct {
	MockExternal       bool                     `json:"-"`
	Database           DatabaseConfig           `json:"database"`
	Server             ServerConfig             `json:"server"`
	Security           SecurityConfig           `json:"security"`
	JWT                JWTConfig                `json:"jwt"`
	Sentry             SentryConfig             `json:"sentry"`
	SMS                SMSConfig                `json:"sms"`
	Email              EmailConfig              `json:"email"`
	Logging            LoggingConfig            `json:"logging"`
	Metrics            MetricsConfig            `json:"metrics"`
	Cache              CacheConfig              `json:"cache"`
	Deployment         DeploymentConfig         `json:"deployment"`
	Atipay             AtipayConfig             `json:"atipay"`
	Admin              AdminConfig              `json:"admin"`
	System             SystemConfig             `json:"system"`
	PayamSMS           PayamSMSConfig           `json:"payam_sms"`
	CandooSMS          CandooSMSConfig          `json:"candoo_sms"`
	PersiaFavaSMS      PersiaFavaSMSConfig      `json:"persiafava_sms"`
	Bale               BaleConfig               `json:"bale"`
	BaleAdmin          BaleAdminConfig          `json:"bale_admin"`
	Rubika             RubikaConfig             `json:"rubika"`
	Splus              SplusConfig              `json:"splus"`
	Bot                BotConfig                `json:"bot"`
	Scheduler          SchedulerConfig          `json:"scheduler"`
	ExternalShortLink  ExternalShortLinkConfig  `json:"external_short_link"`
	Crypto             CryptoConfig             `json:"crypto"`
	Message            MessageConfig            `json:"message"`
	SmartTagEvaluation SmartTagEvaluationConfig `json:"smart_tag_evaluation"`
	CampaignReview     CampaignReviewConfig     `json:"campaign_review"`
	IRHTTPSProxy       string                   `json:"ir_https_proxy"`
}

type DatabaseConfig struct {
	Host            string        `json:"host"`
	Port            int           `json:"port"`
	Name            string        `json:"name"`
	User            string        `json:"user"`
	Password        string        `json:"password"`
	SSLMode         string        `json:"ssl_mode"`
	MaxOpenConns    int           `json:"max_open_conns"`
	MaxIdleConns    int           `json:"max_idle_conns"`
	ConnMaxLifetime time.Duration `json:"conn_max_lifetime"`
	ConnMaxIdleTime time.Duration `json:"conn_max_idle_time"`
	SlowQueryLog    bool          `json:"slow_query_log"`
	SlowQueryTime   time.Duration `json:"slow_query_time"`
}

type ServerConfig struct {
	Host            string        `json:"host"`
	Port            int           `json:"port"`
	ReadTimeout     time.Duration `json:"read_timeout"`
	WriteTimeout    time.Duration `json:"write_timeout"`
	IdleTimeout     time.Duration `json:"idle_timeout"`
	ShutdownTimeout time.Duration `json:"shutdown_timeout"`
	BodyLimit       int           `json:"body_limit"`
	EnablePprof     bool          `json:"enable_pprof"`
	EnableMetrics   bool          `json:"enable_metrics"`
	TrustedProxies  []string      `json:"trusted_proxies"`
	ProxyHeader     string        `json:"proxy_header"`
}

type SecurityConfig struct {
	// TLS/HTTPS
	TLSEnabled    bool   `json:"tls_enabled"`
	TLSCertFile   string `json:"tls_cert_file"`
	TLSKeyFile    string `json:"tls_key_file"`
	TLSMinVersion string `json:"tls_min_version"`

	// CORS
	AllowedOrigins []string `json:"allowed_origins"`

	// API Security
	RequireAPIKey  bool     `json:"require_api_key"`
	APIKeyHeader   string   `json:"api_key_header"`
	AllowedAPIKeys []string `json:"allowed_api_keys"`
	IPWhitelist    []string `json:"ip_whitelist"`
	IPBlacklist    []string `json:"ip_blacklist"`

	// Password & Auth
	PasswordMinLength     int  `json:"password_min_length"`
	PasswordRequireUpper  bool `json:"password_require_upper"`
	PasswordRequireLower  bool `json:"password_require_lower"`
	PasswordRequireNum    bool `json:"password_require_number"`
	PasswordRequireSymbol bool `json:"password_require_symbol"`
	BcryptCost            int  `json:"bcrypt_cost"`

	// Session Security
	SessionTimeout         time.Duration `json:"session_timeout"`
	SessionCleanupInterval time.Duration `json:"session_cleanup_interval"`
}

type JWTConfig struct {
	SecretKey       string        `json:"secret_key"`
	PrivateKey      string        `json:"private_key"`  // RSA private key in PEM format
	PublicKey       string        `json:"public_key"`   // RSA public key in PEM format
	UseRSAKeys      bool          `json:"use_rsa_keys"` // Whether to use RSA keys instead of secret key
	AccessTokenTTL  time.Duration `json:"access_token_ttl"`
	RefreshTokenTTL time.Duration `json:"refresh_token_ttl"`
	Issuer          string        `json:"issuer"`
	Audience        string        `json:"audience"`
	Algorithm       string        `json:"algorithm"`
}

type SentryConfig struct {
	DSN         string        `json:"dsn"`
	Environment string        `json:"environment"`
	Release     string        `json:"release"`
	ServerName  string        `json:"server_name"`
	Timeout     time.Duration `json:"timeout"`
	Capture4xx  bool          `json:"capture_4xx"`
	Capture5xx  bool          `json:"capture_5xx"`
}

type SMSConfig struct {
	ProviderDomain string        `json:"provider_domain"`
	APIKey         string        `json:"api_key"`
	SourceNumber   string        `json:"source_number"`
	RetryCount     int           `json:"retry_count"`
	ValidityPeriod int           `json:"validity_period"`
	Timeout        time.Duration `json:"timeout"`
}

type EmailConfig struct {
	Host          string        `json:"host"`
	Port          int           `json:"port"`
	Username      string        `json:"username"`
	Password      string        `json:"password"`
	FromEmail     string        `json:"from_email"`
	FromName      string        `json:"from_name"`
	UseTLS        bool          `json:"use_tls"`
	UseSTARTTLS   bool          `json:"use_starttls"`
	RateLimit     int           `json:"rate_limit"` // Emails per minute
	RetryAttempts int           `json:"retry_attempts"`
	Timeout       time.Duration `json:"timeout"`
}

type LoggingConfig struct {
	Level            string `json:"level"`  // debug, info, warn, error
	Format           string `json:"format"` // json, text
	Output           string `json:"output"` // stdout, file, both
	FilePath         string `json:"file_path"`
	MaxSize          int    `json:"max_size"` // MB
	MaxBackups       int    `json:"max_backups"`
	MaxAge           int    `json:"max_age"` // days
	Compress         bool   `json:"compress"`
	EnableCaller     bool   `json:"enable_caller"`
	EnableStacktrace bool   `json:"enable_stacktrace"`

	// Access Logs
	EnableAccessLog bool   `json:"enable_access_log"`
	AccessLogPath   string `json:"access_log_path"`
	AccessLogFormat string `json:"access_log_format"`

	// Audit Logs
	EnableAuditLog bool   `json:"enable_audit_log"`
	AuditLogPath   string `json:"audit_log_path"`

	// Security Logs
	EnableSecurityLog bool   `json:"enable_security_log"`
	SecurityLogPath   string `json:"security_log_path"`
}

type MetricsConfig struct {
	Enabled     bool   `json:"enabled"`
	Port        int    `json:"port"`
	Path        string `json:"path"`
	EnablePprof bool   `json:"enable_pprof"`
	PprofPort   int    `json:"pprof_port"`

	// Prometheus
	EnablePrometheus bool   `json:"enable_prometheus"`
	PrometheusPath   string `json:"prometheus_path"`

	// Custom Metrics
	CollectDBMetrics    bool `json:"collect_db_metrics"`
	CollectCacheMetrics bool `json:"collect_cache_metrics"`
	CollectAppMetrics   bool `json:"collect_app_metrics"`
}

type CacheConfig struct {
	Enabled         bool          `json:"enabled"`
	Provider        string        `json:"provider"` // redis, memory
	RedisURL        string        `json:"redis_url"`
	RedisDB         int           `json:"redis_db"`
	RedisPrefix     string        `json:"redis_prefix"`
	DefaultTTL      time.Duration `json:"default_ttl"`
	MaxMemory       int           `json:"max_memory"` // MB
	CleanupInterval time.Duration `json:"cleanup_interval"`
}

type DeploymentConfig struct {
	// Domain Configuration
	Domain             string   `json:"domain"`
	APIDomain          string   `json:"api_domain"`
	MonitoringDomain   string   `json:"monitoring_domain"`
	SentryUIDomain     string   `json:"sentry_ui_domain"`
	SentryURLPrefix    string   `json:"sentry_url_prefix"`
	SentryAllowedHosts []string `json:"sentry_allowed_hosts"`

	// SSL/TLS Configuration
	CertbotEmail string `json:"certbot_email"`

	// Monitoring Configuration
	GrafanaAdminPassword string `json:"grafana_admin_password"`

	// Additional Security
	RedisPassword string `json:"redis_password"`

	// Backup Configuration
	BackupS3Bucket    string `json:"backup_s3_bucket"`
	BackupS3AccessKey string `json:"backup_s3_access_key"`
	BackupS3SecretKey string `json:"backup_s3_secret_key"`

	// Build Information
	Environment string `json:"environment"`
	Version     string `json:"version"`
	CommitHash  string `json:"commit_hash"`
	BuildTime   string `json:"build_time"`
}

type AtipayConfig struct {
	Mock     bool   `json:"-"`
	APIKey   string `json:"api_key"`
	Terminal string `json:"terminal"`
}

type AdminConfig struct {
	Mobiles               []string          `json:"admin_mobile"`
	DepositReviewers      []string          `json:"admin_deposit_reviewer"`
	TwoFAMobiles          map[string]string `json:"admin_2fa_mobiles"`
	OTPBypassMobiles      []string          `json:"admin_otp_bypass_mobiles"`
	LoginOTPForwardMobile string            `json:"admin_login_otp_forward_mobile"`
}

func (c AdminConfig) ActiveMobiles() []string {
	return normalizeMobileList(c.Mobiles)
}

func (c AdminConfig) ActiveDepositReviewers() []string {
	return normalizeMobileList(c.DepositReviewers)
}

func (c AdminConfig) TwoFAMobile(username string) string {
	trimmedUsername := strings.TrimSpace(username)
	if trimmedUsername == "" || len(c.TwoFAMobiles) == 0 {
		return ""
	}
	return strings.TrimSpace(c.TwoFAMobiles[trimmedUsername])
}

func (c AdminConfig) ActiveOTPBypassMobiles() []string {
	return normalizeMobileList(c.OTPBypassMobiles)
}

func (c AdminConfig) ActiveLoginOTPForwardMobile() string {
	return strings.TrimSpace(c.LoginOTPForwardMobile)
}

func (c AdminConfig) AllowsOTPBypass(mobile string) bool {
	trimmed := strings.TrimSpace(mobile)
	if trimmed == "" {
		return false
	}
	for _, allowedMobile := range c.ActiveOTPBypassMobiles() {
		if allowedMobile == trimmed {
			return true
		}
	}
	return false
}

func (c AdminConfig) HasMobile(mobile string) bool {
	trimmed := strings.TrimSpace(mobile)
	if trimmed == "" {
		return false
	}
	for _, adminMobile := range c.ActiveMobiles() {
		if adminMobile == trimmed {
			return true
		}
	}
	return false
}

func normalizeMobileList(mobiles []string) []string {
	if len(mobiles) == 0 {
		return nil
	}
	result := make([]string, 0, len(mobiles))
	seen := make(map[string]struct{}, len(mobiles))
	for _, mobile := range mobiles {
		trimmed := strings.TrimSpace(mobile)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		result = append(result, trimmed)
	}
	return result
}

type BotConfig struct {
	Username                   string        `json:"username"`
	Password                   string        `json:"password"`
	APIDomain                  string        `json:"api_domain"`
	ShortLinkAllocationTimeout time.Duration `json:"short_link_allocation_timeout"`
}

type CryptoConfig struct {
	Enabled         bool         `json:"enabled"`
	DefaultPlatform string       `json:"default_platform"`
	SupportedCoins  []string     `json:"supported_coins"`
	Oxapay          OxapayConfig `json:"oxapay"`
}

type OxapayConfig struct {
	BaseURL string        `json:"base_url"`
	APIKey  string        `json:"api_key"`
	Timeout time.Duration `json:"timeout"`
}

// SystemConfig holds system/tax actors and wallets UUIDs configured by admin
type SystemConfig struct {
	SystemUserUUID    string `json:"system_user_uuid"`
	TaxUserUUID       string `json:"tax_user_uuid"`
	SystemUserMobile  string `json:"system_user_mobile"`
	TaxUserMobile     string `json:"tax_user_mobile"`
	SystemUserEmail   string `json:"system_user_email"`
	TaxUserEmail      string `json:"tax_user_email"`
	SystemWalletUUID  string `json:"system_wallet_uuid"`
	TaxWalletUUID     string `json:"tax_wallet_uuid"`
	SystemShebaNumber string `json:"system_sheba_number"`
}

// PayamSMSConfig holds credentials and endpoints for PayamSMS OAuth
type PayamSMSConfig struct {
	TokenURL        string `json:"token_url"`
	BalanceURL      string `json:"balance_url"`
	SystemName      string `json:"system_name"`
	Username        string `json:"username"`
	Password        string `json:"password"`
	Scope           string `json:"scope"`
	GrantType       string `json:"grant_type"`
	RootAccessToken string `json:"root_access_token"`
}

type PersiaFavaSMSConfig struct {
	Enabled              bool          `json:"enabled"`
	BaseURL              string        `json:"base_url"`
	APIKey               string        `json:"-"`
	Timeout              time.Duration `json:"timeout"`
	MaxRequestsPerSecond int           `json:"max_requests_per_second"`
	HTTPMaxAttempts      int           `json:"http_max_attempts"`
}

func loadPersiaFavaSMSConfig() PersiaFavaSMSConfig {
	return PersiaFavaSMSConfig{
		Enabled:              getEnvBool("PERSIAFAVA_SMS_ENABLED", false),
		BaseURL:              getEnvString("PERSIAFAVA_SMS_BASE_URL", "https://sms.persiafava.com/webservice/rest/"),
		APIKey:               getEnvString("PERSIAFAVA_SMS_API_KEY", ""),
		Timeout:              getEnvDuration("PERSIAFAVA_SMS_TIMEOUT", 30*time.Second),
		MaxRequestsPerSecond: getEnvInt("PERSIAFAVA_SMS_MAX_REQUESTS_PER_SECOND", 20),
		HTTPMaxAttempts:      getEnvInt("PERSIAFAVA_SMS_HTTP_MAX_ATTEMPTS", 3),
	}
}

// CandooSMSConfig holds the campaign-scheduler settings for Candoo. It is
// separate from SMSConfig because a sender line chooses its campaign provider
// while OTP/notification routing remains globally configured.
type CandooSMSConfig struct {
	Enabled              bool          `json:"enabled"`
	BaseURL              string        `json:"base_url"`
	APIKey               string        `json:"api_key"`
	MessageType          int           `json:"message_type"`
	RetryCount           int           `json:"retry_count"`
	ValidityPeriod       int           `json:"validity_period"`
	Timeout              time.Duration `json:"timeout"`
	MaxRequestsPerSecond int           `json:"max_requests_per_second"`
	HTTPMaxAttempts      int           `json:"http_max_attempts"`
	// StatusCodeMap maps Candoo's integer delivery states to the internal SMS
	// model. The vendor's status-code definitions must be supplied by the
	// deployment, for example: "-1:pending,100:successful,200:unsuccessful".
	StatusCodeMap map[string]string `json:"status_code_map"`
}

func loadCandooSMSConfig() CandooSMSConfig {
	return CandooSMSConfig{
		Enabled:        getEnvBool("CANDOO_SMS_ENABLED", false),
		BaseURL:        getEnvString("CANDOO_SMS_BASE_URL", "https://api.candoosms.com"),
		APIKey:         getEnvString("CANDOO_SMS_API_KEY", ""),
		MessageType:    getEnvInt("CANDOO_SMS_MESSAGE_TYPE", 0),
		RetryCount:     getEnvInt("CANDOO_SMS_RETRY_COUNT", 0),
		ValidityPeriod: getEnvInt("CANDOO_SMS_VALIDITY_PERIOD", 0),
		Timeout:        getEnvDuration("CANDOO_SMS_TIMEOUT", 30*time.Second),
		// 20 requests/second spaces requests by 50ms in the shared limiter.
		MaxRequestsPerSecond: getEnvInt("CANDOO_SMS_MAX_REQUESTS_PER_SECOND", 20),
		HTTPMaxAttempts:      getEnvInt("CANDOO_SMS_HTTP_MAX_ATTEMPTS", 3),
		StatusCodeMap:        getEnvStringMap("CANDOO_SMS_STATUS_MAP", map[string]string{}),
	}
}

// BaleConfig holds credentials for Bale Safir messaging API.
type BaleConfig struct {
	APIAccessKey string `json:"api_access_key"`
	Provider     string `json:"provider"`
	LegacyDomain string `json:"legacy_domain"`
	NajvaDomain  string `json:"najva_domain"`
}

// BaleAdminConfig configures best-effort admin notifications to a Bale group.
// It is separate from BaleConfig, which configures campaign messaging through
// Safir/Najva. BotToken is excluded from JSON so configuration dumps cannot
// expose the bot credential. ForceLive is a development/staging-only override
// that makes this notifier send real messages while the rest of the app runs
// in mock mode; it must never be set in production.
type BaleAdminConfig struct {
	Enabled   bool          `json:"enabled"`
	ForceLive bool          `json:"force_live"`
	BotToken  string        `json:"-"`
	ChatID    string        `json:"chat_id"`
	BaseURL   string        `json:"base_url"`
	Timeout   time.Duration `json:"timeout"`
}

func loadBaleAdminConfig() BaleAdminConfig {
	return BaleAdminConfig{
		Enabled:   getEnvBool("BALE_ADMIN_ENABLED", false),
		ForceLive: getEnvBool("BALE_ADMIN_FORCE_LIVE", false),
		BotToken:  getEnvString("BALE_ADMIN_BOT_TOKEN", ""),
		ChatID:    getEnvString("BALE_ADMIN_CHAT_ID", ""),
		BaseURL:   getEnvString("BALE_ADMIN_BASE_URL", "https://tapi.bale.ai"),
		Timeout:   getEnvDuration("BALE_ADMIN_TIMEOUT", 10*time.Second),
	}
}

// RubikaConfig holds credentials for Rubika messaging API.
type RubikaConfig struct {
	Token     string `json:"token"`
	ServiceID string `json:"service_id"`
	BaseURL   string `json:"base_url"`
}

// SplusConfig holds credentials for Splus business messaging API.
type SplusConfig struct {
	BaseURL string `json:"base_url"`
}

type SchedulerConfig struct {
	CampaignAudienceReportSchedulerEnabled             bool          `json:"campaign_audience_report_scheduler_enabled"`
	CampaignAudienceReportSchedulerInterval            time.Duration `json:"campaign_audience_report_scheduler_interval"`
	CampaignAudienceReportJobTimeout                   time.Duration `json:"campaign_audience_report_job_timeout"`
	CampaignAudienceReportLeaseDuration                time.Duration `json:"campaign_audience_report_lease_duration"`
	CampaignAudienceReportStorageRoot                  string        `json:"campaign_audience_report_storage_root"`
	TransactionInvoicePDFStorageRoot                   string        `json:"transaction_invoice_pdf_storage_root"`
	CampaignAudienceReportMaxRows                      int64         `json:"campaign_audience_report_max_rows"`
	CampaignAudienceReportMaxOutputBytes               int64         `json:"campaign_audience_report_max_output_bytes"`
	CampaignAudienceReportMaxJobsPerCustomer           int64         `json:"campaign_audience_report_max_jobs_per_customer"`
	CampaignAudienceReportMaxParallelRuns              int           `json:"campaign_audience_report_max_parallel_runs"`
	CampaignExecutionEnabled                           bool          `json:"campaign_execution_enabled"`
	CampaignExecutionInterval                          time.Duration `json:"campaign_execution_interval"`
	CampaignExecutionMaxParallelRuns                   int           `json:"campaign_execution_max_parallel_runs"`
	SMSCampaignBatchSendConcurrency                    int           `json:"sms_campaign_batch_send_concurrency"`
	BaleCampaignBatchSendConcurrency                   int           `json:"bale_campaign_batch_send_concurrency"`
	RubikaCampaignBatchSendConcurrency                 int           `json:"rubika_campaign_batch_send_concurrency"`
	SplusCampaignBatchSendConcurrency                  int           `json:"splus_campaign_batch_send_concurrency"`
	MessageSendDelay                                   time.Duration `json:"message_send_delay"`
	MessageSendMockEnabled                             bool          `json:"message_send_mock_enabled"`
	SmartTargetingCapacitySchedulerEnabled             bool          `json:"smart_targeting_capacity_scheduler_enabled"`
	SmartTargetingTestSamplingSchedulerEnabled         bool          `json:"smart_targeting_test_sampling_scheduler_enabled"`
	SmartTargetingTestSamplingMaxParallelRuns          int           `json:"smart_targeting_test_sampling_max_parallel_runs"`
	SmartTargetingExecutionCalculationSchedulerEnabled bool          `json:"smart_targeting_execution_calculation_scheduler_enabled"`
	SmartTargetingExecutionCalculationMaxParallelRuns  int           `json:"smart_targeting_execution_calculation_max_parallel_runs"`
	TagTestPerformanceSchedulerEnabled                 bool          `json:"tag_test_performance_scheduler_enabled"`
	TagTestPerformanceSchedulerInterval                time.Duration `json:"tag_test_performance_scheduler_interval"`
	TagTestPerformanceSchedulerBatchSize               int           `json:"tag_test_performance_scheduler_batch_size"`
	BundleActionFileSchedulerEnabled                   bool          `json:"bundle_action_file_scheduler_enabled"`
	BundleActionFileSchedulerInterval                  time.Duration `json:"bundle_action_file_scheduler_interval"`
	BundleActionFileSchedulerMaxParallelRuns           int           `json:"bundle_action_file_scheduler_max_parallel_runs"`
	BundleActionFileSchedulerJobTimeout                time.Duration `json:"bundle_action_file_scheduler_job_timeout"`
	BundleActionFileSchedulerLeaseDuration             time.Duration `json:"bundle_action_file_scheduler_lease_duration"`
	CampaignRefundReconciliationSchedulerEnabled       bool          `json:"campaign_refund_reconciliation_scheduler_enabled"`
	CampaignRefundReconciliationPollInterval           time.Duration `json:"campaign_refund_reconciliation_poll_interval"`
	CampaignRefundReconciliationEligibilityDelay       time.Duration `json:"campaign_refund_reconciliation_eligibility_delay"`
	CampaignRefundReconciliationJobTimeout             time.Duration `json:"campaign_refund_reconciliation_job_timeout"`
	CampaignRefundReconciliationLeaseDuration          time.Duration `json:"campaign_refund_reconciliation_lease_duration"`
	CampaignRefundReconciliationDiscoveryBatchSize     int           `json:"campaign_refund_reconciliation_discovery_batch_size"`
	CampaignRefundReconciliationMaxParallelRuns        int           `json:"campaign_refund_reconciliation_max_parallel_runs"`
	CampaignRefundReconciliationMaxAttempts            int           `json:"campaign_refund_reconciliation_max_attempts"`
	CampaignRefundReconciliationRetryBase              time.Duration `json:"campaign_refund_reconciliation_retry_base"`
	CampaignRefundReconciliationRetryMax               time.Duration `json:"campaign_refund_reconciliation_retry_max"`
	ClickRateSchedulerEnabled                          bool          `json:"click_rate_scheduler_enabled"`
	ClickRateSchedulerInterval                         time.Duration `json:"click_rate_scheduler_interval"`
	ClickRateSchedulerBatchSize                        int           `json:"click_rate_scheduler_batch_size"`
	ClickRateSchedulerMaxBatchesPerRun                 int           `json:"click_rate_scheduler_max_batches_per_run"`
	ClickRateSchedulerJobTimeout                       time.Duration `json:"click_rate_scheduler_job_timeout"`
	CampaignDeliveryRateMonitorEnabled                 bool          `json:"campaign_delivery_rate_monitor_enabled"`
	CampaignDeliveryRateMonitorSchedule                string        `json:"campaign_delivery_rate_monitor_schedule"`
	CampaignClickIntegrityMonitorEnabled               bool          `json:"campaign_click_integrity_monitor_enabled"`
	CampaignClickIntegrityMonitorSchedule              string        `json:"campaign_click_integrity_monitor_schedule"`
	CampaignMonitorLookbackDays                        int           `json:"campaign_monitor_lookback_days"`
	CampaignDeliveryRateThreshold                      float64       `json:"campaign_delivery_rate_threshold"`
	CampaignMonitorNotificationMaxAttempts             int           `json:"campaign_monitor_notification_max_attempts"`
	CampaignMonitorNotificationRetryDelay              time.Duration `json:"campaign_monitor_notification_retry_delay"`
	CampaignMonitorJobTimeout                          time.Duration `json:"campaign_monitor_job_timeout"`
	PayamBalanceMonitorEnabled                         bool          `json:"payam_balance_monitor_enabled"`
	PayamBalanceMonitorInterval                        time.Duration `json:"payam_balance_monitor_interval"`
	PayamBalanceMonitorThresholdTomans                 int64         `json:"payam_balance_monitor_threshold_tomans"`
	PayamBalanceMonitorMaxAlertInterval                time.Duration `json:"payam_balance_monitor_max_alert_interval"`
	PersiaFavaBalanceMonitorEnabled                    bool          `json:"persiafava_balance_monitor_enabled"`
	PersiaFavaBalanceMonitorInterval                   time.Duration `json:"persiafava_balance_monitor_interval"`
	PersiaFavaBalanceMonitorThresholdTomans            int64         `json:"persiafava_balance_monitor_threshold_tomans"`
	PersiaFavaBalanceMonitorMaxAlertInterval           time.Duration `json:"persiafava_balance_monitor_max_alert_interval"`
	CandooBalanceMonitorEnabled                        bool          `json:"candoo_balance_monitor_enabled"`
	CandooBalanceMonitorInterval                       time.Duration `json:"candoo_balance_monitor_interval"`
	CandooBalanceMonitorThresholdTomans                int64         `json:"candoo_balance_monitor_threshold_tomans"`
	CandooBalanceMonitorMaxAlertInterval               time.Duration `json:"candoo_balance_monitor_max_alert_interval"`
}

// ExternalShortLinkConfig controls outbound mapping publication and inbound click synchronization.
type ExternalShortLinkConfig struct {
	Mock                bool          `json:"-"`
	Enabled             bool          `json:"enabled"`
	BaseURL             string        `json:"base_url"`
	APIToken            string        `json:"api_token"`
	ClientCertFile      string        `json:"client_cert_file"`
	ClientKeyFile       string        `json:"client_key_file"`
	CAFile              string        `json:"ca_file"`
	AllowInsecureHTTP   bool          `json:"allow_insecure_http"`
	RequestTimeout      time.Duration `json:"request_timeout"`
	MappingSyncInterval time.Duration `json:"mapping_sync_interval"`
	ClickSyncInterval   time.Duration `json:"click_sync_interval"`
	MappingBatchSize    int           `json:"mapping_batch_size"`
	MappingParallelism  int           `json:"mapping_parallelism"`
	ClickPageSize       int           `json:"click_page_size"`
	MaxClickPagesPerRun int           `json:"max_click_pages_per_run"`
}

func loadSchedulerConfig() SchedulerConfig {
	capacitySchedulerEnabled := getEnvBool("SMART_TARGETING_CAPACITY_SCHEDULER_ENABLED", false)
	return SchedulerConfig{
		CampaignAudienceReportSchedulerEnabled:  getEnvBool("CAMPAIGN_AUDIENCE_REPORT_SCHEDULER_ENABLED", true),
		CampaignAudienceReportSchedulerInterval: getEnvDuration("CAMPAIGN_AUDIENCE_REPORT_SCHEDULER_INTERVAL", time.Minute),
		CampaignAudienceReportJobTimeout:        getEnvDuration("CAMPAIGN_AUDIENCE_REPORT_JOB_TIMEOUT", 6*time.Hour),
		CampaignAudienceReportLeaseDuration:     getEnvDuration("CAMPAIGN_AUDIENCE_REPORT_LEASE_DURATION", 6*time.Hour+15*time.Minute),
		CampaignAudienceReportStorageRoot: getEnvString(
			"CAMPAIGN_AUDIENCE_REPORT_STORAGE_ROOT",
			"data/exports/campaign-audience-reports",
		),
		TransactionInvoicePDFStorageRoot: getEnvString(
			"TRANSACTION_INVOICE_PDF_STORAGE_ROOT",
			"data/transaction-invoice-pdfs",
		),
		CampaignAudienceReportMaxRows:            int64(getEnvInt("CAMPAIGN_AUDIENCE_REPORT_MAX_ROWS", 10_000_000)),
		CampaignAudienceReportMaxOutputBytes:     int64(getEnvInt("CAMPAIGN_AUDIENCE_REPORT_MAX_OUTPUT_BYTES", 5<<30)),
		CampaignAudienceReportMaxJobsPerCustomer: int64(getEnvInt("CAMPAIGN_AUDIENCE_REPORT_MAX_JOBS_PER_CUSTOMER", 100)),
		CampaignAudienceReportMaxParallelRuns:    getEnvInt("CAMPAIGN_AUDIENCE_REPORT_MAX_PARALLEL_RUNS", 2),
		CampaignExecutionEnabled:                 getEnvBool("CAMPAIGN_EXECUTION_ENABLED", true),
		CampaignExecutionInterval:                getEnvDuration("CAMPAIGN_EXECUTION_INTERVAL", 1*time.Minute),
		// All platform schedulers share this cap. Bulk audience selections take
		// row/advisory locks, so an unbounded goroutine per ready Bundle causes
		// lock waits and defeats the database connection-pool limit.
		CampaignExecutionMaxParallelRuns:       getEnvInt("CAMPAIGN_EXECUTION_MAX_PARALLEL_RUNS", 2),
		SMSCampaignBatchSendConcurrency:        getEnvInt("SMS_CAMPAIGN_BATCH_SEND_CONCURRENCY", 5),
		BaleCampaignBatchSendConcurrency:       getEnvInt("BALE_CAMPAIGN_BATCH_SEND_CONCURRENCY", 1),
		RubikaCampaignBatchSendConcurrency:     getEnvInt("RUBIKA_CAMPAIGN_BATCH_SEND_CONCURRENCY", 1),
		SplusCampaignBatchSendConcurrency:      getEnvInt("SPLUS_CAMPAIGN_BATCH_SEND_CONCURRENCY", 1),
		MessageSendDelay:                       getEnvDuration("CAMPAIGN_MESSAGE_SEND_DELAY", 23*time.Millisecond),
		MessageSendMockEnabled:                 getEnvBool("CAMPAIGN_MESSAGE_SEND_MOCK_ENABLED", false),
		SmartTargetingCapacitySchedulerEnabled: capacitySchedulerEnabled,
		// Fall back to the former shared switch for a backward-compatible rollout.
		// An explicit sampling value always wins, so either worker can be enabled alone.
		SmartTargetingTestSamplingSchedulerEnabled: getEnvBool("SMART_TARGETING_TEST_SAMPLING_SCHEDULER_ENABLED", capacitySchedulerEnabled),
		// Sampling can be expensive, so retain the original single-worker behavior
		// unless an operator deliberately provisions more database capacity.
		SmartTargetingTestSamplingMaxParallelRuns: getEnvInt("SMART_TARGETING_TEST_SAMPLING_MAX_PARALLEL_RUNS", 1),
		SmartTargetingExecutionCalculationSchedulerEnabled: getEnvBool(
			"SMART_TARGETING_EXECUTION_CALCULATION_SCHEDULER_ENABLED",
			capacitySchedulerEnabled,
		),
		SmartTargetingExecutionCalculationMaxParallelRuns: getEnvInt("SMART_TARGETING_EXECUTION_CALCULATION_MAX_PARALLEL_RUNS", 1),
		TagTestPerformanceSchedulerEnabled:                getEnvBool("TAG_TEST_PERFORMANCE_SCHEDULER_ENABLED", false),
		TagTestPerformanceSchedulerInterval:               getEnvDuration("TAG_TEST_PERFORMANCE_SCHEDULER_INTERVAL", time.Minute),
		TagTestPerformanceSchedulerBatchSize:              getEnvInt("TAG_TEST_PERFORMANCE_SCHEDULER_BATCH_SIZE", 25),
		BundleActionFileSchedulerEnabled:                  getEnvBool("BUNDLE_ACTION_FILE_SCHEDULER_ENABLED", false),
		BundleActionFileSchedulerInterval:                 getEnvDuration("BUNDLE_ACTION_FILE_SCHEDULER_INTERVAL", time.Minute),
		BundleActionFileSchedulerMaxParallelRuns:          getEnvInt("BUNDLE_ACTION_FILE_SCHEDULER_MAX_PARALLEL_RUNS", 2),
		BundleActionFileSchedulerJobTimeout:               getEnvDuration("BUNDLE_ACTION_FILE_SCHEDULER_JOB_TIMEOUT", 30*time.Minute),
		BundleActionFileSchedulerLeaseDuration:            getEnvDuration("BUNDLE_ACTION_FILE_SCHEDULER_LEASE_DURATION", 35*time.Minute),
		CampaignRefundReconciliationSchedulerEnabled:      getEnvBool("CAMPAIGN_REFUND_RECONCILIATION_SCHEDULER_ENABLED", false),
		CampaignRefundReconciliationPollInterval:          getEnvDuration("CAMPAIGN_REFUND_RECONCILIATION_POLL_INTERVAL", time.Minute),
		// Keep this beyond the latest scheduled provider status poll (88 hours for
		// non-Candoo SMS) before financial reconciliation can act on a zero-delivery
		// result.
		CampaignRefundReconciliationEligibilityDelay:   getEnvDuration("CAMPAIGN_REFUND_RECONCILIATION_ELIGIBILITY_DELAY", 96*time.Hour),
		CampaignRefundReconciliationJobTimeout:         getEnvDuration("CAMPAIGN_REFUND_RECONCILIATION_JOB_TIMEOUT", 30*time.Second),
		CampaignRefundReconciliationLeaseDuration:      getEnvDuration("CAMPAIGN_REFUND_RECONCILIATION_LEASE_DURATION", 2*time.Minute),
		CampaignRefundReconciliationDiscoveryBatchSize: getEnvInt("CAMPAIGN_REFUND_RECONCILIATION_DISCOVERY_BATCH_SIZE", 250),
		CampaignRefundReconciliationMaxParallelRuns:    getEnvInt("CAMPAIGN_REFUND_RECONCILIATION_MAX_PARALLEL_RUNS", 1),
		CampaignRefundReconciliationMaxAttempts:        getEnvInt("CAMPAIGN_REFUND_RECONCILIATION_MAX_ATTEMPTS", 8),
		CampaignRefundReconciliationRetryBase:          getEnvDuration("CAMPAIGN_REFUND_RECONCILIATION_RETRY_BASE", time.Minute),
		CampaignRefundReconciliationRetryMax:           getEnvDuration("CAMPAIGN_REFUND_RECONCILIATION_RETRY_MAX", time.Hour),
		ClickRateSchedulerEnabled:                      getEnvBool("CLICK_RATE_SCHEDULER_ENABLED", true),
		ClickRateSchedulerInterval:                     getEnvDuration("CLICK_RATE_SCHEDULER_INTERVAL", 2*time.Minute),
		ClickRateSchedulerBatchSize:                    getEnvInt("CLICK_RATE_SCHEDULER_BATCH_SIZE", 5_000),
		ClickRateSchedulerMaxBatchesPerRun:             getEnvInt("CLICK_RATE_SCHEDULER_MAX_BATCHES_PER_RUN", 100),
		ClickRateSchedulerJobTimeout:                   getEnvDuration("CLICK_RATE_SCHEDULER_JOB_TIMEOUT", 30*time.Second),
		CampaignDeliveryRateMonitorEnabled:             getEnvBool("CAMPAIGN_DELIVERY_RATE_MONITOR_ENABLED", true),
		CampaignDeliveryRateMonitorSchedule:            getEnvString("CAMPAIGN_DELIVERY_RATE_MONITOR_SCHEDULE", "02:00"),
		CampaignClickIntegrityMonitorEnabled:           getEnvBool("CAMPAIGN_CLICK_INTEGRITY_MONITOR_ENABLED", true),
		CampaignClickIntegrityMonitorSchedule:          getEnvString("CAMPAIGN_CLICK_INTEGRITY_MONITOR_SCHEDULE", "03:00"),
		CampaignMonitorLookbackDays:                    getEnvInt("CAMPAIGN_MONITOR_LOOKBACK_DAYS", 5),
		CampaignDeliveryRateThreshold:                  getEnvFloat("CAMPAIGN_DELIVERY_RATE_THRESHOLD", 0.8),
		CampaignMonitorNotificationMaxAttempts:         getEnvInt("CAMPAIGN_MONITOR_NOTIFICATION_MAX_ATTEMPTS", 3),
		CampaignMonitorNotificationRetryDelay:          getEnvDuration("CAMPAIGN_MONITOR_NOTIFICATION_RETRY_DELAY", time.Second),
		CampaignMonitorJobTimeout:                      getEnvDuration("CAMPAIGN_MONITOR_JOB_TIMEOUT", 15*time.Minute),
		PayamBalanceMonitorEnabled:                     getEnvBool("PAYAM_BALANCE_MONITOR_ENABLED", true),
		PayamBalanceMonitorInterval:                    getEnvDuration("PAYAM_BALANCE_MONITOR_INTERVAL", 5*time.Minute),
		PayamBalanceMonitorThresholdTomans:             getEnvInt64("PAYAM_BALANCE_MONITOR_THRESHOLD_TOMANS", 100_000_000),
		PayamBalanceMonitorMaxAlertInterval:            getEnvDuration("PAYAM_BALANCE_MONITOR_MAX_ALERT_INTERVAL", time.Hour),
		PersiaFavaBalanceMonitorEnabled:                getEnvBool("PERSIAFAVA_BALANCE_MONITOR_ENABLED", false),
		PersiaFavaBalanceMonitorInterval:               getEnvDuration("PERSIAFAVA_BALANCE_MONITOR_INTERVAL", 5*time.Minute),
		PersiaFavaBalanceMonitorThresholdTomans:        getEnvInt64("PERSIAFAVA_BALANCE_MONITOR_THRESHOLD_TOMANS", 100_000_000),
		PersiaFavaBalanceMonitorMaxAlertInterval:       getEnvDuration("PERSIAFAVA_BALANCE_MONITOR_MAX_ALERT_INTERVAL", time.Hour),
		CandooBalanceMonitorEnabled:                    getEnvBool("CANDOO_BALANCE_MONITOR_ENABLED", getEnvBool("CANDOO_SMS_ENABLED", false)),
		CandooBalanceMonitorInterval:                   getEnvDuration("CANDOO_BALANCE_MONITOR_INTERVAL", 5*time.Minute),
		CandooBalanceMonitorThresholdTomans:            getEnvInt64("CANDOO_BALANCE_MONITOR_THRESHOLD_TOMANS", 100_000_000),
		CandooBalanceMonitorMaxAlertInterval:           getEnvDuration("CANDOO_BALANCE_MONITOR_MAX_ALERT_INTERVAL", time.Hour),
	}
}

type MessageConfig struct {
	SignupVerificationCodeTemplate        string `json:"signup_verification_code_template"`
	SigninVerificationCodeTemplate        string `json:"signin_verification_code_template"`
	OTPResendVerificationCodeTemplate     string `json:"otp_resend_verification_code_template"`
	PasswordResetVerificationCodeTemplate string `json:"password_reset_verification_code_template"`
	CampaignRejectedTemplate              string `json:"campaign_rejected_template"`
	PlatformSettingsDeactivatedTemplate   string `json:"platform_settings_deactivated_template"`
	DepositReceiptSubmittedTemplate       string `json:"deposit_receipt_submitted_template"`
	InvoiceIssueRequestTemplate           string `json:"invoice_issue_request_template"`
}

type SmartTagEvaluationConfig struct {
	Enabled               bool                              `json:"enabled"`
	DailyLimitPerCustomer int                               `json:"daily_limit_per_customer"`
	Scheduler             SmartTagEvaluationSchedulerConfig `json:"scheduler"`
	PersonaAnalysis       SmartTagPromptConfig              `json:"persona_analysis"`
	TagScoring            SmartTagPromptConfig              `json:"tag_scoring"`
	OpenAI                SmartTagOpenAIConfig              `json:"openai"`
	Batching              SmartTagBatchingConfig            `json:"batching"`
	Validation            SmartTagValidationConfig          `json:"validation"`
}

type SmartTagEvaluationSchedulerConfig struct {
	Enabled         bool          `json:"enabled"`
	PollInterval    time.Duration `json:"poll_interval"`
	MaxParallelRuns int           `json:"max_parallel_runs"`
}

type SmartTagPromptConfig struct {
	SystemPrompt string `json:"system_prompt"`
}

type SmartTagOpenAIConfig struct {
	Mock                 bool          `json:"-"`
	APIKeyEnv            string        `json:"api_key_env"`
	BaseURL              string        `json:"base_url"`
	Model                string        `json:"model"`
	ReasoningEffort      *string       `json:"reasoning_effort,omitempty"`
	MaxOutputTokens      int           `json:"max_output_tokens"`
	Temperature          *float64      `json:"temperature,omitempty"`
	Timeout              time.Duration `json:"timeout"`
	MaxRetries           int           `json:"max_retries"`
	MaxRequestsPerMinute int           `json:"max_requests_per_minute"`
	HTTPProxy            *string       `json:"http_proxy,omitempty"`
}

type SmartTagBatchingConfig struct {
	TagBatchSize       int `json:"tag_batch_size"`
	MaxParallelBatches int `json:"max_parallel_batches"`
}

type SmartTagValidationConfig struct {
	RequireExactTagCount bool `json:"require_exact_tag_count"`
	RequireExactTagIDs   bool `json:"require_exact_tag_ids"`
	MaxMissingTagCount   int  `json:"max_missing_tag_count"`
}

// CampaignReviewConfig configures the campaign review stages and the loaded
// policy bundle. Enforcement is disabled by default, so a deployment that does
// not opt in keeps sending each finalized campaign to manual admin review.
type CampaignReviewConfig struct {
	Diagnostics []CampaignReviewDiagnostic `json:"diagnostics,omitempty"`
	Enabled     bool                       `json:"enabled"`
	TestEnabled bool                       `json:"test_enabled"`
	PolicyFile  string                     `json:"policy_file"`
	TestTimeout time.Duration              `json:"test_timeout"`
	Policy      *CampaignReviewPolicy      `json:"policy,omitempty"`
	AI          CampaignReviewAIConfig     `json:"ai"`
}

// CampaignReviewAIConfig configures the AI review stage and its Responses API
// transport. SystemPrompt holds the prompt text read from the path in
// CAMPAIGN_REVIEW_AI_SYSTEM_PROMPT, which is required whenever AI runs against
// live services or an enforcement gate is enabled. MaxExplanationChars caps the
// persisted explanation length so one verbose response cannot bloat the review
// row.
type CampaignReviewAIConfig struct {
	Enabled             bool                 `json:"enabled"`
	Transport           string               `json:"transport"`
	SystemPrompt        string               `json:"system_prompt"`
	MaxExplanationChars int                  `json:"max_explanation_chars"`
	OpenAI              SmartTagOpenAIConfig `json:"openai"`
}

const (
	smartTagPersonaAnalysisSystemPromptFile = "SMART_TAG_EVALUATION_PERSONA_ANALYSIS_SYSTEM_PROMPT"
	smartTagTagScoringSystemPromptFile      = "SMART_TAG_EVALUATION_TAG_SCORING_SYSTEM_PROMPT"
	campaignReviewAISystemPromptFile        = "CAMPAIGN_REVIEW_AI_SYSTEM_PROMPT"
)

// LoadProductionConfig loads and validates configuration from environment variables
func LoadProductionConfig() (*ProductionConfig, error) {
	// Load environment variables from .env file
	if env := strings.ToLower(strings.TrimSpace(os.Getenv("APP_ENV"))); env != "development" && env != "staging" {
		if err := loadEnvFile(); err != nil {
			return nil, fmt.Errorf("failed to load .env file: %w", err)
		}
	}
	if err := normalizeHTTPProxyEnvironment(); err != nil {
		return nil, err
	}
	environment := strings.ToLower(getEnvString("APP_ENV", "production"))
	if environment != "production" && environment != "development" && environment != "staging" {
		return nil, fmt.Errorf("APP_ENV must be production, development or staging")
	}
	defaultMode := "live"
	if environment != "production" {
		defaultMode = "mock"
	}
	mode := strings.ToLower(getEnvString("EXTERNAL_SERVICES_MODE", defaultMode))
	if mode != "mock" && mode != "live" {
		return nil, fmt.Errorf("EXTERNAL_SERVICES_MODE must be mock or live")
	}
	if environment != "production" && mode != "mock" {
		return nil, fmt.Errorf("development and staging require EXTERNAL_SERVICES_MODE=mock")
	}
	if environment == "production" && mode != "live" {
		return nil, fmt.Errorf("production requires EXTERNAL_SERVICES_MODE=live")
	}
	mockExternal := mode == "mock"

	smartTagEvaluationEnabled := getEnvBool("SMART_TAG_EVALUATION_ENABLED", false)
	personaAnalysisSystemPrompt, err := readConfigTextFile(
		smartTagPersonaAnalysisSystemPromptFile,
		smartTagEvaluationEnabled && !mockExternal,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to load smart tag persona analysis system prompt: %w", err)
	}
	tagScoringSystemPrompt, err := readConfigTextFile(
		smartTagTagScoringSystemPromptFile,
		smartTagEvaluationEnabled && !mockExternal,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to load smart tag scoring system prompt: %w", err)
	}
	reviewDefault := environment == "development" || environment == "staging"
	campaignReviewEnabled := getEnvBool("CAMPAIGN_REVIEW_ENABLED", reviewDefault)
	campaignReviewTestEnabled := getEnvBool("CAMPAIGN_REVIEW_TEST_ENABLED", reviewDefault)
	campaignReviewPolicyFile := strings.TrimSpace(getEnvString("CAMPAIGN_REVIEW_POLICY_FILE", ""))
	campaignReviewTestTimeout := getEnvDuration("CAMPAIGN_REVIEW_TEST_TIMEOUT", 120*time.Second)
	campaignReviewAIEnabled := getEnvBool("CAMPAIGN_REVIEW_AI_ENABLED", reviewDefault)
	campaignReviewAITransportDefault := "mock"
	if environment == "production" {
		campaignReviewAITransportDefault = "live"
	}
	campaignReviewAITransport := strings.ToLower(strings.TrimSpace(getEnvString("CAMPAIGN_REVIEW_AI_TRANSPORT", campaignReviewAITransportDefault)))
	campaignReviewEnforcementEnabled := campaignReviewEnabled || campaignReviewTestEnabled
	campaignReviewPromptRequired := campaignReviewAIEnabled && (!mockExternal || campaignReviewEnforcementEnabled)
	campaignReviewPromptPath := strings.TrimSpace(os.Getenv(campaignReviewAISystemPromptFile))
	promptPathMissing := campaignReviewPromptPath == "" && campaignReviewPromptRequired
	if campaignReviewPromptPath == "" {
		campaignReviewPromptPath = campaignReviewAISystemPromptFile
	}
	campaignReviewAISystemPrompt, promptErr := readConfigTextFile(campaignReviewPromptPath, campaignReviewPromptRequired)
	if promptPathMissing {
		promptErr = fmt.Errorf("campaign review prompt path is missing")
	}
	var campaignReviewPolicy *CampaignReviewPolicy
	var policyErr error
	if campaignReviewEnforcementEnabled {
		campaignReviewPolicy, policyErr = LoadCampaignReviewPolicy(campaignReviewPolicyFile)
		if policyErr == nil {
			policyErr = ValidateCampaignReviewPolicyEnvironment(campaignReviewPolicy, environment, mockExternal)
			if policyErr != nil {
				campaignReviewPolicy = nil
			}
		}
	}

	cfg := &ProductionConfig{
		MockExternal: mockExternal,
		Database: DatabaseConfig{
			Host:            getEnvString("DB_HOST", "localhost"),
			Port:            getEnvInt("DB_PORT", 5432),
			Name:            getEnvString("DB_NAME", "postgres"),
			User:            getEnvString("DB_USER", "postgres"),
			Password:        getEnvString("DB_PASSWORD", ""),
			SSLMode:         getEnvString("DB_SSL_MODE", "require"),
			MaxOpenConns:    getEnvInt("DB_MAX_OPEN_CONNS", 20),
			MaxIdleConns:    getEnvInt("DB_MAX_IDLE_CONNS", 10),
			ConnMaxLifetime: getEnvDuration("DB_CONN_MAX_LIFETIME", 30*time.Minute),
			ConnMaxIdleTime: getEnvDuration("DB_CONN_MAX_IDLE_TIME", 15*time.Minute),
			// Slow-query SQL output is noisy in container logs. It can be enabled
			// explicitly when diagnosing database performance.
			SlowQueryLog:  getEnvBool("DB_SLOW_QUERY_LOG", false),
			SlowQueryTime: getEnvDuration("DB_SLOW_QUERY_TIME", 1*time.Second),
		},
		Server: ServerConfig{
			Host: getEnvString("SERVER_HOST", "0.0.0.0"),
			Port: getEnvInt("SERVER_PORT", 8080),
			// A large allocation can contain hundreds of thousands of recipients.
			// Keep the backend timeout beyond the handler and reverse-proxy budgets.
			ReadTimeout:     getEnvDuration("SERVER_READ_TIMEOUT", 70*time.Minute),
			WriteTimeout:    getEnvDuration("SERVER_WRITE_TIMEOUT", 70*time.Minute),
			IdleTimeout:     getEnvDuration("SERVER_IDLE_TIMEOUT", 120*time.Second),
			ShutdownTimeout: getEnvDuration("SERVER_SHUTDOWN_TIMEOUT", 30*time.Second),
			BodyLimit:       getEnvInt("SERVER_BODY_LIMIT", 256*1024*1024), // 256 MiB
			EnablePprof:     getEnvBool("SERVER_ENABLE_PPROF", false),
			EnableMetrics:   getEnvBool("SERVER_ENABLE_METRICS", true),
			TrustedProxies:  getEnvStringSlice("SERVER_TRUSTED_PROXIES", []string{"127.0.0.1"}),
			ProxyHeader:     getEnvString("SERVER_PROXY_HEADER", "X-Forwarded-For"),
		},
		Security: SecurityConfig{
			TLSEnabled:    getEnvBool("TLS_ENABLED", true),
			TLSCertFile:   getEnvString("TLS_CERT_FILE", "/etc/ssl/certs/yamata.crt"),
			TLSKeyFile:    getEnvString("TLS_KEY_FILE", "/etc/ssl/private/yamata.key"),
			TLSMinVersion: getEnvString("TLS_MIN_VERSION", "1.3"),
			AllowedOrigins: getEnvStringSlice(
				"CORS_ALLOWED_ORIGINS",
				[]string{
					"https://yamata-no-orochi.com",
					"https://api.yamata-no-orochi.com",
					"https://wwww.yamata-no-orochi.com",
					"https://monitoring.yamata-no-orochi.com",
					"https://admin.yamata-no-orochi.com",
				},
			),
			RequireAPIKey:          getEnvBool("REQUIRE_API_KEY", false),
			APIKeyHeader:           getEnvString("API_KEY_HEADER", "X-API-Key"),
			AllowedAPIKeys:         getEnvStringSlice("ALLOWED_API_KEYS", []string{}),
			IPWhitelist:            getEnvStringSlice("IP_WHITELIST", []string{}),
			IPBlacklist:            getEnvStringSlice("IP_BLACKLIST", []string{}),
			PasswordMinLength:      getEnvInt("PASSWORD_MIN_LENGTH", 8),
			PasswordRequireUpper:   getEnvBool("PASSWORD_REQUIRE_UPPER", true),
			PasswordRequireLower:   getEnvBool("PASSWORD_REQUIRE_LOWER", true),
			PasswordRequireNum:     getEnvBool("PASSWORD_REQUIRE_NUMBER", true),
			PasswordRequireSymbol:  getEnvBool("PASSWORD_REQUIRE_SYMBOL", true),
			BcryptCost:             getEnvInt("BCRYPT_COST", 12),
			SessionTimeout:         getEnvDuration("SESSION_TIMEOUT", 24*time.Hour),
			SessionCleanupInterval: getEnvDuration("SESSION_CLEANUP_INTERVAL", 1*time.Hour),
		},
		JWT: JWTConfig{
			SecretKey:       getEnvString("JWT_SECRET_KEY", ""),
			PrivateKey:      getEnvString("JWT_PRIVATE_KEY", ""),
			PublicKey:       getEnvString("JWT_PUBLIC_KEY", ""),
			UseRSAKeys:      getEnvBool("JWT_USE_RSA_KEYS", false),
			AccessTokenTTL:  getEnvDuration("JWT_ACCESS_TOKEN_TTL", 24*time.Hour),
			RefreshTokenTTL: getEnvDuration("JWT_REFRESH_TOKEN_TTL", 7*24*time.Hour),
			Issuer:          getEnvString("JWT_ISSUER", "yamata-no-orochi"),
			Audience:        getEnvString("JWT_AUDIENCE", "yamata-no-orochi-api"),
			Algorithm:       getEnvString("JWT_ALGORITHM", "HS256"),
		},
		Sentry: SentryConfig{
			DSN:         getEnvString("SENTRY_DSN", ""),
			Environment: getEnvString("SENTRY_ENVIRONMENT", getEnvString("APP_ENV", "production")),
			Release:     getEnvString("SENTRY_RELEASE", getEnvString("VERSION", "1.0.0")),
			ServerName:  getEnvString("SENTRY_SERVER_NAME", ""),
			Timeout:     getEnvDuration("SENTRY_TIMEOUT", 5*time.Second),
			Capture4xx:  getEnvBool("SENTRY_CAPTURE_4XX", true),
			Capture5xx:  getEnvBool("SENTRY_CAPTURE_5XX", true),
		},
		SMS: SMSConfig{
			ProviderDomain: getEnvString("SMS_PROVIDER_DOMAIN", "mock"),
			APIKey:         getEnvString("SMS_API_KEY", ""),
			SourceNumber:   getEnvString("SMS_SOURCE_NUMBER", ""),
			RetryCount:     getEnvInt("SMS_RETRY_COUNT", 3),
			ValidityPeriod: getEnvInt("SMS_VALIDITY_PERIOD", 300),
			Timeout:        getEnvDuration("SMS_TIMEOUT", 30*time.Second),
		},
		Email: EmailConfig{
			Host:          getEnvString("EMAIL_HOST", "smtp.gmail.com"),
			Port:          getEnvInt("EMAIL_PORT", 587),
			Username:      getEnvString("EMAIL_USERNAME", ""),
			Password:      getEnvString("EMAIL_PASSWORD", ""),
			FromEmail:     getEnvString("EMAIL_FROM_EMAIL", "noreply@yamata-no-orochi.com"),
			FromName:      getEnvString("EMAIL_FROM_NAME", "Yamata no Orochi"),
			UseTLS:        getEnvBool("EMAIL_USE_TLS", true),
			UseSTARTTLS:   getEnvBool("EMAIL_USE_STARTTLS", true),
			RateLimit:     getEnvInt("EMAIL_RATE_LIMIT", 100),
			RetryAttempts: getEnvInt("EMAIL_RETRY_ATTEMPTS", 3),
			Timeout:       getEnvDuration("EMAIL_TIMEOUT", 30*time.Second),
		},
		Logging: LoggingConfig{
			Level:             getEnvString("LOG_LEVEL", "info"),
			Format:            getEnvString("LOG_FORMAT", "json"),
			Output:            getEnvString("LOG_OUTPUT", "file"),
			FilePath:          getEnvString("LOG_FILE_PATH", "/var/log/yamata/app.log"),
			MaxSize:           getEnvInt("LOG_MAX_SIZE", 100),
			MaxBackups:        getEnvInt("LOG_MAX_BACKUPS", 10),
			MaxAge:            getEnvInt("LOG_MAX_AGE", 30),
			Compress:          getEnvBool("LOG_COMPRESS", true),
			EnableCaller:      getEnvBool("LOG_ENABLE_CALLER", true),
			EnableStacktrace:  getEnvBool("LOG_ENABLE_STACKTRACE", true),
			EnableAccessLog:   getEnvBool("LOG_ENABLE_ACCESS", true),
			AccessLogPath:     getEnvString("LOG_ACCESS_PATH", "/var/log/yamata/access.log"),
			AccessLogFormat:   getEnvString("LOG_ACCESS_FORMAT", "combined"),
			EnableAuditLog:    getEnvBool("LOG_ENABLE_AUDIT", true),
			AuditLogPath:      getEnvString("LOG_AUDIT_PATH", "/var/log/yamata/audit.log"),
			EnableSecurityLog: getEnvBool("LOG_ENABLE_SECURITY", true),
			SecurityLogPath:   getEnvString("LOG_SECURITY_PATH", "/var/log/yamata/security.log"),
		},
		Metrics: MetricsConfig{
			Enabled:             getEnvBool("METRICS_ENABLED", true),
			Port:                getEnvInt("METRICS_PORT", 9090),
			Path:                getEnvString("METRICS_PATH", "/metrics"),
			EnablePprof:         getEnvBool("METRICS_ENABLE_PPROF", false),
			PprofPort:           getEnvInt("METRICS_PPROF_PORT", 6060),
			EnablePrometheus:    getEnvBool("METRICS_ENABLE_PROMETHEUS", true),
			PrometheusPath:      getEnvString("METRICS_PROMETHEUS_PATH", "/prometheus"),
			CollectDBMetrics:    getEnvBool("METRICS_COLLECT_DB", true),
			CollectCacheMetrics: getEnvBool("METRICS_COLLECT_CACHE", true),
			CollectAppMetrics:   getEnvBool("METRICS_COLLECT_APP", true),
		},
		Cache: CacheConfig{
			Enabled:         getEnvBool("CACHE_ENABLED", true),
			Provider:        getEnvString("CACHE_PROVIDER", "redis"),
			RedisURL:        getEnvString("CACHE_REDIS_URL", "redis://localhost:6379"),
			RedisDB:         getEnvInt("CACHE_REDIS_DB", 0),
			RedisPrefix:     getEnvString("CACHE_REDIS_PREFIX", "yamata:"),
			DefaultTTL:      getEnvDuration("CACHE_DEFAULT_TTL", 1*time.Hour),
			MaxMemory:       getEnvInt("CACHE_MAX_MEMORY", 256),
			CleanupInterval: getEnvDuration("CACHE_CLEANUP_INTERVAL", 10*time.Minute),
		},
		Deployment: DeploymentConfig{
			Domain:               getEnvString("DOMAIN", "your-domain.com"),
			APIDomain:            getEnvString("API_DOMAIN", "api.your-domain.com"),
			MonitoringDomain:     getEnvString("MONITORING_DOMAIN", "monitoring.your-domain.com"),
			SentryUIDomain:       getEnvString("SENTRY_UI_DOMAIN", "sentry.your-domain.com"),
			SentryURLPrefix:      getEnvString("SENTRY_URL_PREFIX", "https://sentry.your-domain.com"),
			SentryAllowedHosts:   getEnvStringSlice("SENTRY_ALLOWED_HOSTS", []string{"sentry.your-domain.com"}),
			CertbotEmail:         getEnvString("CERTBOT_EMAIL", "admin@your-domain.com"),
			GrafanaAdminPassword: getEnvString("GRAFANA_ADMIN_PASSWORD", ""),
			RedisPassword:        getEnvString("REDIS_PASSWORD", ""),
			BackupS3Bucket:       getEnvString("BACKUP_S3_BUCKET", ""),
			BackupS3AccessKey:    getEnvString("BACKUP_S3_ACCESS_KEY", ""),
			BackupS3SecretKey:    getEnvString("BACKUP_S3_SECRET_KEY", ""),
			Environment:          getEnvString("APP_ENV", "production"),
			Version:              getEnvString("VERSION", "1.0.0"),
			CommitHash:           getEnvString("COMMIT_HASH", "unknown"),
			BuildTime:            getEnvString("BUILD_TIME", "unknown"),
		},
		Atipay: AtipayConfig{
			APIKey:   getEnvString("ATIPAY_API_KEY", ""),
			Terminal: getEnvString("ATIPAY_TERMINAL", ""),
		},
		Admin: AdminConfig{
			Mobiles:               getEnvStringSlice("ADMIN_MOBILE", []string{}),
			DepositReviewers:      getEnvStringSlice("ADMIN_DEPOSIT_REVIEWER", []string{}),
			TwoFAMobiles:          getEnvStringMap("ADMIN_2FA_MOBILES", map[string]string{}),
			OTPBypassMobiles:      getEnvStringSlice("ADMIN_OTP_BYPASS_MOBILES", []string{}),
			LoginOTPForwardMobile: getEnvString("ADMIN_LOGIN_OTP_FORWARD_MOBILE", ""),
		},
		System: SystemConfig{
			SystemUserUUID:    getEnvString("SYSTEM_USER_UUID", ""),
			TaxUserUUID:       getEnvString("TAX_USER_UUID", ""),
			SystemUserMobile:  getEnvString("SYSTEM_USER_MOBILE", ""),
			TaxUserMobile:     getEnvString("TAX_USER_MOBILE", ""),
			SystemUserEmail:   getEnvString("SYSTEM_USER_EMAIL", ""),
			TaxUserEmail:      getEnvString("TAX_USER_EMAIL", ""),
			SystemWalletUUID:  getEnvString("SYSTEM_WALLET_UUID", ""),
			TaxWalletUUID:     getEnvString("TAX_WALLET_UUID", ""),
			SystemShebaNumber: getEnvString("SYSTEM_SHEBA_NUMBER", ""),
		},
		PayamSMS: PayamSMSConfig{
			TokenURL:        getEnvString("PAYAM_SMS_TOKEN_URL", "https://www.payamsms.com/auth/oauth/token/"),
			BalanceURL:      getEnvString("PAYAM_SMS_BALANCE_URL", "https://www.payamsms.com/accounting/webservice/balance"),
			SystemName:      getEnvString("PAYAM_SMS_SYSTEM_NAME", "jaazebeh.ir"),
			Username:        getEnvString("PAYAM_SMS_USERNAME", ""),
			Password:        getEnvString("PAYAM_SMS_PASSWORD", ""),
			Scope:           getEnvString("PAYAM_SMS_SCOPE", "webservice"),
			GrantType:       getEnvString("PAYAM_SMS_GRANT_TYPE", "password"),
			RootAccessToken: getEnvString("PAYAM_SMS_ROOT_ACCESS_TOKEN", ""),
		},
		CandooSMS:     loadCandooSMSConfig(),
		PersiaFavaSMS: loadPersiaFavaSMSConfig(),
		Bale: BaleConfig{
			APIAccessKey: getEnvString("BALE_API_ACCESS_KEY", ""),
			Provider:     getEnvString("BALE_PROVIDER", "safir"),
			LegacyDomain: getEnvString("BALE_LEGACY_DOMAIN", "https://safir.bale.ai"),
			NajvaDomain:  getEnvString("BALE_NAJVA_DOMAIN", "https://sms.najva.com"),
		},
		BaleAdmin: loadBaleAdminConfig(),
		Rubika: RubikaConfig{
			Token:     getEnvString("RUBIKA_TOKEN", ""),
			ServiceID: getEnvString("RUBIKA_SERVICE_ID", ""),
			BaseURL:   getEnvString("RUBIKA_BASE_URL", "https://messaging.rubika.ir"),
		},
		Splus: SplusConfig{
			BaseURL: getEnvString("SPLUS_BASE_URL", "https://bui.splus.ir"),
		},
		Bot: BotConfig{
			Username:                   getEnvString("BOT_USERNAME", ""),
			Password:                   getEnvString("BOT_PASSWORD", ""),
			APIDomain:                  getEnvString("BOT_API_DOMAIN", ""),
			ShortLinkAllocationTimeout: getEnvDuration("BOT_SHORT_LINK_ALLOCATION_TIMEOUT", time.Hour),
		},
		Scheduler: loadSchedulerConfig(),
		ExternalShortLink: ExternalShortLinkConfig{
			Enabled:           getEnvBool("EXTERNAL_SHORTLINK_ENABLED", false),
			BaseURL:           getEnvString("EXTERNAL_SHORTLINK_BASE_URL", ""),
			APIToken:          getEnvString("EXTERNAL_SHORTLINK_API_TOKEN", ""),
			ClientCertFile:    getEnvString("EXTERNAL_SHORTLINK_CLIENT_CERT_FILE", ""),
			ClientKeyFile:     getEnvString("EXTERNAL_SHORTLINK_CLIENT_KEY_FILE", ""),
			CAFile:            getEnvString("EXTERNAL_SHORTLINK_CA_FILE", ""),
			AllowInsecureHTTP: getEnvBool("EXTERNAL_SHORTLINK_ALLOW_INSECURE_HTTP", false),
			// This is per redirect-service request. Keep scheduler recovery
			// bounded when the external host is unreachable; request retries add
			// only short jittered delays.
			RequestTimeout:      getEnvDuration("EXTERNAL_SHORTLINK_REQUEST_TIMEOUT", 30*time.Second),
			MappingSyncInterval: getEnvDuration("EXTERNAL_SHORTLINK_MAPPING_SYNC_INTERVAL", time.Minute),
			ClickSyncInterval:   getEnvDuration("EXTERNAL_SHORTLINK_CLICK_SYNC_INTERVAL", 5*time.Minute),
			MappingBatchSize:    getEnvInt("EXTERNAL_SHORTLINK_MAPPING_BATCH_SIZE", 500),
			MappingParallelism:  getEnvInt("EXTERNAL_SHORTLINK_MAPPING_PARALLELISM", 4),
			ClickPageSize:       getEnvInt("EXTERNAL_SHORTLINK_CLICK_PAGE_SIZE", 1000),
			MaxClickPagesPerRun: getEnvInt("EXTERNAL_SHORTLINK_MAX_CLICK_PAGES_PER_RUN", 1000),
		},
		Crypto: CryptoConfig{
			Enabled:         getEnvBool("CRYPTO_ENABLED", true),
			DefaultPlatform: getEnvString("CRYPTO_DEFAULT_PLATFORM", "oxapay"),
			SupportedCoins:  getEnvStringSlice("CRYPTO_SUPPORTED_COINS", []string{"ETH", "DOGE", "XRP", "BNB"}),
			Oxapay: OxapayConfig{
				BaseURL: getEnvString("OXA_BASE_URL", "https://api.oxapay.com"),
				APIKey:  getEnvString("OXA_API_KEY", ""),
				Timeout: getEnvDuration("OXA_TIMEOUT", 10*time.Second),
			},
		},
		Message: MessageConfig{
			SignupVerificationCodeTemplate: getEnvString(
				"MESSAGE_SIGNUP_VERIFICATION_CODE_TEMPLATE",
				"Your verification code is %s",
			),
			SigninVerificationCodeTemplate: getEnvString(
				"MESSAGE_SIGNIN_VERIFICATION_CODE_TEMPLATE",
				"Your verification code is %s",
			),
			OTPResendVerificationCodeTemplate: getEnvString(
				"MESSAGE_OTP_RESEND_VERIFICATION_CODE_TEMPLATE",
				"Your new verification code is: %s. Valid for %v minutes.",
			),
			PasswordResetVerificationCodeTemplate: getEnvString(
				"MESSAGE_PASSWORD_RESET_VERIFICATION_CODE_TEMPLATE",
				"Your password reset code is: %s. This code will expire in %v minutes.",
			),
			CampaignRejectedTemplate:            getEnvString("MESSAGE_CAMPAIGN_REJECTED_TEMPLATE", "Your campaign has been rejected."),
			PlatformSettingsDeactivatedTemplate: getEnvString("MESSAGE_PLATFORM_SETTINGS_DEACTIVATED_TEMPLATE", ""),
			DepositReceiptSubmittedTemplate: getEnvString(
				"MESSAGE_DEPOSIT_RECEIPT_SUBMITTED_TEMPLATE",
				"سلام شارژی در سامانه جاذبه انجام شده است. لطفا از پنل ادمین فاکتور مربوطه را صادر و آپلود نمایید",
			),
			InvoiceIssueRequestTemplate: getEnvString(
				"MESSAGE_INVOICE_ISSUE_REQUEST_TEMPLATE",
				"درخواست صدور فاکتور ثبت شد. مشتری: %s، شرکت: %s",
			),
		},
		SmartTagEvaluation: SmartTagEvaluationConfig{
			Enabled:               smartTagEvaluationEnabled,
			DailyLimitPerCustomer: getEnvInt("SMART_TAG_EVALUATION_DAILY_LIMIT_PER_CUSTOMER", 2),
			Scheduler: SmartTagEvaluationSchedulerConfig{
				Enabled:         getEnvBool("SMART_TAG_EVALUATION_SCHEDULER_ENABLED", false),
				PollInterval:    getEnvDuration("SMART_TAG_EVALUATION_SCHEDULER_POLL_INTERVAL", 30*time.Second),
				MaxParallelRuns: getEnvInt("SMART_TAG_EVALUATION_SCHEDULER_MAX_PARALLEL_RUNS", 2),
			},
			PersonaAnalysis: SmartTagPromptConfig{
				SystemPrompt: personaAnalysisSystemPrompt,
			},
			TagScoring: SmartTagPromptConfig{
				SystemPrompt: tagScoringSystemPrompt,
			},
			OpenAI: SmartTagOpenAIConfig{
				APIKeyEnv:            getEnvString("SMART_TAG_EVALUATION_OPENAI_API_KEY_ENV", "OPENAI_API_KEY"),
				BaseURL:              getEnvString("SMART_TAG_EVALUATION_OPENAI_BASE_URL", "https://api.openai.com/v1"),
				Model:                getEnvString("SMART_TAG_EVALUATION_OPENAI_MODEL", ""),
				ReasoningEffort:      getOptionalEnvString("SMART_TAG_EVALUATION_OPENAI_REASONING_EFFORT"),
				MaxOutputTokens:      getEnvInt("SMART_TAG_EVALUATION_OPENAI_MAX_OUTPUT_TOKENS", 8000),
				Temperature:          getOptionalEnvFloat64("SMART_TAG_EVALUATION_OPENAI_TEMPERATURE"),
				Timeout:              getEnvDuration("SMART_TAG_EVALUATION_OPENAI_TIMEOUT", 120*time.Second),
				MaxRetries:           getEnvInt("SMART_TAG_EVALUATION_OPENAI_MAX_RETRIES", 3),
				MaxRequestsPerMinute: getEnvInt("SMART_TAG_EVALUATION_OPENAI_MAX_REQUESTS_PER_MINUTE", 60),
				HTTPProxy:            getOptionalEnvHTTPProxy("SMART_TAG_EVALUATION_OPENAI_HTTP_PROXY"),
			},
			Batching: SmartTagBatchingConfig{
				TagBatchSize:       getEnvInt("SMART_TAG_EVALUATION_BATCHING_TAG_BATCH_SIZE", 50),
				MaxParallelBatches: getEnvInt("SMART_TAG_EVALUATION_BATCHING_MAX_PARALLEL_BATCHES", 4),
			},
			Validation: SmartTagValidationConfig{
				RequireExactTagCount: getEnvBool("SMART_TAG_EVALUATION_VALIDATION_REQUIRE_EXACT_TAG_COUNT", true),
				RequireExactTagIDs:   getEnvBool("SMART_TAG_EVALUATION_VALIDATION_REQUIRE_EXACT_TAG_IDS", true),
				MaxMissingTagCount:   getEnvInt("SMART_TAG_EVALUATION_VALIDATION_MAX_MISSING_TAG_COUNT", 1),
			},
		},
		CampaignReview: CampaignReviewConfig{
			Enabled:     campaignReviewEnabled,
			TestEnabled: campaignReviewTestEnabled,
			PolicyFile:  campaignReviewPolicyFile,
			TestTimeout: campaignReviewTestTimeout,
			Policy:      campaignReviewPolicy,
			AI: CampaignReviewAIConfig{
				Enabled:             campaignReviewAIEnabled,
				Transport:           campaignReviewAITransport,
				SystemPrompt:        campaignReviewAISystemPrompt,
				MaxExplanationChars: getEnvInt("CAMPAIGN_REVIEW_AI_MAX_EXPLANATION_CHARS", 1000),
				OpenAI: SmartTagOpenAIConfig{
					APIKeyEnv:       getEnvString("CAMPAIGN_REVIEW_OPENAI_API_KEY_ENV", "OPENAI_API_KEY"),
					BaseURL:         getEnvString("CAMPAIGN_REVIEW_OPENAI_BASE_URL", "https://api.openai.com/v1"),
					Model:           getEnvString("CAMPAIGN_REVIEW_OPENAI_MODEL", ""),
					ReasoningEffort: getOptionalEnvString("CAMPAIGN_REVIEW_OPENAI_REASONING_EFFORT"),
					MaxOutputTokens: getEnvInt("CAMPAIGN_REVIEW_OPENAI_MAX_OUTPUT_TOKENS", 2000),
					Temperature:     getOptionalEnvFloat64("CAMPAIGN_REVIEW_OPENAI_TEMPERATURE"),
					Timeout:         getEnvDuration("CAMPAIGN_REVIEW_OPENAI_TIMEOUT", 60*time.Second),
					HTTPProxy:       getOptionalEnvString("CAMPAIGN_REVIEW_OPENAI_HTTP_PROXY"),
				},
			},
		},
		IRHTTPSProxy: utils.NormalizeHTTPProxy(getEnvString("IR_HTTPS_PROXY", "")),
	}
	if mockExternal {
		cfg.SMS.ProviderDomain = "mock"
		cfg.Email.Host = ""
		cfg.Scheduler.MessageSendMockEnabled = true
		cfg.ExternalShortLink.Mock = true
		cfg.SmartTagEvaluation.OpenAI.Mock = true
		cfg.CampaignReview.AI.OpenAI.Mock = cfg.CampaignReview.AI.Transport == "mock"
		cfg.Atipay.Mock = true
		if environment == "development" {
			cfg.Sentry.DSN = ""
		}
		if environment == "staging" && strings.TrimSpace(cfg.Sentry.DSN) != "" {
			dsn, err := url.Parse(cfg.Sentry.DSN)
			if err != nil || dsn == nil || dsn.Scheme != "http" || dsn.Hostname() != "sentry-beta" || dsn.Port() != "8000" {
				return nil, fmt.Errorf("staging SENTRY_DSN must use the internal GlitchTip endpoint (http://<key>@sentry-beta:8000/sentry/<project-id>)")
			}
		}
		if cfg.Scheduler.CampaignExecutionEnabled {
			botURL, err := url.Parse(cfg.Bot.APIDomain)
			if err != nil || botURL == nil || (botURL.Scheme != "http" && botURL.Scheme != "https") ||
				(botURL.Hostname() != "localhost" && botURL.Hostname() != "127.0.0.1" && botURL.Hostname() != "::1" && botURL.Hostname() != "app-beta") {
				return nil, fmt.Errorf("BOT_API_DOMAIN must point to the local application in mock mode")
			}
		}
	}
	campaignReviewLiveTransportAllowed := environment == "production" ||
		(environment == "staging" && mockExternal)
	if cfg.CampaignReview.AI.Transport != "live" || !campaignReviewLiveTransportAllowed {
		cfg.CampaignReview.AI.OpenAI.Mock = true
	}

	cfg.CampaignReview.Diagnostics = campaignReviewDiagnostics(cfg, promptErr, policyErr)

	// Validate the loaded configuration
	if err := ValidateProductionConfig(cfg); err != nil {
		return nil, err
	}

	return cfg, nil
}

// loadEnvFile loads environment variables from .env file if it exists
func loadEnvFile() error {
	envFile := ".env"

	// Check if .env file exists
	if _, err := os.Stat(envFile); os.IsNotExist(err) {
		// .env file doesn't exist, continue with environment variables
		return nil
	}

	// Open .env file
	file, err := os.Open(envFile)
	if err != nil {
		return fmt.Errorf("failed to open .env file: %w", err)
	}
	defer file.Close()

	// Read file line by line
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())

		// Skip empty lines and comments
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		// Parse key=value pairs
		if strings.Contains(line, "=") {
			parts := strings.SplitN(line, "=", 2)
			if len(parts) == 2 {
				key := strings.TrimSpace(parts[0])
				value := strings.TrimSpace(parts[1])

				// Remove quotes if present
				if (strings.HasPrefix(value, `"`) && strings.HasSuffix(value, `"`)) ||
					(strings.HasPrefix(value, `'`) && strings.HasSuffix(value, `'`)) {
					value = value[1 : len(value)-1]
				}

				// Set environment variable if not already set
				if os.Getenv(key) == "" {
					os.Setenv(key, value)
				}
			}
		}
	}

	if err := scanner.Err(); err != nil {
		return fmt.Errorf("error reading .env file: %w", err)
	}

	return nil
}

// Helper functions for environment variable parsing
func getEnvString(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

func getOptionalEnvString(key string) *string {
	value := os.Getenv(key)
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return &value
}

func getOptionalEnvHTTPProxy(key string) *string {
	value := utils.NormalizeHTTPProxy(os.Getenv(key))
	if value == "" {
		return nil
	}
	return &value
}

func IsDevelopment() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("APP_ENV")), "development")
}

func IsDevelopmentOrStaging() bool {
	env := strings.TrimSpace(os.Getenv("APP_ENV"))
	return strings.EqualFold(env, "development") || strings.EqualFold(env, "staging")
}

func normalizeHTTPProxyEnvironment() error {
	for _, key := range []string{"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy"} {
		value, present := os.LookupEnv(key)
		if !present {
			continue
		}
		value = utils.NormalizeHTTPProxy(value)
		if value == "" {
			_ = os.Unsetenv(key)
			continue
		}
		if _, err := utils.ParseHTTPProxy(value); err != nil {
			return fmt.Errorf("%s is invalid: %w", key, err)
		}
		_ = os.Setenv(key, value)
	}
	return nil
}

func readConfigTextFile(path string, required bool) (string, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		if !required && os.IsNotExist(err) {
			return "", nil
		}
		return "", fmt.Errorf("read %q: %w", path, err)
	}

	return string(content), nil
}

func getEnvInt(key string, defaultValue int) int {
	if value := os.Getenv(key); value != "" {
		if parsed, err := strconv.Atoi(value); err == nil {
			return parsed
		}
	}
	return defaultValue
}

func getEnvInt64(key string, defaultValue int64) int64 {
	if value := os.Getenv(key); value != "" {
		if parsed, err := strconv.ParseInt(value, 10, 64); err == nil {
			return parsed
		}
	}
	return defaultValue
}

func getEnvFloat(key string, defaultValue float64) float64 {
	if value := os.Getenv(key); value != "" {
		if parsed, err := strconv.ParseFloat(value, 64); err == nil {
			return parsed
		}
	}
	return defaultValue
}

func getEnvBool(key string, defaultValue bool) bool {
	if value := os.Getenv(key); value != "" {
		if parsed, err := strconv.ParseBool(value); err == nil {
			return parsed
		}
	}
	return defaultValue
}

func getEnvDuration(key string, defaultValue time.Duration) time.Duration {
	if value := os.Getenv(key); value != "" {
		if parsed, err := time.ParseDuration(value); err == nil {
			return parsed
		}
	}
	return defaultValue
}

func getOptionalEnvFloat64(key string) *float64 {
	if value := os.Getenv(key); value != "" {
		if parsed, err := strconv.ParseFloat(value, 64); err == nil {
			return &parsed
		}
	}
	return nil
}

func getEnvStringSlice(key string, defaultValue []string) []string {
	if value := os.Getenv(key); value != "" {
		// Use standard library strings.Split and strings.TrimSpace
		var result []string
		for _, item := range strings.Split(value, ",") {
			if trimmed := strings.TrimSpace(item); trimmed != "" {
				result = append(result, trimmed)
			}
		}
		if len(result) > 0 {
			return result
		}
	}
	return defaultValue
}

func getEnvStringMap(key string, defaultValue map[string]string) map[string]string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return defaultValue
	}

	result := make(map[string]string)
	for _, item := range strings.Split(value, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}

		parts := strings.SplitN(item, ":", 2)
		if len(parts) != 2 {
			continue
		}

		mapKey := strings.TrimSpace(parts[0])
		mapValue := strings.TrimSpace(parts[1])
		if mapKey == "" || mapValue == "" {
			continue
		}
		result[mapKey] = mapValue
	}

	if len(result) == 0 {
		return defaultValue
	}
	return result
}

// ValidateProductionConfig validates the production configuration
func ValidateProductionConfig(cfg *ProductionConfig) error {
	var errors []string

	// Validate database configuration
	if cfg.Database.Host == "" {
		errors = append(errors, "DB_HOST is required")
	}
	if cfg.Database.Port <= 0 || cfg.Database.Port > 65535 {
		errors = append(errors, "DB_PORT must be between 1 and 65535")
	}
	if cfg.Database.Name == "" {
		errors = append(errors, "DB_NAME is required")
	}
	if cfg.Database.User == "" {
		errors = append(errors, "DB_USER is required")
	}
	if cfg.Database.Password == "" {
		errors = append(errors, "DB_PASSWORD is required")
	}

	// Validate JWT configuration
	if cfg.JWT.SecretKey == "" {
		errors = append(errors, "JWT_SECRET_KEY is required")
	}
	if len(cfg.JWT.SecretKey) < 32 {
		errors = append(errors, "JWT_SECRET_KEY must be at least 32 characters long")
	}
	if cfg.JWT.AccessTokenTTL <= 0 {
		errors = append(errors, "JWT_ACCESS_TOKEN_TTL must be positive")
	}
	if cfg.JWT.RefreshTokenTTL <= 0 {
		errors = append(errors, "JWT_REFRESH_TOKEN_TTL must be positive")
	}
	if cfg.JWT.Issuer == "" {
		errors = append(errors, "JWT_ISSUER is required")
	}
	if cfg.JWT.Audience == "" {
		errors = append(errors, "JWT_AUDIENCE is required")
	}

	// Validate server configuration
	if cfg.Server.Port <= 0 || cfg.Server.Port > 65535 {
		errors = append(errors, "SERVER_PORT must be between 1 and 65535")
	}
	if cfg.Server.ReadTimeout <= 0 {
		errors = append(errors, "SERVER_READ_TIMEOUT must be positive")
	}
	if cfg.Server.WriteTimeout <= 0 {
		errors = append(errors, "SERVER_WRITE_TIMEOUT must be positive")
	}
	if cfg.Server.IdleTimeout <= 0 {
		errors = append(errors, "SERVER_IDLE_TIMEOUT must be positive")
	}

	// Validate security configuration
	if cfg.Security.PasswordMinLength < 6 {
		errors = append(errors, "PASSWORD_MIN_LENGTH must be at least 6")
	}
	if cfg.Security.BcryptCost < 10 || cfg.Security.BcryptCost > 14 {
		errors = append(errors, "BCRYPT_COST must be between 10 and 14")
	}

	// Validate SMS configuration if enabled
	if cfg.SMS.ProviderDomain == "payamsms" {
		if cfg.SMS.SourceNumber == "" {
			errors = append(errors, "SMS_SOURCE_NUMBER is required for PayamSMS provider")
		}
		if cfg.PayamSMS.Username == "" {
			errors = append(errors, "PAYAM_SMS_USERNAME is required for PayamSMS provider")
		}
		if cfg.PayamSMS.Password == "" {
			errors = append(errors, "PAYAM_SMS_PASSWORD is required for PayamSMS provider")
		}
	} else if cfg.SMS.ProviderDomain != "mock" {
		if cfg.SMS.APIKey == "" {
			errors = append(errors, "SMS_API_KEY is required for SMS provider")
		}
		if cfg.SMS.SourceNumber == "" {
			errors = append(errors, "SMS_SOURCE_NUMBER is required for SMS provider")
		}
	}
	if cfg.Scheduler.CampaignExecutionEnabled && cfg.Scheduler.PayamBalanceMonitorEnabled && !cfg.MockExternal {
		if strings.TrimSpace(cfg.PayamSMS.RootAccessToken) == "" {
			errors = append(errors, "PAYAM_SMS_ROOT_ACCESS_TOKEN is required when PAYAM_BALANCE_MONITOR_ENABLED is true")
		}
		if strings.TrimSpace(cfg.PayamSMS.Username) == "" {
			errors = append(errors, "PAYAM_SMS_USERNAME is required when PAYAM_BALANCE_MONITOR_ENABLED is true")
		}
		if strings.TrimSpace(cfg.PayamSMS.Password) == "" {
			errors = append(errors, "PAYAM_SMS_PASSWORD is required when PAYAM_BALANCE_MONITOR_ENABLED is true")
		}
		if cfg.Scheduler.PayamBalanceMonitorThresholdTomans <= 0 ||
			cfg.Scheduler.PayamBalanceMonitorThresholdTomans > 922_337_203_685_477_580 {
			errors = append(errors, "PAYAM_BALANCE_MONITOR_THRESHOLD_TOMANS must be between 1 and 922337203685477580")
		}
	}
	if cfg.Scheduler.CampaignExecutionEnabled && cfg.Scheduler.CandooBalanceMonitorEnabled && !cfg.MockExternal {
		if strings.TrimSpace(cfg.CandooSMS.APIKey) == "" {
			errors = append(errors, "CANDOO_SMS_API_KEY is required when CANDOO_BALANCE_MONITOR_ENABLED is true")
		}
		if cfg.Scheduler.CandooBalanceMonitorThresholdTomans <= 0 ||
			cfg.Scheduler.CandooBalanceMonitorThresholdTomans > 922_337_203_685_477_580 {
			errors = append(errors, "CANDOO_BALANCE_MONITOR_THRESHOLD_TOMANS must be between 1 and 922337203685477580")
		}
	}
	for _, setting := range []struct {
		name  string
		value int
	}{
		{name: "SMS_CAMPAIGN_BATCH_SEND_CONCURRENCY", value: cfg.Scheduler.SMSCampaignBatchSendConcurrency},
		{name: "BALE_CAMPAIGN_BATCH_SEND_CONCURRENCY", value: cfg.Scheduler.BaleCampaignBatchSendConcurrency},
		{name: "RUBIKA_CAMPAIGN_BATCH_SEND_CONCURRENCY", value: cfg.Scheduler.RubikaCampaignBatchSendConcurrency},
		{name: "SPLUS_CAMPAIGN_BATCH_SEND_CONCURRENCY", value: cfg.Scheduler.SplusCampaignBatchSendConcurrency},
	} {
		if setting.value < 1 || setting.value > 5 {
			errors = append(errors, setting.name+" must be between 1 and 5")
		}
	}
	if (cfg.PersiaFavaSMS.Enabled || (cfg.Scheduler.CampaignExecutionEnabled && cfg.Scheduler.PersiaFavaBalanceMonitorEnabled)) && !cfg.MockExternal {
		if strings.TrimSpace(cfg.PersiaFavaSMS.APIKey) == "" {
			errors = append(errors, "PERSIAFAVA_SMS_API_KEY is required")
		}
		parsed, err := url.Parse(strings.TrimSpace(cfg.PersiaFavaSMS.BaseURL))
		if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
			errors = append(errors, "PERSIAFAVA_SMS_BASE_URL must be an HTTPS URL without credentials, query or fragment")
		}
		if cfg.PersiaFavaSMS.Timeout <= 0 || cfg.PersiaFavaSMS.MaxRequestsPerSecond <= 0 || cfg.PersiaFavaSMS.HTTPMaxAttempts <= 0 {
			errors = append(errors, "PersiaFava timeout, request rate and attempts must be positive")
		}
		if cfg.Scheduler.PersiaFavaBalanceMonitorEnabled && (cfg.Scheduler.PersiaFavaBalanceMonitorThresholdTomans <= 0 || cfg.Scheduler.PersiaFavaBalanceMonitorThresholdTomans > 922337203685477580) {
			errors = append(errors, "PERSIAFAVA_BALANCE_MONITOR_THRESHOLD_TOMANS is invalid")
		}
	}
	if cfg.CandooSMS.Enabled && !cfg.MockExternal {
		if strings.TrimSpace(cfg.CandooSMS.APIKey) == "" {
			errors = append(errors, "CANDOO_SMS_API_KEY is required when CANDOO_SMS_ENABLED is true")
		}
		if cfg.CandooSMS.MessageType < 0 || cfg.CandooSMS.MessageType > 4 {
			errors = append(errors, "CANDOO_SMS_MESSAGE_TYPE must be between 0 and 4")
		}
		if cfg.CandooSMS.RetryCount < 0 || cfg.CandooSMS.RetryCount > 10 {
			errors = append(errors, "CANDOO_SMS_RETRY_COUNT must be between 0 and 10")
		}
		if cfg.CandooSMS.ValidityPeriod < 0 || cfg.CandooSMS.ValidityPeriod > 172800 {
			errors = append(errors, "CANDOO_SMS_VALIDITY_PERIOD must be between 0 and 172800")
		}
		if cfg.CandooSMS.Timeout <= 0 {
			errors = append(errors, "CANDOO_SMS_TIMEOUT must be positive")
		}
		if cfg.CandooSMS.MaxRequestsPerSecond <= 0 {
			errors = append(errors, "CANDOO_SMS_MAX_REQUESTS_PER_SECOND must be positive")
		}
		if cfg.CandooSMS.HTTPMaxAttempts <= 0 {
			errors = append(errors, "CANDOO_SMS_HTTP_MAX_ATTEMPTS must be positive")
		}
		if len(cfg.CandooSMS.StatusCodeMap) == 0 {
			errors = append(errors, "CANDOO_SMS_STATUS_MAP is required when CANDOO_SMS_ENABLED is true")
		} else {
			hasTerminalStatus := false
			for code, mappedStatus := range cfg.CandooSMS.StatusCodeMap {
				if _, err := strconv.Atoi(strings.TrimSpace(code)); err != nil {
					errors = append(errors, fmt.Sprintf("CANDOO_SMS_STATUS_MAP has a non-integer Candoo status code %q", code))
					continue
				}
				switch models.SMSSendStatus(strings.ToLower(strings.TrimSpace(mappedStatus))) {
				case models.SMSSendStatusPending:
				case models.SMSSendStatusSuccessful, models.SMSSendStatusUnsuccessful:
					hasTerminalStatus = true
				default:
					errors = append(errors, fmt.Sprintf("CANDOO_SMS_STATUS_MAP maps code %q to invalid internal status %q", code, mappedStatus))
				}
			}
			if !hasTerminalStatus {
				errors = append(errors, "CANDOO_SMS_STATUS_MAP must include at least one successful or unsuccessful terminal mapping")
			}
		}
	}

	// Validate email configuration if enabled
	if cfg.Email.Host != "" {
		if cfg.Email.Username == "" {
			errors = append(errors, "EMAIL_USERNAME is required for email configuration")
		}
		if cfg.Email.Password == "" {
			errors = append(errors, "EMAIL_PASSWORD is required for email configuration")
		}
		if cfg.Email.FromEmail == "" {
			errors = append(errors, "EMAIL_FROM_EMAIL is required for email configuration")
		}
	}

	// Validate TLS configuration if enabled
	if cfg.Security.TLSEnabled {
		if cfg.Security.TLSCertFile == "" {
			errors = append(errors, "TLS_CERT_FILE is required when TLS is enabled")
		}
		if cfg.Security.TLSKeyFile == "" {
			errors = append(errors, "TLS_KEY_FILE is required when TLS is enabled")
		}
	}

	// Validate logging configuration
	if cfg.Logging.Level != "" {
		validLevels := []string{"debug", "info", "warn", "error"}
		valid := false
		for _, level := range validLevels {
			if cfg.Logging.Level == level {
				valid = true
				break
			}
		}
		if !valid {
			errors = append(errors, fmt.Sprintf("LOG_LEVEL must be one of: %v", validLevels))
		}
	}

	// Validate cache configuration if enabled
	if cfg.Cache.Enabled {
		if cfg.Cache.Provider == "redis" && cfg.Cache.RedisURL == "" {
			errors = append(errors, "CACHE_REDIS_URL is required when cache is enabled with redis provider")
		}
	}

	if cfg.Scheduler.TagTestPerformanceSchedulerEnabled {
		if cfg.Scheduler.TagTestPerformanceSchedulerInterval <= 0 {
			errors = append(errors, "TAG_TEST_PERFORMANCE_SCHEDULER_INTERVAL must be positive")
		}
		if cfg.Scheduler.TagTestPerformanceSchedulerBatchSize <= 0 {
			errors = append(errors, "TAG_TEST_PERFORMANCE_SCHEDULER_BATCH_SIZE must be positive")
		}
	}
	if cfg.Scheduler.BundleActionFileSchedulerEnabled {
		if cfg.Scheduler.BundleActionFileSchedulerInterval <= 0 {
			errors = append(errors, "BUNDLE_ACTION_FILE_SCHEDULER_INTERVAL must be positive")
		}
		if cfg.Scheduler.BundleActionFileSchedulerMaxParallelRuns <= 0 {
			errors = append(errors, "BUNDLE_ACTION_FILE_SCHEDULER_MAX_PARALLEL_RUNS must be positive")
		}
		if cfg.Scheduler.BundleActionFileSchedulerJobTimeout <= 0 {
			errors = append(errors, "BUNDLE_ACTION_FILE_SCHEDULER_JOB_TIMEOUT must be positive")
		}
		if cfg.Scheduler.BundleActionFileSchedulerLeaseDuration <= cfg.Scheduler.BundleActionFileSchedulerJobTimeout {
			errors = append(errors, "BUNDLE_ACTION_FILE_SCHEDULER_LEASE_DURATION must exceed BUNDLE_ACTION_FILE_SCHEDULER_JOB_TIMEOUT")
		}
	}
	if cfg.Scheduler.CampaignAudienceReportSchedulerEnabled {
		if cfg.Scheduler.CampaignAudienceReportSchedulerInterval <= 0 || cfg.Scheduler.CampaignAudienceReportJobTimeout <= 0 {
			errors = append(errors, "campaign audience report scheduler interval and job timeout must be positive")
		}
		if cfg.Scheduler.CampaignAudienceReportLeaseDuration <= cfg.Scheduler.CampaignAudienceReportJobTimeout {
			errors = append(errors, "CAMPAIGN_AUDIENCE_REPORT_LEASE_DURATION must exceed CAMPAIGN_AUDIENCE_REPORT_JOB_TIMEOUT")
		}
		if strings.TrimSpace(cfg.Scheduler.CampaignAudienceReportStorageRoot) == "" || cfg.Scheduler.CampaignAudienceReportMaxRows <= 0 ||
			cfg.Scheduler.CampaignAudienceReportMaxOutputBytes <= 0 ||
			cfg.Scheduler.CampaignAudienceReportMaxJobsPerCustomer <= 0 ||
			cfg.Scheduler.CampaignAudienceReportMaxParallelRuns <= 0 {
			errors = append(
				errors,
				"campaign audience report storage root, max rows, max output bytes, max jobs per customer, and max parallel runs must be positive",
			)
		}
	}
	if cfg.Scheduler.CampaignRefundReconciliationSchedulerEnabled {
		if cfg.Scheduler.CampaignRefundReconciliationPollInterval <= 0 {
			errors = append(errors, "CAMPAIGN_REFUND_RECONCILIATION_POLL_INTERVAL must be positive")
		}
		if cfg.Scheduler.CampaignRefundReconciliationEligibilityDelay <= 0 {
			errors = append(errors, "CAMPAIGN_REFUND_RECONCILIATION_ELIGIBILITY_DELAY must be positive")
		}
		if cfg.Scheduler.CampaignRefundReconciliationJobTimeout <= 0 {
			errors = append(errors, "CAMPAIGN_REFUND_RECONCILIATION_JOB_TIMEOUT must be positive")
		}
		if cfg.Scheduler.CampaignRefundReconciliationLeaseDuration <= cfg.Scheduler.CampaignRefundReconciliationJobTimeout {
			errors = append(
				errors,
				"CAMPAIGN_REFUND_RECONCILIATION_LEASE_DURATION must be greater than CAMPAIGN_REFUND_RECONCILIATION_JOB_TIMEOUT",
			)
		}
		if cfg.Scheduler.CampaignRefundReconciliationMaxParallelRuns <= 0 {
			errors = append(errors, "CAMPAIGN_REFUND_RECONCILIATION_MAX_PARALLEL_RUNS must be positive")
		}
		if cfg.Scheduler.CampaignRefundReconciliationDiscoveryBatchSize <= 0 {
			errors = append(errors, "CAMPAIGN_REFUND_RECONCILIATION_DISCOVERY_BATCH_SIZE must be positive")
		}
		if cfg.Scheduler.CampaignRefundReconciliationMaxAttempts <= 0 {
			errors = append(errors, "CAMPAIGN_REFUND_RECONCILIATION_MAX_ATTEMPTS must be positive")
		}
		if cfg.Scheduler.CampaignRefundReconciliationRetryBase <= 0 ||
			cfg.Scheduler.CampaignRefundReconciliationRetryMax < cfg.Scheduler.CampaignRefundReconciliationRetryBase {
			errors = append(errors, "CAMPAIGN_REFUND_RECONCILIATION retry durations must be positive and max must be at least base")
		}
	}
	if cfg.Scheduler.ClickRateSchedulerEnabled {
		if cfg.Scheduler.ClickRateSchedulerInterval <= 0 {
			errors = append(errors, "CLICK_RATE_SCHEDULER_INTERVAL must be positive")
		}
		if cfg.Scheduler.ClickRateSchedulerBatchSize <= 0 {
			errors = append(errors, "CLICK_RATE_SCHEDULER_BATCH_SIZE must be positive")
		}
		if cfg.Scheduler.ClickRateSchedulerMaxBatchesPerRun <= 0 {
			errors = append(errors, "CLICK_RATE_SCHEDULER_MAX_BATCHES_PER_RUN must be positive")
		}
		if cfg.Scheduler.ClickRateSchedulerJobTimeout <= 0 {
			errors = append(errors, "CLICK_RATE_SCHEDULER_JOB_TIMEOUT must be positive")
		}
	}
	if cfg.Scheduler.CampaignDeliveryRateMonitorEnabled || cfg.Scheduler.CampaignClickIntegrityMonitorEnabled {
		if cfg.Scheduler.CampaignMonitorLookbackDays <= 0 {
			errors = append(errors, "CAMPAIGN_MONITOR_LOOKBACK_DAYS must be positive")
		}
		if cfg.Scheduler.CampaignMonitorNotificationMaxAttempts <= 0 {
			errors = append(errors, "CAMPAIGN_MONITOR_NOTIFICATION_MAX_ATTEMPTS must be positive")
		}
		if cfg.Scheduler.CampaignMonitorNotificationRetryDelay <= 0 || cfg.Scheduler.CampaignMonitorJobTimeout <= 0 {
			errors = append(errors, "CAMPAIGN_MONITOR notification retry delay and job timeout must be positive")
		}
	}
	if cfg.Scheduler.CampaignDeliveryRateMonitorEnabled {
		if _, err := time.Parse("15:04", cfg.Scheduler.CampaignDeliveryRateMonitorSchedule); err != nil {
			errors = append(errors, "CAMPAIGN_DELIVERY_RATE_MONITOR_SCHEDULE must use HH:MM")
		}
		if cfg.Scheduler.CampaignDeliveryRateThreshold < 0 || cfg.Scheduler.CampaignDeliveryRateThreshold > 1 {
			errors = append(errors, "CAMPAIGN_DELIVERY_RATE_THRESHOLD must be between 0 and 1")
		}
	}
	if cfg.Scheduler.CampaignClickIntegrityMonitorEnabled {
		if _, err := time.Parse("15:04", cfg.Scheduler.CampaignClickIntegrityMonitorSchedule); err != nil {
			errors = append(errors, "CAMPAIGN_CLICK_INTEGRITY_MONITOR_SCHEDULE must use HH:MM")
		}
	}

	if _, err := utils.ParseHTTPProxy(cfg.IRHTTPSProxy); err != nil {
		errors = append(errors, fmt.Sprintf("IR_HTTPS_PROXY is invalid: %v", err))
	}
	if cfg.SmartTagEvaluation.OpenAI.HTTPProxy != nil {
		if _, err := utils.ParseHTTPProxy(*cfg.SmartTagEvaluation.OpenAI.HTTPProxy); err != nil {
			errors = append(errors, fmt.Sprintf("SMART_TAG_EVALUATION_OPENAI_HTTP_PROXY is invalid: %v", err))
		}
	}

	errors = append(errors, validateExternalShortLinkConfig(cfg.ExternalShortLink)...)
	errors = append(errors, validateBaleAdminConfig(cfg.BaleAdmin, cfg.MockExternal)...)

	if cfg.SmartTagEvaluation.Enabled {
		if cfg.SmartTagEvaluation.DailyLimitPerCustomer <= 0 {
			errors = append(errors, "SMART_TAG_EVALUATION_DAILY_LIMIT_PER_CUSTOMER must be positive")
		}
		if cfg.SmartTagEvaluation.OpenAI.Model == "" {
			errors = append(errors, "SMART_TAG_EVALUATION_OPENAI_MODEL is required when smart tag evaluation is enabled")
		}
		if cfg.SmartTagEvaluation.OpenAI.Timeout <= 0 {
			errors = append(errors, "SMART_TAG_EVALUATION_OPENAI_TIMEOUT must be positive")
		}
		if cfg.SmartTagEvaluation.OpenAI.MaxRetries < 0 {
			errors = append(errors, "SMART_TAG_EVALUATION_OPENAI_MAX_RETRIES must be zero or greater")
		}
		if cfg.SmartTagEvaluation.OpenAI.MaxRequestsPerMinute <= 0 {
			errors = append(errors, "SMART_TAG_EVALUATION_OPENAI_MAX_REQUESTS_PER_MINUTE must be positive")
		}
		if cfg.SmartTagEvaluation.Batching.TagBatchSize <= 0 {
			errors = append(errors, "SMART_TAG_EVALUATION_BATCHING_TAG_BATCH_SIZE must be positive")
		}
		if cfg.SmartTagEvaluation.Batching.MaxParallelBatches <= 0 {
			errors = append(errors, "SMART_TAG_EVALUATION_BATCHING_MAX_PARALLEL_BATCHES must be positive")
		}
		if cfg.SmartTagEvaluation.Validation.MaxMissingTagCount < 0 {
			errors = append(errors, "SMART_TAG_EVALUATION_VALIDATION_MAX_MISSING_TAG_COUNT must be zero or greater")
		}
		if cfg.SmartTagEvaluation.Scheduler.PollInterval <= 0 {
			errors = append(errors, "SMART_TAG_EVALUATION_SCHEDULER_POLL_INTERVAL must be positive")
		}
		if cfg.SmartTagEvaluation.Scheduler.MaxParallelRuns <= 0 {
			errors = append(errors, "SMART_TAG_EVALUATION_SCHEDULER_MAX_PARALLEL_RUNS must be positive")
		}
	}

	// System config is not optional and all must be parsed
	if cfg.System.SystemUserUUID == "" {
		errors = append(errors, "SYSTEM_USER_UUID is required")
	}
	if cfg.System.TaxUserUUID == "" {
		errors = append(errors, "TAX_USER_UUID is required")
	}
	if cfg.System.SystemUserMobile == "" {
		errors = append(errors, "SYSTEM_USER_MOBILE is required")
	}
	if cfg.System.TaxUserMobile == "" {
		errors = append(errors, "TAX_USER_MOBILE is required")
	}
	if cfg.System.SystemUserEmail == "" {
		errors = append(errors, "SYSTEM_USER_EMAIL is required")
	}
	if cfg.System.TaxUserEmail == "" {
		errors = append(errors, "TAX_USER_EMAIL is required")
	}
	if cfg.System.SystemWalletUUID == "" {
		errors = append(errors, "SYSTEM_WALLET_UUID is required")
	}
	if cfg.System.TaxWalletUUID == "" {
		errors = append(errors, "TAX_WALLET_UUID is required")
	}
	_, err := uuid.Parse(cfg.System.SystemUserUUID)
	if err != nil {
		errors = append(errors, "SYSTEM_USER_UUID is invalid")
	}
	_, err = uuid.Parse(cfg.System.TaxUserUUID)
	if err != nil {
		errors = append(errors, "TAX_USER_UUID is invalid")
	}
	_, err = uuid.Parse(cfg.System.SystemWalletUUID)
	if err != nil {
		errors = append(errors, "SYSTEM_WALLET_UUID is invalid")
	}
	_, err = uuid.Parse(cfg.System.TaxWalletUUID)
	if err != nil {
		errors = append(errors, "TAX_WALLET_UUID is invalid")
	}
	if cfg.System.SystemShebaNumber == "" {
		errors = append(errors, "SYSTEM_SHEBA_NUMBER is required")
	}
	_, err = utils.ValidateShebaNumber(&cfg.System.SystemShebaNumber)
	if err != nil {
		errors = append(errors, "SYSTEM_SHEBA_NUMBER is invalid")
	}

	if !cfg.MockExternal {
		errors = append(errors, validateCryptoConfig(cfg.Crypto)...)
	}

	// Return validation errors if any
	if len(errors) > 0 {
		return fmt.Errorf("configuration validation failed: %s", strings.Join(errors, "; "))
	}

	return nil
}

func validateCryptoConfig(cfg CryptoConfig) []string {
	if !cfg.Enabled {
		return nil
	}

	var errors []string
	if cfg.DefaultPlatform != "oxapay" {
		errors = append(errors, "CRYPTO_DEFAULT_PLATFORM must be oxapay")
	}
	if cfg.DefaultPlatform == "oxapay" {
		if cfg.Oxapay.BaseURL == "" {
			errors = append(errors, "OXA_BASE_URL is required when oxapay is default platform")
		}
		if cfg.Oxapay.APIKey == "" {
			errors = append(errors, "OXA_API_KEY is required when oxapay is default platform")
		}
	}
	return errors
}

func validateExternalShortLinkConfig(cfg ExternalShortLinkConfig) []string {
	if !cfg.Enabled {
		return nil
	}
	var errors []string
	if cfg.Mock {
		if cfg.MappingSyncInterval <= 0 || cfg.ClickSyncInterval <= 0 || cfg.MappingBatchSize <= 0 || cfg.ClickPageSize <= 0 || cfg.MaxClickPagesPerRun <= 0 {
			return []string{"mock external short-link sync intervals and batch sizes must be positive"}
		}
		return nil
	}
	baseURL := strings.TrimSpace(cfg.BaseURL)
	if baseURL == "" {
		errors = append(errors, "EXTERNAL_SHORTLINK_BASE_URL is required when external short links are enabled")
	} else {
		parsed, err := url.Parse(baseURL)
		validScheme := err == nil && (parsed.Scheme == "https" || (cfg.AllowInsecureHTTP && parsed.Scheme == "http"))
		if !validScheme || parsed.Hostname() == "" || parsed.User != nil ||
			(parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.Fragment != "" {
			errors = append(errors, "EXTERNAL_SHORTLINK_BASE_URL must be an origin URL using HTTPS")
		}
	}
	if !isURLSafeExternalShortLinkToken(cfg.APIToken) {
		errors = append(errors, "EXTERNAL_SHORTLINK_API_TOKEN must be a URL-safe secret with at least 32 characters")
	}
	if (cfg.ClientCertFile == "") != (cfg.ClientKeyFile == "") {
		errors = append(errors, "EXTERNAL_SHORTLINK_CLIENT_CERT_FILE and CLIENT_KEY_FILE must be configured together")
	}
	if cfg.RequestTimeout <= 0 || cfg.MappingSyncInterval <= 0 || cfg.ClickSyncInterval <= 0 {
		errors = append(errors, "external short-link timeouts and intervals must be positive")
	}
	if cfg.MappingBatchSize <= 0 || cfg.MappingBatchSize > 500 {
		errors = append(errors, "EXTERNAL_SHORTLINK_MAPPING_BATCH_SIZE must be between 1 and 500")
	}
	if cfg.MappingParallelism <= 0 || cfg.MappingParallelism > 8 {
		errors = append(errors, "EXTERNAL_SHORTLINK_MAPPING_PARALLELISM must be between 1 and 8")
	}
	if cfg.ClickPageSize <= 0 || cfg.ClickPageSize > 2000 {
		errors = append(errors, "EXTERNAL_SHORTLINK_CLICK_PAGE_SIZE must be between 1 and 2000")
	}
	if cfg.MaxClickPagesPerRun <= 0 {
		errors = append(errors, "EXTERNAL_SHORTLINK_MAX_CLICK_PAGES_PER_RUN must be positive")
	}
	return errors
}

func validateBaleAdminConfig(cfg BaleAdminConfig, mockExternal bool) []string {
	if !cfg.Enabled {
		return nil
	}
	var errors []string
	if cfg.Timeout <= 0 {
		errors = append(errors, "BALE_ADMIN_TIMEOUT must be positive")
	}
	baseURL := strings.TrimSpace(cfg.BaseURL)
	if baseURL == "" {
		errors = append(errors, "BALE_ADMIN_BASE_URL is required when BALE_ADMIN_ENABLED is true")
	} else if parsed, err := url.Parse(baseURL); err != nil ||
		parsed.Scheme != "https" ||
		parsed.Hostname() == "" ||
		parsed.User != nil ||
		(parsed.Path != "" && parsed.Path != "/") ||
		parsed.RawQuery != "" ||
		parsed.Fragment != "" {
		errors = append(errors, "BALE_ADMIN_BASE_URL must be an origin URL using HTTPS")
	}
	if !mockExternal || cfg.ForceLive {
		if strings.TrimSpace(cfg.BotToken) == "" {
			errors = append(errors, "BALE_ADMIN_BOT_TOKEN is required when BALE_ADMIN_ENABLED is true")
		}
		if strings.TrimSpace(cfg.ChatID) == "" {
			errors = append(errors, "BALE_ADMIN_CHAT_ID is required when BALE_ADMIN_ENABLED is true")
		}
	}
	return errors
}

func isURLSafeExternalShortLinkToken(token string) bool {
	if len(token) < 32 {
		return false
	}
	for _, character := range token {
		if (character >= 'a' && character <= 'z') ||
			(character >= 'A' && character <= 'Z') ||
			(character >= '0' && character <= '9') ||
			character == '.' || character == '_' || character == '~' || character == '-' {
			continue
		}
		return false
	}
	return true
}
