package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Campaign review policy profiles. A template manifest documents the shape
// without enabling review, a development manifest is valid only against mocked
// external services, and a production manifest carries the real immutable
// bundle.
const (
	CampaignReviewProfileTemplate    = "template"
	CampaignReviewProfileDevelopment = "development"
	CampaignReviewProfileProduction  = "production"

	// CampaignReviewTrackingPlaceholder is the only supported tracking
	// placeholder syntax.
	CampaignReviewTrackingPlaceholder = "{uid}"
)

// CampaignReviewPolicy is the parsed and normalized campaign review policy
// manifest. Phrases holds the effective prohibited phrase list.
type CampaignReviewPolicy struct {
	Version                         string                                `json:"version"`
	Profile                         string                                `json:"profile"`
	RegularExemptAccountUUIDs       []string                              `json:"regular_exempt_account_uuids"`
	Coefficient15ExemptAccountUUIDs []string                              `json:"coefficient_1_5_exempt_account_uuids"`
	AuthorizedShortenerHosts        []string                              `json:"authorized_shortener_hosts"`
	Tracking                        CampaignReviewTrackingPolicy          `json:"tracking"`
	ProhibitedPhrases               CampaignReviewProhibitedPhrasesPolicy `json:"prohibited_phrases"`
	BrandDomains                    map[string][]string                   `json:"brand_domains"`

	SourcePath     string   `json:"-"`
	PhraseFilePath string   `json:"-"`
	Phrases        []string `json:"-"`
}

// CampaignReviewTrackingPolicy describes where the tracking placeholder may
// appear in a destination URL.
type CampaignReviewTrackingPolicy struct {
	Placeholder       string   `json:"placeholder"`
	AllowedComponents []string `json:"allowed_components"`
}

// CampaignReviewProhibitedPhrasesPolicy identifies the installed phrase list.
type CampaignReviewProhibitedPhrasesPolicy struct {
	File    string `json:"file"`
	Version string `json:"version"`
}

// LoadCampaignReviewPolicy reads, validates and normalizes a campaign review
// policy manifest. Relative phrase paths resolve from the manifest's directory.
func LoadCampaignReviewPolicy(path string) (*CampaignReviewPolicy, error) {
	manifestPath := strings.TrimSpace(path)
	if manifestPath == "" {
		return nil, errors.New("campaign review policy file path is empty")
	}

	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, fmt.Errorf("read campaign review policy %q: %w", manifestPath, err)
	}

	policy := &CampaignReviewPolicy{}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(policy); err != nil {
		return nil, fmt.Errorf("parse campaign review policy %q: %w", manifestPath, err)
	}
	if err := ensureCampaignReviewJSONEOF(decoder); err != nil {
		return nil, fmt.Errorf("parse campaign review policy %q: %w", manifestPath, err)
	}

	policy.SourcePath = manifestPath
	if err := policy.validateAndNormalize(); err != nil {
		return nil, fmt.Errorf("campaign review policy %q: %w", manifestPath, err)
	}

	if policy.Profile != CampaignReviewProfileTemplate {
		policy.PhraseFilePath = policy.prohibitedPhrasePath()
		phraseContent, err := os.ReadFile(policy.PhraseFilePath)
		if err != nil {
			return nil, fmt.Errorf("campaign review policy %q: read prohibited phrases %q: %w", manifestPath, policy.PhraseFilePath, err)
		}
		phrases, err := parseCampaignReviewProhibitedPhrases(policy.PhraseFilePath, phraseContent)
		if err != nil {
			return nil, fmt.Errorf("campaign review policy %q: %w", manifestPath, err)
		}
		policy.Phrases = phrases
	}

	return policy, nil
}

func ensureCampaignReviewJSONEOF(decoder *json.Decoder) error {
	var trailing json.RawMessage
	err := decoder.Decode(&trailing)
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err == nil {
		return errors.New("manifest contains more than one JSON value")
	}
	return err
}

func (policy *CampaignReviewPolicy) validateAndNormalize() error {
	policy.Version = strings.TrimSpace(policy.Version)
	policy.Profile = strings.ToLower(strings.TrimSpace(policy.Profile))

	if policy.Version == "" {
		return errors.New("version is required")
	}
	switch policy.Profile {
	case CampaignReviewProfileTemplate, CampaignReviewProfileDevelopment, CampaignReviewProfileProduction:
	default:
		return fmt.Errorf("profile %q must be template, development or production", policy.Profile)
	}

	template := policy.Profile == CampaignReviewProfileTemplate
	if !template && strings.Contains(policy.Version, "REPLACE_ME") {
		return errors.New("version contains unresolved REPLACE_ME")
	}

	hosts, err := normalizeCampaignReviewShortenerHosts(policy.AuthorizedShortenerHosts, policy.Profile == CampaignReviewProfileDevelopment)
	if err != nil {
		return err
	}
	if !template && len(hosts) == 0 {
		return errors.New("authorized_shortener_hosts must not be empty")
	}
	policy.AuthorizedShortenerHosts = hosts

	if err := policy.validateTracking(); err != nil {
		return err
	}
	if err := policy.validateProhibitedPhrases(); err != nil {
		return err
	}

	if template {
		if len(policy.RegularExemptAccountUUIDs) != 0 || len(policy.Coefficient15ExemptAccountUUIDs) != 0 {
			return errors.New("the template profile must keep both exempt account UUID lists empty")
		}
	} else {
		regular, err := normalizeCampaignReviewUUIDs("regular_exempt_account_uuids", policy.RegularExemptAccountUUIDs)
		if err != nil {
			return err
		}
		coefficient, err := normalizeCampaignReviewUUIDs("coefficient_1_5_exempt_account_uuids", policy.Coefficient15ExemptAccountUUIDs)
		if err != nil {
			return err
		}
		policy.RegularExemptAccountUUIDs = regular
		policy.Coefficient15ExemptAccountUUIDs = coefficient

		if policy.Profile == CampaignReviewProfileProduction {
			if len(regular) == 0 {
				return errors.New("regular_exempt_account_uuids must not be empty for the production profile")
			}
			if len(coefficient) == 0 {
				return errors.New("coefficient_1_5_exempt_account_uuids must not be empty for the production profile")
			}
		}
	}

	brands, err := normalizeCampaignReviewBrandDomains(policy.BrandDomains)
	if err != nil {
		return err
	}
	policy.BrandDomains = brands

	return nil
}

func (policy *CampaignReviewPolicy) validateTracking() error {
	placeholder := strings.TrimSpace(policy.Tracking.Placeholder)
	if placeholder != CampaignReviewTrackingPlaceholder {
		return fmt.Errorf("tracking.placeholder must be the literal %q", CampaignReviewTrackingPlaceholder)
	}
	policy.Tracking.Placeholder = placeholder

	components := make([]string, 0, len(policy.Tracking.AllowedComponents))
	seen := make(map[string]struct{}, len(policy.Tracking.AllowedComponents))
	for index, raw := range policy.Tracking.AllowedComponents {
		component := strings.TrimSpace(raw)
		switch component {
		case "path", "query_value":
		default:
			return fmt.Errorf("tracking.allowed_components[%d] %q must be path or query_value", index, raw)
		}
		if _, duplicate := seen[component]; duplicate {
			return fmt.Errorf("tracking.allowed_components[%d] duplicates %q", index, component)
		}
		seen[component] = struct{}{}
		components = append(components, component)
	}
	if len(components) == 0 {
		return errors.New("tracking.allowed_components must not be empty")
	}
	policy.Tracking.AllowedComponents = components

	return nil
}

func (policy *CampaignReviewPolicy) validateProhibitedPhrases() error {
	policy.ProhibitedPhrases.File = strings.TrimSpace(policy.ProhibitedPhrases.File)
	policy.ProhibitedPhrases.Version = strings.TrimSpace(policy.ProhibitedPhrases.Version)

	if policy.ProhibitedPhrases.File == "" {
		return errors.New("prohibited_phrases.file is required")
	}
	if policy.ProhibitedPhrases.Version == "" {
		return errors.New("prohibited_phrases.version is required")
	}
	if policy.Profile != CampaignReviewProfileTemplate &&
		strings.Contains(policy.ProhibitedPhrases.Version, "REPLACE_ME") {
		return errors.New("prohibited_phrases.version contains unresolved REPLACE_ME")
	}

	return nil
}

func (policy *CampaignReviewPolicy) prohibitedPhrasePath() string {
	if filepath.IsAbs(policy.ProhibitedPhrases.File) {
		return filepath.Clean(policy.ProhibitedPhrases.File)
	}
	return filepath.Join(filepath.Dir(policy.SourcePath), policy.ProhibitedPhrases.File)
}

func normalizeCampaignReviewHosts(field string, values []string) ([]string, error) {
	return normalizeCampaignReviewHostsWithIPs(field, values, false)
}

func normalizeCampaignReviewShortenerHosts(values []string, allowIPs bool) ([]string, error) {
	return normalizeCampaignReviewHostsWithIPs("authorized_shortener_hosts", values, allowIPs)
}

func normalizeCampaignReviewHostsWithIPs(field string, values []string, allowIPs bool) ([]string, error) {
	hosts := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for index, raw := range values {
		host, err := normalizeCampaignReviewHost(raw)
		if ip := net.ParseIP(strings.TrimSpace(raw)); allowIPs && ip != nil && ip.To4() != nil && !strings.Contains(raw, ":") {
			host, err = ip.To4().String(), nil
		}
		if err != nil {
			return nil, fmt.Errorf("%s[%d]: %w", field, index, err)
		}
		if _, duplicate := seen[host]; duplicate {
			return nil, fmt.Errorf("%s[%d] duplicates %q", field, index, host)
		}
		seen[host] = struct{}{}
		hosts = append(hosts, host)
	}
	return hosts, nil
}

func normalizeCampaignReviewHost(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", errors.New("hostname must not be empty")
	}
	if strings.Contains(value, "REPLACE_ME") {
		return "", errors.New("hostname contains unresolved REPLACE_ME")
	}
	if strings.ContainsAny(value, "/:@?#[]{}()\\ \t\r\n") {
		return "", fmt.Errorf("hostname %q must contain only a bare hostname without a scheme, port or path", raw)
	}
	if net.ParseIP(value) != nil {
		return "", fmt.Errorf("hostname %q must be a DNS hostname, not an IP address", raw)
	}

	host := strings.ToLower(strings.TrimSuffix(value, "."))
	if len(host) > 253 {
		return "", fmt.Errorf("hostname %q is too long", raw)
	}
	if !strings.Contains(host, ".") {
		return "", fmt.Errorf("hostname %q must be fully qualified", raw)
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 {
			return "", fmt.Errorf("hostname %q contains an invalid label", raw)
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return "", fmt.Errorf("hostname %q contains a label with a leading or trailing hyphen", raw)
		}
		for _, char := range label {
			if (char < 'a' || char > 'z') && (char < '0' || char > '9') && char != '-' {
				return "", fmt.Errorf("hostname %q contains an unsupported character", raw)
			}
		}
	}

	return host, nil
}

func normalizeCampaignReviewUUIDs(field string, values []string) ([]string, error) {
	normalized := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for index, raw := range values {
		value := strings.TrimSpace(raw)
		if strings.Contains(value, "REPLACE_ME") {
			return nil, fmt.Errorf("%s[%d] contains unresolved REPLACE_ME", field, index)
		}
		parsed, err := uuid.Parse(value)
		if err != nil || parsed.Version() != 4 {
			return nil, fmt.Errorf("%s[%d] %q must be a version 4 UUID", field, index, raw)
		}
		canonical := parsed.String()
		if _, duplicate := seen[canonical]; duplicate {
			return nil, fmt.Errorf("%s[%d] duplicates %q", field, index, canonical)
		}
		seen[canonical] = struct{}{}
		normalized = append(normalized, canonical)
	}
	return normalized, nil
}

func normalizeCampaignReviewBrandDomains(brands map[string][]string) (map[string][]string, error) {
	normalized := make(map[string][]string, len(brands))
	seenBrands := make(map[string]struct{}, len(brands))
	for brand, domains := range brands {
		name := strings.ToLower(strings.TrimSpace(brand))
		if name == "" {
			return nil, errors.New("brand_domains contains an empty brand name")
		}
		if strings.Contains(name, "REPLACE_ME") {
			return nil, fmt.Errorf("brand_domains brand %q contains unresolved REPLACE_ME", brand)
		}
		if _, duplicate := seenBrands[name]; duplicate {
			return nil, fmt.Errorf("brand_domains contains duplicate brand %q after normalization", name)
		}
		seenBrands[name] = struct{}{}
		if len(domains) == 0 {
			return nil, fmt.Errorf("brand_domains brand %q must list at least one hostname", name)
		}
		hosts, err := normalizeCampaignReviewHosts("brand_domains."+name, domains)
		if err != nil {
			return nil, err
		}
		normalized[name] = hosts
	}
	return normalized, nil
}

// parseCampaignReviewProhibitedPhrases splits a UTF-8 phrase file on newlines
// and commas, trims every entry and removes one leading '!'. Blank lines are
// separators; every other empty segment is reported with its file and line so
// corrupted lists are never silently shortened.
func parseCampaignReviewProhibitedPhrases(path string, content []byte) ([]string, error) {
	offset := 0
	for offset < len(content) {
		runeValue, size := utf8.DecodeRune(content[offset:])
		if runeValue == utf8.RuneError && size == 1 {
			line := 1 + bytes.Count(content[:offset], []byte{'\n'})
			return nil, fmt.Errorf("%s:%d: prohibited phrase file is not valid UTF-8", path, line)
		}
		offset += size
	}
	if index := bytes.IndexByte(content, 0); index >= 0 {
		line := 1 + bytes.Count(content[:index], []byte{'\n'})
		return nil, fmt.Errorf("%s:%d: prohibited phrase file contains a NUL byte", path, line)
	}

	text := strings.ReplaceAll(string(content), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")

	phrases := make([]string, 0)
	seen := make(map[string]struct{})
	for index, line := range strings.Split(text, "\n") {
		lineNumber := index + 1
		if strings.TrimSpace(line) == "" {
			continue
		}
		for _, segment := range strings.Split(line, ",") {
			phrase := strings.TrimSpace(segment)
			if phrase == "" {
				return nil, fmt.Errorf("%s:%d: prohibited phrase entry is empty", path, lineNumber)
			}
			if strings.HasPrefix(phrase, "!") {
				phrase = strings.TrimSpace(phrase[1:])
				if phrase == "" {
					return nil, fmt.Errorf("%s:%d: prohibited phrase entry is empty after removing '!'", path, lineNumber)
				}
			}
			if _, duplicate := seen[phrase]; duplicate {
				continue
			}
			seen[phrase] = struct{}{}
			phrases = append(phrases, phrase)
		}
	}
	if len(phrases) == 0 {
		return nil, fmt.Errorf("%s: prohibited phrase file contains no phrases", path)
	}

	return phrases, nil
}

// ValidateCampaignReviewPolicyEnvironment rejects policy profiles that cannot
// run in the selected environment. It is called only when an enforcement gate
// is enabled, so template files remain loadable for documentation.
func ValidateCampaignReviewPolicyEnvironment(policy *CampaignReviewPolicy, environment string, mockExternal bool) error {
	if policy == nil {
		return errors.New("campaign review policy is not loaded")
	}
	environment = strings.ToLower(strings.TrimSpace(environment))
	switch policy.Profile {
	case CampaignReviewProfileTemplate:
		return fmt.Errorf("campaign review policy %q uses the template profile and cannot enable review", policy.SourcePath)
	case CampaignReviewProfileDevelopment:
		if environment == "production" {
			return fmt.Errorf("campaign review development fixture policy %q is not allowed in production", policy.SourcePath)
		}
		if !mockExternal {
			return fmt.Errorf("campaign review policy %q uses the development profile but external services are live", policy.SourcePath)
		}
	case CampaignReviewProfileProduction:
		if mockExternal {
			return fmt.Errorf("campaign review policy %q uses the production profile but external services are mocked", policy.SourcePath)
		}
		if environment != "production" {
			return fmt.Errorf("campaign review policy %q uses the production profile but APP_ENV is %q", policy.SourcePath, environment)
		}
	default:
		return fmt.Errorf("campaign review policy %q has unsupported profile %q", policy.SourcePath, policy.Profile)
	}
	return nil
}
