package services

import (
	"context"
	"errors"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/models"
)

// recordingCampaignReviewClient is a transport double: it records how many
// provider calls happened and which payload was forwarded.
type recordingCampaignReviewClient struct {
	calls    int
	payload  map[string]any
	response *SmartTagOpenAIResult
	err      error
}

func (c *recordingCampaignReviewClient) CallResponsesAPI(_ context.Context, payload map[string]any) (*SmartTagOpenAIResult, error) {
	c.calls++
	c.payload = payload
	return c.response, c.err
}

// stubCampaignReviewPolicy is a policy double. A nil parse function returns an
// empty result with parseErr.
type stubCampaignReviewPolicy struct {
	version  string
	payload  map[string]any
	buildErr error
	parse    func(*SmartTagOpenAIResult) (models.CampaignReviewAIResult, error)
	parseErr error
}

func (p stubCampaignReviewPolicy) PolicyVersion() *string {
	if p.version == "" {
		return nil
	}
	version := p.version
	return &version
}

func (p stubCampaignReviewPolicy) BuildPayload(_ models.CampaignReviewInput) (map[string]any, error) {
	return p.payload, p.buildErr
}

func (p stubCampaignReviewPolicy) ParseResponse(result *SmartTagOpenAIResult) (models.CampaignReviewAIResult, error) {
	if p.parse != nil {
		return p.parse(result)
	}
	if p.parseErr != nil {
		return models.CampaignReviewAIResult{}, p.parseErr
	}
	return models.CampaignReviewAIResult{}, nil
}

func TestCampaignReviewOpenAIReviewerUnconfiguredPolicyMakesNoProviderCall(t *testing.T) {
	client := &recordingCampaignReviewClient{response: &SmartTagOpenAIResult{}}
	reviewer := NewCampaignReviewOpenAIReviewer(client, NewUnconfiguredCampaignReviewPolicyAdapter())

	result, err := reviewer.Review(context.Background(), models.CampaignReviewInput{CampaignID: 9})
	if err != nil {
		t.Fatalf("Review() error = %v", err)
	}
	if client.calls != 0 {
		t.Fatalf("provider calls = %d, want 0 while the policy is unconfigured", client.calls)
	}
	if result.Decision != models.ReviewUnconfigured {
		t.Fatalf("Decision = %q, want %q", result.Decision, models.ReviewUnconfigured)
	}
	if result.Classification != models.CampaignReviewClassificationUnclassified {
		t.Fatalf("Classification = %q, want %q", result.Classification, models.CampaignReviewClassificationUnclassified)
	}
	if result.SuspiciousnessScore != nil {
		t.Fatal("SuspiciousnessScore should stay nil")
	}
	if result.Error != nil {
		t.Fatalf("Error = %v, want nil", result.Error)
	}
	if result.PolicyVersion != nil {
		t.Fatalf("PolicyVersion = %v, want nil", *result.PolicyVersion)
	}
}

func TestCampaignReviewOpenAIReviewerWithoutPolicyReportsUnconfigured(t *testing.T) {
	client := &recordingCampaignReviewClient{}
	reviewer := NewCampaignReviewOpenAIReviewer(client, nil)

	result, err := reviewer.Review(context.Background(), models.CampaignReviewInput{})
	if err != nil {
		t.Fatalf("Review() error = %v", err)
	}
	if client.calls != 0 {
		t.Fatalf("provider calls = %d, want 0", client.calls)
	}
	if result.Decision != models.ReviewUnconfigured {
		t.Fatalf("Decision = %q, want %q", result.Decision, models.ReviewUnconfigured)
	}
}

func TestCampaignReviewOpenAIReviewerForwardsPayloadAndParsesResponse(t *testing.T) {
	providerID := "resp-123"
	client := &recordingCampaignReviewClient{response: &SmartTagOpenAIResult{ModelName: "provider-model", ProviderResponseID: &providerID}}
	policy := stubCampaignReviewPolicy{
		version: "policy-v1",
		payload: map[string]any{"marker": "campaign-review", "input": "payload"},
		parse: func(result *SmartTagOpenAIResult) (models.CampaignReviewAIResult, error) {
			if result == nil || result.ProviderResponseID != &providerID {
				return models.CampaignReviewAIResult{}, errors.New("unexpected provider result")
			}
			return models.CampaignReviewAIResult{Decision: models.ReviewPass, Explanation: "looks fine"}, nil
		},
	}
	reviewer := NewCampaignReviewOpenAIReviewer(client, policy)

	result, err := reviewer.Review(context.Background(), models.CampaignReviewInput{CampaignID: 11})
	if err != nil {
		t.Fatalf("Review() error = %v", err)
	}
	if client.calls != 1 {
		t.Fatalf("provider calls = %d, want 1", client.calls)
	}
	if client.payload["marker"] != "campaign-review" {
		t.Fatalf("forwarded payload = %#v, want the policy payload", client.payload)
	}
	if result.Decision != models.ReviewPass {
		t.Fatalf("Decision = %q, want %q", result.Decision, models.ReviewPass)
	}
	if result.Classification != models.CampaignReviewClassificationNotSuspicious {
		t.Fatalf("Classification = %q, want %q", result.Classification, models.CampaignReviewClassificationNotSuspicious)
	}
	if result.PolicyVersion == nil || *result.PolicyVersion != "policy-v1" {
		t.Fatalf("PolicyVersion = %v, want policy-v1", result.PolicyVersion)
	}
	if result.ModelName != "provider-model" {
		t.Fatalf("ModelName = %q, want provider-model", result.ModelName)
	}
	if result.ProviderResponseID == nil || *result.ProviderResponseID != providerID {
		t.Fatalf("ProviderResponseID = %v, want %q", result.ProviderResponseID, providerID)
	}
}

func TestCampaignReviewOpenAIReviewerSuspiciousDecisionKeepsProviderScore(t *testing.T) {
	score := 0.91
	client := &recordingCampaignReviewClient{response: &SmartTagOpenAIResult{}}
	policy := stubCampaignReviewPolicy{
		payload: map[string]any{"marker": "campaign-review"},
		parse: func(*SmartTagOpenAIResult) (models.CampaignReviewAIResult, error) {
			return models.CampaignReviewAIResult{Decision: models.ReviewSuspicious, SuspiciousnessScore: &score}, nil
		},
	}
	result, err := NewCampaignReviewOpenAIReviewer(client, policy).Review(context.Background(), models.CampaignReviewInput{})
	if err != nil {
		t.Fatalf("Review() error = %v", err)
	}
	if result.Decision != models.ReviewSuspicious {
		t.Fatalf("Decision = %q, want %q", result.Decision, models.ReviewSuspicious)
	}
	if result.Classification != models.CampaignReviewClassificationSuspicious {
		t.Fatalf("Classification = %q, want %q", result.Classification, models.CampaignReviewClassificationSuspicious)
	}
	if result.SuspiciousnessScore == nil || *result.SuspiciousnessScore != score {
		t.Fatalf("SuspiciousnessScore = %v, want %v", result.SuspiciousnessScore, score)
	}
}

func TestCampaignReviewOpenAIReviewerPropagatesProviderError(t *testing.T) {
	providerErr := errors.New("provider unavailable")
	client := &recordingCampaignReviewClient{err: providerErr}
	policy := stubCampaignReviewPolicy{payload: map[string]any{"marker": "campaign-review"}}

	result, err := NewCampaignReviewOpenAIReviewer(client, policy).Review(context.Background(), models.CampaignReviewInput{})
	if !errors.Is(err, providerErr) {
		t.Fatalf("Review() error = %v, want %v", err, providerErr)
	}
	if result.Decision != models.ReviewUnconfigured {
		t.Fatalf("Decision = %q, want %q (a failure is not an accusation)", result.Decision, models.ReviewUnconfigured)
	}
	if result.Classification != models.CampaignReviewClassificationUnclassified {
		t.Fatalf("Classification = %q, want %q", result.Classification, models.CampaignReviewClassificationUnclassified)
	}
	if result.SuspiciousnessScore != nil {
		t.Fatal("SuspiciousnessScore should stay nil on failure")
	}
	if result.Error == nil || result.Error.Code != campaignReviewProviderFailureCode {
		t.Fatalf("Error = %v, want code %q", result.Error, campaignReviewProviderFailureCode)
	}
}

func TestCampaignReviewOpenAIReviewerRequiresClientWhenPolicyIsConfigured(t *testing.T) {
	policy := stubCampaignReviewPolicy{payload: map[string]any{"marker": "campaign-review"}}

	result, err := NewCampaignReviewOpenAIReviewer(nil, policy).Review(context.Background(), models.CampaignReviewInput{})
	if !errors.Is(err, ErrCampaignReviewClientUnavailable) {
		t.Fatalf("Review() error = %v, want %v", err, ErrCampaignReviewClientUnavailable)
	}
	if result.Error == nil || result.Error.Code != campaignReviewClientMissingCode {
		t.Fatalf("Error = %v, want code %q", result.Error, campaignReviewClientMissingCode)
	}
}

func TestCampaignReviewOpenAIReviewerRejectsPolicyWithoutPayload(t *testing.T) {
	client := &recordingCampaignReviewClient{}
	policy := stubCampaignReviewPolicy{}

	result, err := NewCampaignReviewOpenAIReviewer(client, policy).Review(context.Background(), models.CampaignReviewInput{})
	if !errors.Is(err, ErrCampaignReviewPolicyPayloadMissing) {
		t.Fatalf("Review() error = %v, want %v", err, ErrCampaignReviewPolicyPayloadMissing)
	}
	if client.calls != 0 {
		t.Fatalf("provider calls = %d, want 0", client.calls)
	}
	if result.Decision != models.ReviewUnconfigured {
		t.Fatalf("Decision = %q, want %q", result.Decision, models.ReviewUnconfigured)
	}
}

func TestCampaignReviewOpenAIReviewerReportsBuildFailure(t *testing.T) {
	buildErr := errors.New("prompt template missing")
	client := &recordingCampaignReviewClient{}
	policy := stubCampaignReviewPolicy{buildErr: buildErr}

	result, err := NewCampaignReviewOpenAIReviewer(client, policy).Review(context.Background(), models.CampaignReviewInput{})
	if !errors.Is(err, buildErr) {
		t.Fatalf("Review() error = %v, want %v", err, buildErr)
	}
	if client.calls != 0 {
		t.Fatalf("provider calls = %d, want 0", client.calls)
	}
	if result.Error == nil || result.Error.Message != buildErr.Error() {
		t.Fatalf("Error = %v, want the build failure recorded", result.Error)
	}
}

func TestCampaignReviewOpenAIReviewerPropagatesParseError(t *testing.T) {
	parseErr := errors.New("response contract violated")
	client := &recordingCampaignReviewClient{response: &SmartTagOpenAIResult{}}
	policy := stubCampaignReviewPolicy{payload: map[string]any{"marker": "campaign-review"}, parseErr: parseErr}

	result, err := NewCampaignReviewOpenAIReviewer(client, policy).Review(context.Background(), models.CampaignReviewInput{})
	if !errors.Is(err, parseErr) {
		t.Fatalf("Review() error = %v, want %v", err, parseErr)
	}
	if result.Decision != models.ReviewUnconfigured {
		t.Fatalf("Decision = %q, want %q", result.Decision, models.ReviewUnconfigured)
	}
	if result.Error == nil || result.Error.Message != parseErr.Error() {
		t.Fatalf("Error = %v, want the parse failure recorded", result.Error)
	}
}

func TestCampaignReviewOpenAIReviewerRejectsInvalidDecision(t *testing.T) {
	client := &recordingCampaignReviewClient{response: &SmartTagOpenAIResult{}}
	policy := stubCampaignReviewPolicy{
		payload: map[string]any{"marker": "campaign-review"},
		parse: func(*SmartTagOpenAIResult) (models.CampaignReviewAIResult, error) {
			return models.CampaignReviewAIResult{Decision: models.ReviewDecision("approved")}, nil
		},
	}

	result, err := NewCampaignReviewOpenAIReviewer(client, policy).Review(context.Background(), models.CampaignReviewInput{})
	if !errors.Is(err, ErrCampaignReviewDecisionInvalid) {
		t.Fatalf("Review() error = %v, want %v", err, ErrCampaignReviewDecisionInvalid)
	}
	if result.Decision != models.ReviewUnconfigured {
		t.Fatalf("Decision = %q, want %q", result.Decision, models.ReviewUnconfigured)
	}
}

func TestUnconfiguredCampaignReviewPolicyAdapterNeverBuildsPayload(t *testing.T) {
	policy := NewUnconfiguredCampaignReviewPolicyAdapter()

	if policy.PolicyVersion() != nil {
		t.Fatalf("PolicyVersion() = %v, want nil", *policy.PolicyVersion())
	}
	payload, err := policy.BuildPayload(models.CampaignReviewInput{})
	if !errors.Is(err, ErrCampaignReviewPolicyUnconfigured) {
		t.Fatalf("BuildPayload() error = %v, want %v", err, ErrCampaignReviewPolicyUnconfigured)
	}
	if payload != nil {
		t.Fatalf("BuildPayload() = %#v, want nil", payload)
	}
	result, err := policy.ParseResponse(&SmartTagOpenAIResult{})
	if !errors.Is(err, ErrCampaignReviewPolicyUnconfigured) {
		t.Fatalf("ParseResponse() error = %v, want %v", err, ErrCampaignReviewPolicyUnconfigured)
	}
	if result.Decision != models.ReviewUnconfigured || result.SuspiciousnessScore != nil {
		t.Fatalf("ParseResponse() = %#v, want an unconfigured result without a score", result)
	}
}
