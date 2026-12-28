package services

import (
	"context"
	"math"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/amirphl/Yamata-no-Orochi/config"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"golang.org/x/text/unicode/norm"
)

// CampaignRatingEngine produces the algorithmic campaign review decision.
type CampaignRatingEngine interface {
	Evaluate(ctx context.Context, input models.CampaignReviewInput) (models.CampaignReviewAlgorithmicResult, error)
}

// DeterministicCampaignRatingEngine evaluates only code-owned review rules.
type DeterministicCampaignRatingEngine struct{ policy *config.CampaignReviewPolicy }

func NewDeterministicCampaignRatingEngine(policy *config.CampaignReviewPolicy) CampaignRatingEngine {
	return &DeterministicCampaignRatingEngine{policy: policy}
}

var reviewURLPattern = regexp.MustCompile(`(?i)(?:[a-z][a-z0-9+.-]*://[^\s<>]+|(?:(?:[0-9]{1,3}\.){3}[0-9]{1,3}|[\pL\pN][\pL\pN\pM_.-]*\.[\pL][\pL\pN\pM_-]*(?:\.[\pL\pN\pM_-]+)*)(?::[0-9]+)?(?:[/?#][^\s<>]*)?)`)

func (e *DeterministicCampaignRatingEngine) Evaluate(_ context.Context, in models.CampaignReviewInput) (models.CampaignReviewAlgorithmicResult, error) {
	result := models.CampaignReviewAlgorithmicResult{DeterministicComplete: len(in.PreparationDiagnostics) == 0}
	result.Diagnostics = append(result.Diagnostics, in.PreparationDiagnostics...)
	policyUsable := e.policy != nil && strings.TrimSpace(e.policy.Version) != "" && (e.policy.Profile == config.CampaignReviewProfileDevelopment || e.policy.Profile == config.CampaignReviewProfileProduction)
	if !policyUsable {
		result.DeterministicComplete = false
		result.Diagnostics = append(result.Diagnostics, models.CampaignReviewStageError{Code: "POLICY_UNAVAILABLE", Message: "Campaign review policy is unavailable or unusable"})
	} else if in.PolicyVersion != e.policy.Version {
		result.DeterministicComplete = false
		result.Diagnostics = append(result.Diagnostics, models.CampaignReviewStageError{Code: "POLICY_VERSION_MISMATCH", Message: "Frozen policy version is missing or does not match"})
	}
	immediate := false
	add := func(code, status, description, evidence string, points int) {
		c := models.CampaignReviewCriterion{Code: code, Source: "code", Status: status, Description: description, Evidence: evidence}
		if status == "matched" {
			c.Points = points
			result.Points += points
			if strings.HasPrefix(code, "R") {
				immediate = true
			}
		}
		if status == "unavailable" {
			result.DeterministicComplete = false
			result.Diagnostics = append(result.Diagnostics, models.CampaignReviewStageError{Code: code + "_UNAVAILABLE", Message: description})
		}
		result.Criteria = append(result.Criteria, c)
	}
	rules := deterministicReviewRules{input: in, policy: e.policy, policyUsable: policyUsable}
	add("R01", rules.evaluateR01(), "Account is outside the general exemption list", "", 0)
	add("R02", rules.evaluateR02(), "SMS line factor is 1.5 without an exemption", "", 0)
	add("R03", rules.evaluateR03(), "Schedule is missing or outside permitted hours", "", 0)
	add("R04", rules.evaluateR04(), "Recipient count exceeds 100,000", "", 0)
	add("R05", rules.evaluateR05(), "Rendered message must contain exactly one authorized shortener URL", "", 0)
	add("R06", rules.evaluateR06(), "Destination must contain the literal tracking placeholder in path or query value", "", 0)
	add("R07", rules.evaluateR07(), "SMS has at least four parts", "", 0)
	add("R08", rules.evaluateR08(), "Platform is a messenger", "", 0)
	add("R09", rules.evaluateR09(), "Targeting is not smart targeting", "", 0)
	add("R10", rules.evaluateR10(), "Effective billed segment factor exceeds one", "", 0)
	phraseStatus, phraseEvidence := rules.evaluateR11()
	add("R11", phraseStatus, "Rendered message contains a prohibited phrase", phraseEvidence, 0)
	add("S01", rules.evaluateS01(), "Recipient count scoring band", "", 1)
	add("S02", rules.evaluateS02(), "Recipient count scoring band", "", 2)
	add("S05", rules.evaluateS05(), "SMS has three parts", "", 2)
	result.AIEligible = !immediate && result.Points < 3
	switch {
	case !result.AIEligible:
		result.Decision = models.ReviewSuspicious
	case !result.DeterministicComplete:
		result.Decision = models.ReviewUnconfigured
	default:
		result.Decision = models.ReviewPass
	}
	result.Classification = result.Decision.Classification()
	if !result.AIEligible {
		var reasons []string
		for _, c := range result.Criteria {
			if c.Status == "matched" {
				reasons = append(reasons, c.Code+": "+c.Description)
			}
		}
		result.Explanation = strings.Join(reasons, "; ")
	} else if !result.DeterministicComplete {
		result.Explanation = "Required deterministic facts or policy are unavailable"
	}
	return result, nil
}

type deterministicReviewRules struct {
	input        models.CampaignReviewInput
	policy       *config.CampaignReviewPolicy
	policyUsable bool
}

func (r deterministicReviewRules) optional() string {
	if r.input.ReviewType == "preview" {
		return "not_applicable"
	}
	if r.input.ReviewType != "regular" {
		return "unavailable"
	}
	return ""
}

func reviewRuleStatus(match bool) string {
	if match {
		return "matched"
	}
	return "clear"
}

func reviewContains(values []string, value string) bool {
	for _, v := range values {
		if strings.EqualFold(v, value) {
			return true
		}
	}
	return false
}

func (r deterministicReviewRules) evaluateR01() string {
	s := r.optional()
	if s == "" {
		if !r.policyUsable || r.policy.RegularExemptAccountUUIDs == nil || r.input.AccountUUID == "" {
			s = "unavailable"
		} else {
			s = reviewRuleStatus(!reviewContains(r.policy.RegularExemptAccountUUIDs, r.input.AccountUUID))
		}
	}
	return s
}

func (r deterministicReviewRules) evaluateR02() string {
	s := "clear"
	if !models.IsValidCampaignPlatform(r.input.Platform) {
		s = "unavailable"
	} else if r.input.Platform != models.CampaignPlatformSMS {
		s = "not_applicable"
	} else if !reviewValidFactor(r.input.LinePriceFactor) {
		s = "unavailable"
	} else if *r.input.LinePriceFactor == 1.5 {
		if !r.policyUsable || r.policy.Coefficient15ExemptAccountUUIDs == nil || r.input.AccountUUID == "" {
			s = "unavailable"
		} else {
			s = reviewRuleStatus(!reviewContains(r.policy.Coefficient15ExemptAccountUUIDs, r.input.AccountUUID))
		}
	}
	return s
}

func (r deterministicReviewRules) evaluateR03() string {
	s := r.optional()
	if s == "" {
		if r.input.ScheduleAt == nil {
			s = "matched"
		} else {
			loc, err := time.LoadLocation("Asia/Tehran")
			if err != nil {
				s = "unavailable"
			} else {
				t := r.input.ScheduleAt.In(loc)
				seconds := t.Hour()*3600 + t.Minute()*60 + t.Second()
				s = reviewRuleStatus(seconds < 36000 || seconds > 75600 || seconds == 75600 && t.Nanosecond() > 0)
			}
		}
	}
	return s
}

func (r deterministicReviewRules) evaluateR04() string {
	s := r.optional()
	if s == "" {
		if r.input.NumAudience == nil {
			s = "unavailable"
		} else {
			s = reviewRuleStatus(*r.input.NumAudience > 100000)
		}
	}
	return s
}

func (r deterministicReviewRules) evaluateR05() string {
	s := "unavailable"
	if r.input.RenderedBody != nil {
		links := reviewURLs(*r.input.RenderedBody)
		if r.input.ReviewType == "preview" && len(links) == 0 {
			s = "not_applicable"
		} else if len(links) != 1 || strings.Count(links[0], "://") > 1 {
			s = "matched"
		} else if r.policyUsable && len(r.policy.AuthorizedShortenerHosts) > 0 {
			raw := links[0]
			if !strings.Contains(raw, "://") {
				raw = "https://" + raw
			}
			u, err := url.Parse(raw)
			s = reviewRuleStatus(err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || !reviewContains(r.policy.AuthorizedShortenerHosts, u.Hostname()))
		}
	}
	if r.input.RenderedBody == nil && r.input.PartialRenderedBody != nil {
		links := reviewKnownURLs(*r.input.PartialRenderedBody)
		if len(links) > 1 {
			s = "matched"
		}
		for _, link := range links {
			if strings.Count(link, "://") > 1 {
				s = "matched"
				break
			}
			if r.policyUsable && len(r.policy.AuthorizedShortenerHosts) > 0 {
				raw := link
				if !strings.Contains(raw, "://") {
					raw = "https://" + raw
				}
				u, err := url.Parse(raw)
				if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || !reviewContains(r.policy.AuthorizedShortenerHosts, u.Hostname()) {
					s = "matched"
					break
				}
			}
		}
	}
	return s
}

func (r deterministicReviewRules) evaluateR06() string {
	s := "unavailable"
	if r.input.DestinationTemplate != nil {
		if strings.TrimSpace(*r.input.DestinationTemplate) == "" {
			if r.input.ReviewType == "preview" {
				s = "not_applicable"
			} else {
				s = "matched"
			}
		} else if r.policyUsable && len(r.policy.Tracking.AllowedComponents) > 0 {
			s = reviewRuleStatus(!reviewTrackingValid(*r.input.DestinationTemplate, r.policy.Tracking.AllowedComponents))
		}
	} else if r.input.ReviewType == "preview" {
		s = "not_applicable"
	}
	return s
}

func (r deterministicReviewRules) evaluateR07() string {
	s := "unavailable"
	if models.IsValidCampaignPlatform(r.input.Platform) {
		if r.input.Platform != models.CampaignPlatformSMS {
			s = "not_applicable"
		} else if r.input.PartCount != nil && *r.input.PartCount > 0 {
			s = reviewRuleStatus(*r.input.PartCount >= 4)
		}
	}
	return s
}

func (r deterministicReviewRules) evaluateR08() string {
	s := "unavailable"
	if models.IsValidCampaignPlatform(r.input.Platform) {
		s = reviewRuleStatus(r.input.Platform == models.CampaignPlatformBale || r.input.Platform == models.CampaignPlatformRubika || r.input.Platform == models.CampaignPlatformSPlus)
	}
	return s
}

func (r deterministicReviewRules) evaluateR09() string {
	s := r.optional()
	if s == "" {
		if r.input.TargetingMethod == "" {
			s = "unavailable"
		} else {
			s = reviewRuleStatus(r.input.TargetingMethod != models.CampaignAudienceTargetingSmart)
		}
	}
	return s
}

func (r deterministicReviewRules) evaluateR10() string {
	s := "unavailable"
	if reviewValidFactor(r.input.SegmentFactor) {
		s = reviewRuleStatus(*r.input.SegmentFactor > 1)
	}
	return s
}

func (r deterministicReviewRules) evaluateR11() (string, string) {
	s := "unavailable"
	evidence := ""
	if r.policyUsable && len(r.policy.Phrases) > 0 {
		text := r.input.RenderedBody
		if text == nil {
			text = r.input.PartialRenderedBody
		} else {
			s = "clear"
		}
		if text != nil {
			for _, phrase := range r.policy.Phrases {
				if reviewPhraseMatches(*text, phrase) {
					s = "matched"
					evidence = phrase
					break
				}
			}
		}
	}
	return s, evidence
}

func (r deterministicReviewRules) evaluateS01() string {
	s := r.optional()
	if s != "" {
		return s
	}
	if r.input.NumAudience == nil {
		return "unavailable"
	}
	return reviewRuleStatus(*r.input.NumAudience >= 30000 && *r.input.NumAudience <= 59999)
}

func (r deterministicReviewRules) evaluateS02() string {
	s := r.optional()
	if s != "" {
		return s
	}
	if r.input.NumAudience == nil {
		return "unavailable"
	}
	return reviewRuleStatus(*r.input.NumAudience >= 60000 && *r.input.NumAudience <= 100000)
}

func (r deterministicReviewRules) evaluateS05() string {
	if !models.IsValidCampaignPlatform(r.input.Platform) {
		return "unavailable"
	}
	if r.input.Platform != models.CampaignPlatformSMS {
		return "not_applicable"
	}
	if r.input.PartCount == nil || *r.input.PartCount <= 0 {
		return "unavailable"
	}
	return reviewRuleStatus(*r.input.PartCount == 3)
}

func reviewTrackingValid(raw string, allowed []string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return false
	}
	// EscapedPath preserves encoded placeholders; only the literal spelling qualifies.
	beforeFragment := strings.SplitN(raw, "#", 2)[0]
	withoutScheme := strings.SplitN(beforeFragment, "://", 2)
	if len(withoutScheme) != 2 {
		return false
	}
	rest := withoutScheme[1]
	slash := strings.IndexAny(rest, "/?")
	if slash < 0 {
		return false
	}
	rest = rest[slash:]
	pieces := strings.SplitN(rest, "?", 2)
	if reviewContains(allowed, "path") && strings.Contains(pieces[0], "{uid}") {
		return true
	}
	if len(pieces) == 2 && reviewContains(allowed, "query_value") {
		for _, pair := range strings.Split(pieces[1], "&") {
			kv := strings.SplitN(pair, "=", 2)
			if len(kv) == 2 && strings.Contains(kv[1], "{uid}") {
				return true
			}
		}
	}
	return false
}

func reviewPhraseMatches(text, phrase string) bool {
	normalize := func(s string) string {
		var b strings.Builder
		for _, r := range norm.NFD.String(strings.ToLower(s)) {
			switch {
			case r == 'ي' || r == 'ى':
				r = 'ی'
			case r == 'ك':
				r = 'ک'
			case r == '\u200c':
				r = ' '
			case unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Cf, r):
				continue
			}
			b.WriteRune(r)
		}
		return b.String()
	}
	hay, needle := []rune(normalize(text)), []rune(normalize(phrase))
	if len(needle) == 0 {
		return false
	}
	word := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '\ufff0' }
	for i := 0; i+len(needle) <= len(hay); i++ {
		if string(hay[i:i+len(needle)]) == string(needle) && (i == 0 || !word(hay[i-1])) && (i+len(needle) == len(hay) || !word(hay[i+len(needle)])) {
			return true
		}
	}
	return false
}

func reviewValidFactor(value *float64) bool {
	return value != nil && *value > 0 && !math.IsNaN(*value) && !math.IsInf(*value, 0)
}

// reviewURLs excludes e-mail addresses, whose domains are not message URLs.
func reviewURLs(body string) []string {
	var links []string
	for _, bounds := range reviewURLPattern.FindAllStringIndex(body, -1) {
		bounds[1] = reviewExtendURL(body, bounds[1])
		candidate := body[bounds[0]:bounds[1]]
		if bounds[0] > 1 && body[bounds[0]-1] == '@' && !strings.ContainsAny(candidate, "/?#") {
			preceding := body[bounds[0]-2]
			if preceding >= 'a' && preceding <= 'z' || preceding >= 'A' && preceding <= 'Z' || preceding >= '0' && preceding <= '9' || strings.ContainsRune("._%+-", rune(preceding)) {
				continue
			}
		}
		links = append(links, body[bounds[0]:bounds[1]])
	}
	return links
}

// reviewKnownURLs only returns URLs separated from unknown recipient text.
func reviewKnownURLs(body string) []string {
	segments := strings.Split(body, models.CampaignReviewUnknownText)
	var known []string
	for i, segment := range segments {
		for _, bounds := range reviewURLPattern.FindAllStringIndex(segment, -1) {
			bounds[1] = reviewExtendURL(segment, bounds[1])
			if i > 0 && bounds[0] == 0 {
				continue
			}
			candidate := segment[bounds[0]:bounds[1]]
			if i < len(segments)-1 && bounds[1] == len(segment) {
				raw := candidate
				if !strings.Contains(raw, "://") {
					raw = "https://" + raw
				}
				parsed, err := url.Parse(raw)
				if err != nil || parsed.Hostname() == "" || (parsed.Path == "" && parsed.RawQuery == "" && !parsed.ForceQuery && !strings.Contains(raw, "#")) {
					continue
				}
			}
			if bounds[0] > 1 && segment[bounds[0]-1] == '@' && !strings.ContainsAny(candidate, "/?#") {
				preceding := segment[bounds[0]-2]
				if preceding >= 'a' && preceding <= 'z' || preceding >= 'A' && preceding <= 'Z' || preceding >= '0' && preceding <= '9' || strings.ContainsRune("._%+-", rune(preceding)) {
					continue
				}
			}
			known = append(known, candidate)
		}
	}
	return known
}

// Extend malformed host suffixes so an authorized host prefix cannot hide a
// different or invalid authority from URL parsing.
func reviewExtendURL(text string, end int) int {
	if end >= len(text) || !strings.ContainsRune("%@:", rune(text[end])) {
		return end
	}
	for end < len(text) && !strings.ContainsRune(" \t\r\n<>", rune(text[end])) {
		end++
	}
	return end
}
