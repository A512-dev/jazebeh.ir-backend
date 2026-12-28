package services

import (
	"context"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/config"
	"github.com/amirphl/Yamata-no-Orochi/models"
)

func TestDeterministicReviewPreservesIndependentResultsWithoutPolicy(t *testing.T) {
	count := uint64(100001)
	parts := 3
	input := models.CampaignReviewInput{ReviewType: "regular", Platform: models.CampaignPlatformSMS, NumAudience: &count, PartCount: &parts}
	result, err := NewDeterministicCampaignRatingEngine(nil).Evaluate(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	if result.Decision != models.ReviewSuspicious {
		t.Fatalf("decision = %q", result.Decision)
	}
	if result.Points != 2 {
		t.Fatalf("points = %d, want 2", result.Points)
	}
	found := map[string]string{}
	for _, c := range result.Criteria {
		found[c.Code] = c.Status
	}
	if found["R04"] != "matched" || found["S05"] != "matched" || found["R01"] != "unavailable" {
		t.Fatalf("criteria = %#v", found)
	}
}

func TestReviewTrackingPlaceholder(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  bool
	}{
		{"https://example.com/customer/{uid}", true}, {"https://example.com/?audience={uid}", true},
		{"https://{uid}.example.com/path", false}, {"https://example.com/#/{uid}", false},
		{"https://example.com/%7Buid%7D", false}, {"https://example.com/?uid=123", false},
	} {
		t.Run(tc.value, func(t *testing.T) {
			if got := reviewTrackingValid(tc.value, []string{"path", "query_value"}); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestReviewPhraseBoundariesAndNormalization(t *testing.T) {
	for _, tc := range []struct {
		text, phrase string
		want         bool
	}{
		{"سپاهان", "سپاه", false}, {"سپاه‌پاسداران", "سپاه", true},
		{"كِتاب", "کتاب", true}, {"SALE now", "sale", true}, {"wholesale", "sale", false},
	} {
		t.Run(tc.text, func(t *testing.T) {
			if got := reviewPhraseMatches(tc.text, tc.phrase); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestPreviewExceptionsDoNotDependOnCampaignPhase(t *testing.T) {
	body := "plain text"
	parts := 1
	factor := 1.0
	input := models.CampaignReviewInput{ReviewType: "preview", Platform: models.CampaignPlatformSMS, RenderedBody: &body, PartCount: &parts, LinePriceFactor: &factor, SegmentFactor: &factor}
	result, err := NewDeterministicCampaignRatingEngine(nil).Evaluate(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, c := range result.Criteria {
		got[c.Code] = c.Status
	}
	for _, code := range []string{"R01", "R03", "R04", "R05", "R06", "R09", "S01", "S02"} {
		if got[code] != "not_applicable" {
			t.Errorf("%s = %s", code, got[code])
		}
	}
	if got["R02"] != "clear" {
		t.Errorf("R02 = %s", got["R02"])
	}
}

func TestRecipientAndPartBoundaries(t *testing.T) {
	for _, tc := range []struct {
		count              uint64
		parts              int
		r04, s01, s02, s05 string
		points             int
	}{
		{29999, 1, "clear", "clear", "clear", "clear", 0}, {30000, 3, "clear", "matched", "clear", "matched", 3},
		{59999, 1, "clear", "matched", "clear", "clear", 1}, {60000, 1, "clear", "clear", "matched", "clear", 2},
		{100000, 1, "clear", "clear", "matched", "clear", 2}, {100001, 4, "matched", "clear", "clear", "clear", 0},
	} {
		t.Run(fmt.Sprintf("%d_%d", tc.count, tc.parts), func(t *testing.T) {
			in := models.CampaignReviewInput{ReviewType: "regular", Platform: models.CampaignPlatformSMS, NumAudience: &tc.count, PartCount: &tc.parts}
			result, _ := NewDeterministicCampaignRatingEngine(nil).Evaluate(context.Background(), in)
			got := map[string]string{}
			for _, c := range result.Criteria {
				got[c.Code] = c.Status
			}
			if got["R04"] != tc.r04 || got["S01"] != tc.s01 || got["S02"] != tc.s02 || got["S05"] != tc.s05 || result.Points != tc.points {
				t.Fatalf("criteria=%v points=%d", got, result.Points)
			}
			if tc.count > 100000 || tc.points >= 3 {
				if result.AIEligible {
					t.Fatal("AI must be skipped")
				}
			}
		})
	}
}

func TestReviewURLDetection(t *testing.T) {
	policy := &config.CampaignReviewPolicy{Version: "v1", Profile: config.CampaignReviewProfileDevelopment, AuthorizedShortenerHosts: []string{"jzbe.ir"}}
	for _, tc := range []struct{ name, body, want string }{
		{"exact host", "https://JZBE.IR/a", "clear"},
		{"email is not a URL", "hello@jzbe.ir", "matched"},
		{"decimal is not a URL", "price 1.5 jzbe.ir/a", "clear"},
		{"at-prefixed URL", "jzbe.ir/a @https://evil.example/x", "matched"},
		{"at-prefixed bare URL", "jzbe.ir/a @evil.example/x", "matched"},
		{"unsupported scheme", "ftp://jzbe.ir/a", "matched"},
		{"subdomain", "https://x.jzbe.ir/a", "matched"},
		{"lookalike", "https://jzbe.ir.evil.com/a", "matched"},
		{"bare hyphen lookalike", "jzbe.ir-evil/path", "matched"},
		{"bare digit lookalike", "jzbe.ir123/path", "matched"},
		{"bare underscore lookalike", "jzbe.ir_evil/path", "matched"},
		{"numeric subdomain lookalike", "jzbe.ir.1/path", "matched"},
		{"encoded suffix", "jzbe.ir%2Eevil", "matched"},
		{"bare userinfo", "jzbe.ir@evil", "matched"},
		{"repeated", "jzbe.ir/a jzbe.ir/b", "matched"},
		{"nested URL", "https://jzbe.ir/a?next=https://evil.example/x", "matched"},
		{"other ip URL", "jzbe.ir/a http://127.0.0.1/x", "matched"},
		{"other localhost URL", "jzbe.ir/a http://localhost/x", "matched"},
		{"bare ip URL", "jzbe.ir/a 127.0.0.1/x", "matched"},
		{"unicode host URL", "jzbe.ir/a مثال.ایران/path", "matched"},
		{"user info bypass", "https://jzbe.ir@evil.com/a", "matched"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, _ := NewDeterministicCampaignRatingEngine(policy).Evaluate(context.Background(), models.CampaignReviewInput{ReviewType: "regular", RenderedBody: &tc.body})
			for _, c := range result.Criteria {
				if c.Code == "R05" {
					if c.Status != tc.want {
						t.Fatalf("got %s, want %s", c.Status, tc.want)
					}
					return
				}
			}
			t.Fatal("missing R05")
		})
	}
}

func TestReviewScheduleAndFactorBoundaries(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Tehran")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name                       string
		hour, minute, second, nano int
		factor                     float64
		schedule, line, segment    string
	}{
		{"before", 9, 59, 59, 0, 1.49, "matched", "clear", "matched"},
		{"start", 10, 0, 0, 0, 1.5, "clear", "matched", "matched"},
		{"end", 21, 0, 0, 0, 1, "clear", "clear", "clear"},
		{"after", 21, 0, 0, 1, 1.51, "matched", "clear", "matched"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			at := time.Date(2026, 1, 1, tc.hour, tc.minute, tc.second, tc.nano, loc)
			in := models.CampaignReviewInput{ReviewType: "regular", Platform: models.CampaignPlatformSMS, ScheduleAt: &at, LinePriceFactor: &tc.factor, SegmentFactor: &tc.factor, AccountUUID: "account"}
			policy := &config.CampaignReviewPolicy{Version: "v1", Profile: config.CampaignReviewProfileDevelopment, Coefficient15ExemptAccountUUIDs: []string{}}
			result, _ := NewDeterministicCampaignRatingEngine(policy).Evaluate(context.Background(), in)
			got := map[string]string{}
			for _, c := range result.Criteria {
				got[c.Code] = c.Status
			}
			if got["R03"] != tc.schedule || got["R02"] != tc.line || got["R10"] != tc.segment {
				t.Fatalf("criteria = %v", got)
			}
		})
	}
}

func TestReviewURLCountIsIndependentOfUnavailablePolicy(t *testing.T) {
	for _, body := range []string{"no links", "https://a.example/x https://b.example/y"} {
		result, _ := NewDeterministicCampaignRatingEngine(nil).Evaluate(context.Background(), models.CampaignReviewInput{ReviewType: "regular", RenderedBody: &body})
		for _, c := range result.Criteria {
			if c.Code == "R05" && c.Status != "matched" {
				t.Errorf("%q: R05 = %s", body, c.Status)
			}
		}
	}
}

func TestReviewEvaluatesAllDeterministicRulesAfterMatch(t *testing.T) {
	body := "سپاه https://evil.example/x"
	dest := "https://example.com/fixed"
	factor := 1.5
	count := uint64(100001)
	parts := 4
	input := models.CampaignReviewInput{ReviewType: "regular", AccountUUID: "outside", Platform: models.CampaignPlatformSMS, TargetingMethod: "excel", RenderedBody: &body, DestinationTemplate: &dest, LinePriceFactor: &factor, SegmentFactor: &factor, NumAudience: &count, PartCount: &parts}
	policy := &config.CampaignReviewPolicy{Version: "v1", Profile: config.CampaignReviewProfileDevelopment, Tracking: config.CampaignReviewTrackingPolicy{AllowedComponents: []string{"path", "query_value"}}, RegularExemptAccountUUIDs: []string{}, Coefficient15ExemptAccountUUIDs: []string{}, AuthorizedShortenerHosts: []string{"jzbe.ir"}, Phrases: []string{"سپاه"}}
	result, _ := NewDeterministicCampaignRatingEngine(policy).Evaluate(context.Background(), input)
	got := map[string]string{}
	for _, c := range result.Criteria {
		got[c.Code] = c.Status
	}
	for _, code := range []string{"R01", "R02", "R03", "R04", "R05", "R06", "R07", "R09", "R10", "R11"} {
		if got[code] != "matched" {
			t.Errorf("%s = %s", code, got[code])
		}
	}
	if result.AIEligible || result.Decision != models.ReviewSuspicious {
		t.Fatalf("result = %+v", result)
	}
}

func TestPreviewRetainsDedicatedFactorExemption(t *testing.T) {
	factor := 1.5
	body := "plain"
	parts := 1
	for _, tc := range []struct{ account, want string }{{"exempt", "clear"}, {"other", "matched"}} {
		input := models.CampaignReviewInput{ReviewType: "preview", Platform: models.CampaignPlatformSMS, AccountUUID: tc.account, LinePriceFactor: &factor, SegmentFactor: &factor, RenderedBody: &body, PartCount: &parts}
		result, _ := NewDeterministicCampaignRatingEngine(&config.CampaignReviewPolicy{Version: "v1", Profile: config.CampaignReviewProfileDevelopment, Coefficient15ExemptAccountUUIDs: []string{"exempt"}}).Evaluate(context.Background(), input)
		for _, c := range result.Criteria {
			if c.Code == "R02" && c.Status != tc.want {
				t.Errorf("%s: %s", tc.account, c.Status)
			}
		}
	}
}

func TestReviewMissingPolicyComponentsAreUnavailable(t *testing.T) {
	body := "https://jzbe.ir/a"
	result, _ := NewDeterministicCampaignRatingEngine(&config.CampaignReviewPolicy{Version: "v1", Profile: config.CampaignReviewProfileDevelopment}).Evaluate(context.Background(), models.CampaignReviewInput{ReviewType: "regular", RenderedBody: &body})
	got := map[string]string{}
	for _, c := range result.Criteria {
		got[c.Code] = c.Status
	}
	if got["R05"] != "unavailable" || got["R11"] != "unavailable" || result.DeterministicComplete {
		t.Fatalf("criteria=%v complete=%v", got, result.DeterministicComplete)
	}
}

func TestReviewInvalidPlatformAndFactorsAreUnavailable(t *testing.T) {
	bad := math.NaN()
	input := models.CampaignReviewInput{ReviewType: "regular", Platform: "unknown", LinePriceFactor: &bad, SegmentFactor: &bad}
	result, _ := NewDeterministicCampaignRatingEngine(nil).Evaluate(context.Background(), input)
	got := map[string]string{}
	for _, c := range result.Criteria {
		got[c.Code] = c.Status
	}
	for _, code := range []string{"R02", "R07", "R08", "R10", "S05"} {
		if got[code] != "unavailable" {
			t.Errorf("%s = %s", code, got[code])
		}
	}
}

func TestReviewMissingExemptionListsAreUnavailable(t *testing.T) {
	factor := 1.5
	input := models.CampaignReviewInput{ReviewType: "regular", Platform: models.CampaignPlatformSMS, AccountUUID: "account", LinePriceFactor: &factor}
	for _, tc := range []struct {
		name   string
		policy *config.CampaignReviewPolicy
		want   string
	}{
		{"missing", &config.CampaignReviewPolicy{Version: "v1", Profile: config.CampaignReviewProfileDevelopment}, "unavailable"},
		{"empty", &config.CampaignReviewPolicy{Version: "v1", Profile: config.CampaignReviewProfileDevelopment, RegularExemptAccountUUIDs: []string{}, Coefficient15ExemptAccountUUIDs: []string{}}, "matched"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, _ := NewDeterministicCampaignRatingEngine(tc.policy).Evaluate(context.Background(), input)
			for _, c := range result.Criteria {
				if (c.Code == "R01" || c.Code == "R02") && c.Status != tc.want {
					t.Errorf("%s = %s", c.Code, c.Status)
				}
			}
		})
	}
}

func TestReviewUnusablePolicyCannotPass(t *testing.T) {
	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.FixedZone("Tehran", 12600))
	count := uint64(1)
	parts := 1
	factor := 1.0
	body := "https://jzbe.ir/a"
	destination := "https://example.com/{uid}"
	input := models.CampaignReviewInput{ReviewType: "regular", PolicyVersion: "v1", AccountUUID: "exempt", Platform: models.CampaignPlatformSMS, TargetingMethod: models.CampaignAudienceTargetingSmart, ScheduleAt: &at, NumAudience: &count, PartCount: &parts, LinePriceFactor: &factor, SegmentFactor: &factor, RenderedBody: &body, DestinationTemplate: &destination}
	for _, tc := range []struct{ name, version, profile string }{{"missing version", "", config.CampaignReviewProfileDevelopment}, {"template", "v1", config.CampaignReviewProfileTemplate}} {
		t.Run(tc.name, func(t *testing.T) {
			policy := &config.CampaignReviewPolicy{Version: tc.version, Profile: tc.profile, Tracking: config.CampaignReviewTrackingPolicy{AllowedComponents: []string{"path", "query_value"}}, RegularExemptAccountUUIDs: []string{"exempt"}, Coefficient15ExemptAccountUUIDs: []string{}, AuthorizedShortenerHosts: []string{"jzbe.ir"}, Phrases: []string{}}
			result, _ := NewDeterministicCampaignRatingEngine(policy).Evaluate(context.Background(), input)
			if result.Decision == models.ReviewPass || result.DeterministicComplete {
				t.Fatalf("unusable policy passed: %+v", result)
			}
		})
	}
}

func TestReviewPolicyVersionMustMatchFrozenInput(t *testing.T) {
	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.FixedZone("Tehran", 12600))
	count := uint64(1)
	parts := 1
	factor := 1.0
	body := "https://jzbe.ir/a"
	destination := "https://example.com/{uid}"
	input := models.CampaignReviewInput{ReviewType: "regular", AccountUUID: "exempt", Platform: models.CampaignPlatformSMS, TargetingMethod: models.CampaignAudienceTargetingSmart, ScheduleAt: &at, NumAudience: &count, PartCount: &parts, LinePriceFactor: &factor, SegmentFactor: &factor, RenderedBody: &body, DestinationTemplate: &destination}
	policy := &config.CampaignReviewPolicy{Version: "v1", Profile: config.CampaignReviewProfileDevelopment, Tracking: config.CampaignReviewTrackingPolicy{AllowedComponents: []string{"path", "query_value"}}, RegularExemptAccountUUIDs: []string{"exempt"}, Coefficient15ExemptAccountUUIDs: []string{}, AuthorizedShortenerHosts: []string{"jzbe.ir"}, Phrases: []string{"unrelated phrase"}}
	for _, tc := range []struct {
		version string
		want    models.ReviewDecision
	}{{"", models.ReviewUnconfigured}, {"other", models.ReviewUnconfigured}, {"v1", models.ReviewPass}} {
		input.PolicyVersion = tc.version
		result, _ := NewDeterministicCampaignRatingEngine(policy).Evaluate(context.Background(), input)
		if result.Decision != tc.want {
			t.Errorf("version %q: got %s want %s", tc.version, result.Decision, tc.want)
		}
	}
}

func TestPreviewAtPrefixedURLIsNotLinkFree(t *testing.T) {
	for _, body := range []string{"@https://evil.example/x", "@evil.example/x"} {
		result, _ := NewDeterministicCampaignRatingEngine(&config.CampaignReviewPolicy{Version: "v1", Profile: config.CampaignReviewProfileDevelopment, AuthorizedShortenerHosts: []string{"jzbe.ir"}}).Evaluate(context.Background(), models.CampaignReviewInput{ReviewType: "preview", RenderedBody: &body})
		for _, c := range result.Criteria {
			if c.Code == "R05" && c.Status != "matched" {
				t.Fatalf("%q: R05 = %s", body, c.Status)
			}
		}
	}
}

func TestReviewEmptyPhraseListIsUnavailable(t *testing.T) {
	body := "ordinary message"
	policy := &config.CampaignReviewPolicy{Version: "v1", Profile: config.CampaignReviewProfileDevelopment, Phrases: []string{}}
	result, _ := NewDeterministicCampaignRatingEngine(policy).Evaluate(context.Background(), models.CampaignReviewInput{ReviewType: "regular", PolicyVersion: "v1", RenderedBody: &body})
	for _, c := range result.Criteria {
		if c.Code == "R11" && c.Status != "unavailable" {
			t.Fatalf("R11 = %s", c.Status)
		}
	}
}

func TestReviewPartialBodyPreservesCertainPhraseMatches(t *testing.T) {
	policy := &config.CampaignReviewPolicy{Version: "v1", Profile: config.CampaignReviewProfileDevelopment, Phrases: []string{"سپاه"}}
	for _, tc := range []struct{ body, want string }{{"سپاه متن \ufff0", "matched"}, {"سپاه\ufff0", "unavailable"}, {"متن \ufff0", "unavailable"}} {
		t.Run(tc.body, func(t *testing.T) {
			input := models.CampaignReviewInput{ReviewType: "regular", PolicyVersion: "v1", PartialRenderedBody: &tc.body}
			result, _ := NewDeterministicCampaignRatingEngine(policy).Evaluate(context.Background(), input)
			for _, c := range result.Criteria {
				if c.Code == "R11" && c.Status != tc.want {
					t.Errorf("R11=%s, want %s", c.Status, tc.want)
				}
			}
		})
	}
}

func TestReviewPartialBodyPreservesCertainURLMatches(t *testing.T) {
	policy := &config.CampaignReviewPolicy{Version: "v1", Profile: config.CampaignReviewProfileDevelopment, AuthorizedShortenerHosts: []string{"jzbe.ir"}, Phrases: []string{"unrelated"}}
	for _, tc := range []struct{ body, want string }{
		{"https://evil.example/x \ufff0", "matched"}, {"https://evil.example/customer/\ufff0", "matched"}, {"https://evil.example\ufff0", "unavailable"}, {"https://jzbe.ir/a \ufff0", "unavailable"},
		{"https://jzbe.ir/a https://jzbe.ir/b \ufff0", "matched"}, {"https://jzbe.ir/\ufff0", "unavailable"},
	} {
		t.Run(tc.body, func(t *testing.T) {
			input := models.CampaignReviewInput{ReviewType: "regular", PolicyVersion: "v1", PartialRenderedBody: &tc.body}
			result, _ := NewDeterministicCampaignRatingEngine(policy).Evaluate(context.Background(), input)
			for _, c := range result.Criteria {
				if c.Code == "R05" && c.Status != tc.want {
					t.Errorf("R05=%s want %s", c.Status, tc.want)
				}
			}
		})
	}
}

func TestTestPhaseDoesNotImplyPreviewExceptions(t *testing.T) {
	count := uint64(100001)
	input := models.CampaignReviewInput{ReviewType: "regular", Phase: models.CampaignPhaseTest, NumAudience: &count}
	result, _ := NewDeterministicCampaignRatingEngine(nil).Evaluate(context.Background(), input)
	got := map[string]string{}
	for _, c := range result.Criteria {
		got[c.Code] = c.Status
	}
	if got["R03"] != "matched" || got["R04"] != "matched" || got["R09"] == "not_applicable" {
		t.Fatalf("criteria = %v", got)
	}
}

func TestPreviewAppliesDestinationAndRetainedRules(t *testing.T) {
	body := "سپاه https://evil.example/x"
	destination := "https://example.com/fixed"
	factor := 1.5
	parts := 4
	input := models.CampaignReviewInput{ReviewType: "preview", PolicyVersion: "v1", AccountUUID: "other", Platform: models.CampaignPlatformSMS, RenderedBody: &body, DestinationTemplate: &destination, LinePriceFactor: &factor, SegmentFactor: &factor, PartCount: &parts}
	policy := &config.CampaignReviewPolicy{Version: "v1", Profile: config.CampaignReviewProfileDevelopment, Tracking: config.CampaignReviewTrackingPolicy{AllowedComponents: []string{"path", "query_value"}}, Coefficient15ExemptAccountUUIDs: []string{}, AuthorizedShortenerHosts: []string{"jzbe.ir"}, Phrases: []string{"سپاه"}}
	result, _ := NewDeterministicCampaignRatingEngine(policy).Evaluate(context.Background(), input)
	got := map[string]string{}
	for _, c := range result.Criteria {
		got[c.Code] = c.Status
	}
	for _, code := range []string{"R02", "R05", "R06", "R07", "R10", "R11"} {
		if got[code] != "matched" {
			t.Errorf("%s=%s", code, got[code])
		}
	}
	for _, code := range []string{"R01", "R03", "R04", "R09", "S01", "S02"} {
		if got[code] != "not_applicable" {
			t.Errorf("%s=%s", code, got[code])
		}
	}
	if result.AIEligible {
		t.Fatal("matched preview must skip AI")
	}
}

func TestR06UsesOnlyAllowedTrackingComponents(t *testing.T) {
	for _, tc := range []struct{ allowed, link, want string }{
		{"path", "https://example.com/{uid}", "clear"}, {"path", "https://example.com/?ref={uid}", "matched"},
		{"query_value", "https://example.com/{uid}", "matched"}, {"query_value", "https://example.com/?ref={uid}", "clear"},
		{"query_value", "https://example.com/?{uid}=x", "matched"}, {"path", "https://example.com/%7Buid%7D", "matched"},
	} {
		r := deterministicReviewRules{input: models.CampaignReviewInput{DestinationTemplate: &tc.link}, policyUsable: true, policy: &config.CampaignReviewPolicy{Tracking: config.CampaignReviewTrackingPolicy{AllowedComponents: []string{tc.allowed}}}}
		if got := r.evaluateR06(); got != tc.want {
			t.Errorf("%s %s: %s", tc.allowed, tc.link, got)
		}
	}
}
