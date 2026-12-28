package services

import (
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/models"
)

func reviewScoringFindings(mentioned, destinationBrands []string, unknown bool, matched string) *models.CampaignReviewAIFindings {
	detections := make([]models.CampaignReviewAIDetection, 0, 3)
	for _, code := range []string{"A01", "A02", "A03"} {
		detection := models.CampaignReviewAIDetection{Code: code}
		if code == matched {
			detection.Matched = true
			detection.Evidence = "evidence"
		}
		detections = append(detections, detection)
	}
	return &models.CampaignReviewAIFindings{
		Detections: detections,
		Brands: models.CampaignReviewAIBrands{
			Mentioned:           mentioned,
			DestinationBrands:   destinationBrands,
			RelationshipUnknown: unknown,
		},
	}
}

func reviewScoringInput(destination *string) models.CampaignReviewInput {
	return models.CampaignReviewInput{DestinationPolicyBrands: []string{"acme"}, ReviewType: "regular", DestinationTemplate: destination}
}

func TestScoreCampaignReviewFindingsAssignsS03S04(t *testing.T) {
	destination := "https://shop.example/{uid}"
	noBrands := ScoreCampaignReviewFindings(reviewScoringInput(&destination), reviewScoringFindings(nil, nil, true, ""))
	if noBrands.Points != 3 || !noBrands.Complete || noBrands.Immediate {
		t.Fatalf("no-brand score = %+v, want 3 complete non-immediate points", noBrands)
	}
	assertScoringCriterion(t, noBrands.Criteria, "S03", "matched", 1)
	assertScoringCriterion(t, noBrands.Criteria, "S04", "matched", 2)
	if noBrands.Criteria[0].Source != CampaignReviewCriterionSourceAI ||
		noBrands.Criteria[3].Source != CampaignReviewCriterionSourceCode {
		t.Fatalf("criterion sources = %q/%q, want ai/code", noBrands.Criteria[0].Source, noBrands.Criteria[3].Source)
	}

	related := ScoreCampaignReviewFindings(reviewScoringInput(&destination), reviewScoringFindings([]string{"Acme"}, []string{"Acme"}, false, ""))
	if related.Points != 0 || !related.Complete {
		t.Fatalf("related score = %+v, want 0 complete points", related)
	}
	assertScoringCriterion(t, related.Criteria, "S03", "clear", 0)
	assertScoringCriterion(t, related.Criteria, "S04", "clear", 0)

	mismatched := ScoreCampaignReviewFindings(reviewScoringInput(&destination), reviewScoringFindings([]string{"Acme"}, nil, false, ""))
	if mismatched.Points != 2 {
		t.Fatalf("mismatched score = %+v, want only S04", mismatched)
	}
	assertScoringCriterion(t, mismatched.Criteria, "S03", "clear", 0)
	assertScoringCriterion(t, mismatched.Criteria, "S04", "matched", 2)
}

func TestScoreCampaignReviewFindingsImmediateAndMissingData(t *testing.T) {
	destination := "https://shop.example/{uid}"
	immediate := ScoreCampaignReviewFindings(reviewScoringInput(&destination), reviewScoringFindings([]string{"Acme"}, []string{"Acme"}, false, "A02"))
	if !immediate.Immediate || immediate.Points != 0 || !immediate.Complete {
		t.Fatalf("immediate score = %+v, want immediate with no points", immediate)
	}
	assertScoringCriterion(t, immediate.Criteria, "A02", "matched", 0)

	noDestination := ScoreCampaignReviewFindings(reviewScoringInput(nil), reviewScoringFindings([]string{"Acme"}, nil, false, ""))
	assertScoringCriterion(t, noDestination.Criteria, "S04", "not_applicable", 0)

	unavailable := ScoreCampaignReviewFindings(reviewScoringInput(&destination), nil)
	if unavailable.Complete || unavailable.Points != 0 {
		t.Fatalf("nil findings score = %+v, want unavailable with no points", unavailable)
	}
	for _, code := range []string{"A01", "A02", "A03", "S03", "S04"} {
		assertScoringCriterion(t, unavailable.Criteria, code, "unavailable", 0)
	}

	incompleteFindings := reviewScoringFindings(nil, nil, false, "")
	incompleteFindings.Detections = incompleteFindings.Detections[:2]
	incomplete := ScoreCampaignReviewFindings(reviewScoringInput(&destination), incompleteFindings)
	if incomplete.Complete {
		t.Fatal("missing detection must make the score incomplete")
	}
	assertScoringCriterion(t, incomplete.Criteria, "A03", "unavailable", 0)
}

func assertScoringCriterion(t *testing.T, criteria []models.CampaignReviewCriterion, code, status string, points int) {
	t.Helper()
	for _, criterion := range criteria {
		if criterion.Code != code {
			continue
		}
		if criterion.Status != status || criterion.Points != points {
			t.Fatalf("%s = %s/%d, want %s/%d", code, criterion.Status, criterion.Points, status, points)
		}
		return
	}
	t.Fatalf("criterion %s missing from %+v", code, criteria)
}

func TestS04RequiresPolicyVerificationOfReportedBrand(t *testing.T) {
	dest := "https://other.example/{uid}"
	in := reviewScoringInput(&dest)
	f := reviewScoringFindings([]string{"Acme"}, []string{"Acme"}, false, "")
	for _, brands := range [][]string{nil, {"another brand"}} {
		in.DestinationPolicyBrands = brands
		score := ScoreCampaignReviewFindings(in, f)
		assertScoringCriterion(t, score.Criteria, "S04", "matched", 2)
	}
}
