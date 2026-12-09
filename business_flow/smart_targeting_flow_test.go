package businessflow

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
)

type smartTargetingEvaluationReadStub struct {
	currentScoreCount int64
	err               error
}

func (s *smartTargetingEvaluationReadStub) ByBundleID(context.Context, uint) (*models.CurrentBundleTagEvaluationStatus, error) {
	return nil, s.err
}

func (s *smartTargetingEvaluationReadStub) ListByBundleIDs(context.Context, []uint) ([]*models.CurrentBundleTagEvaluationStatus, error) {
	return nil, s.err
}

func (s *smartTargetingEvaluationReadStub) ByRunID(context.Context, int64) (*models.BundleTagEvaluationRunStatus, error) {
	return nil, s.err
}

func (s *smartTargetingEvaluationReadStub) ListPendingRuns(context.Context, int) ([]*models.BundleTagEvaluationRunStatus, error) {
	return nil, s.err
}

func (s *smartTargetingEvaluationReadStub) ListCurrentScoresByBundleID(
	context.Context,
	uint,
	int,
	int,
) ([]*models.CurrentBundleTagScore, error) {
	return nil, s.err
}

func (s *smartTargetingEvaluationReadStub) CountCurrentScoresByBundleID(context.Context, uint) (int64, error) {
	return s.currentScoreCount, s.err
}

func TestEvaluationAvailableRequiresCurrentScoreRows(t *testing.T) {
	tests := []struct {
		name  string
		count int64
		want  bool
	}{
		{name: "evaluated snapshot", count: 3, want: true},
		{name: "no evaluated tag rows falls back to tags", count: 0, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			flow := &SmartTargetingFlowImpl{
				evaluationRepo: &smartTargetingEvaluationReadStub{currentScoreCount: tt.count},
			}
			got, err := flow.evaluationAvailable(t.Context(), 12)
			if err != nil {
				t.Fatalf("evaluationAvailable() error = %v", err)
			}
			if got != tt.want {
				t.Fatalf("evaluationAvailable() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSmartTargetingPageOffsetRejectsOverflow(t *testing.T) {
	maxSafePage := math.MaxInt/100 + 1
	offset, err := smartTargetingPageOffset(maxSafePage, 100)
	if err != nil {
		t.Fatalf("max safe page rejected: %v", err)
	}
	if offset < 0 {
		t.Fatalf("max safe offset wrapped: %d", offset)
	}
	if _, err := smartTargetingPageOffset(maxSafePage+1, 100); !errors.Is(err, ErrInvalidPage) {
		t.Fatalf("overflowing page error = %v, want ErrInvalidPage", err)
	}
}

func TestSmartTargetingTagListOffsetValidatesCapacity(t *testing.T) {
	capacity := int64(-1)
	_, err := smartTargetingTagListOffset(&dto.ListSmartTargetingTagsRequest{
		Page: 1, PageSize: 20, Capacity: &capacity,
	})
	if !errors.Is(err, ErrSmartTargetingTagCapacityInvalid) {
		t.Fatalf("negative capacity error = %v, want ErrSmartTargetingTagCapacityInvalid", err)
	}

	zero := int64(0)
	offset, err := smartTargetingTagListOffset(&dto.ListSmartTargetingTagsRequest{
		Page: 2, PageSize: 20, Capacity: &zero,
	})
	if err != nil || offset != 20 {
		t.Fatalf("zero capacity offset = (%d, %v), want (20, nil)", offset, err)
	}
}

func TestListAvailableTagsForwardsCapacityFilter(t *testing.T) {
	repo := &samplingSelectedTagRepositoryStub{}
	flow := &SmartTargetingFlowImpl{selectionRepo: repo}
	capacity := int64(100)
	req := &dto.ListSmartTargetingTagsRequest{Page: 1, PageSize: 20, Capacity: &capacity}

	response, err := flow.listAvailableTags(t.Context(), req, smartTargetingTagListSource{bundleID: 7}, 0)
	if err != nil {
		t.Fatalf("listAvailableTags() error = %v", err)
	}
	if response.Pagination.Total != 0 || repo.capacity == nil || *repo.capacity != capacity {
		t.Fatalf("capacity filter was not forwarded: response=%#v repository capacity=%v", response.Pagination, repo.capacity)
	}
}

func TestNormalizeSmartTargetingQueryDefaults(t *testing.T) {
	tests := []struct {
		name      string
		evaluated bool
		execution bool
		wantSort  string
		wantDir   string
	}{
		{
			name:      "execution with Test CTR fallback ordering",
			evaluated: true,
			execution: true,
			wantSort:  "execution_default",
			wantDir:   "desc",
		},
		{name: "execution without evaluation", evaluated: false, execution: true, wantSort: "execution_default", wantDir: "desc"},
		{name: "evaluated", evaluated: true, wantSort: "bundle_persona_fit_score", wantDir: "desc"},
		{name: "not evaluated", evaluated: false, wantSort: "database_order", wantDir: "asc"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			search, sortBy, direction, err := normalizeSmartTargetingQuery("  فارسی  ", "", "", tt.evaluated, tt.execution)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if search != "فارسی" || sortBy != tt.wantSort || direction != tt.wantDir {
				t.Fatalf("got (%q, %q, %q)", search, sortBy, direction)
			}
		})
	}
}

func TestNormalizeSmartTargetingQueryValidation(t *testing.T) {
	if _, _, _, err := normalizeSmartTargetingQuery("", "bundle_persona_fit_score", "desc", false, false); !errors.Is(
		err,
		ErrSmartTargetingScoreUnavailable,
	) {
		t.Fatalf("expected score unavailable, got %v", err)
	}
	if _, _, _, err := normalizeSmartTargetingQuery("", "display_title", "asc", true, false); !errors.Is(
		err,
		ErrSmartTargetingSortInvalid,
	) {
		t.Fatalf("expected invalid sort, got %v", err)
	}
	if _, _, _, err := normalizeSmartTargetingQuery("", "database_order", "asc", false, false); !errors.Is(
		err,
		ErrSmartTargetingSortInvalid,
	) {
		t.Fatalf("expected internal database order to be rejected, got %v", err)
	}
	if _, _, _, err := normalizeSmartTargetingQuery("", "tag_capacity", "sideways", true, false); !errors.Is(
		err,
		ErrSmartTargetingSortInvalid,
	) {
		t.Fatalf("expected invalid direction, got %v", err)
	}
	if _, _, _, err := normalizeSmartTargetingQuery(strings.Repeat("ی", 201), "", "", false, false); !errors.Is(
		err,
		ErrSmartTargetingSearchTooLong,
	) {
		t.Fatalf("expected search-too-long, got %v", err)
	}
	if _, _, _, err := normalizeSmartTargetingQuery("", "execution_default", "desc", true, true); !errors.Is(
		err,
		ErrSmartTargetingSortInvalid,
	) {
		t.Fatalf("expected internal execution default to be rejected, got %v", err)
	}
}

func TestNormalizeSelectedTagIDs(t *testing.T) {
	ids, err := normalizeSelectedTagIDs([]uint{9, 2, 5})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []uint{9, 2, 5}
	for i := range want {
		if ids[i] != want[i] {
			t.Fatalf("got %v, want %v", ids, want)
		}
	}
	if _, err := normalizeSelectedTagIDs(nil); !errors.Is(err, ErrSmartTargetingTagsRequired) {
		t.Fatalf("expected required error, got %v", err)
	}
	if _, err := normalizeSelectedTagIDs([]uint{1, 1}); !errors.Is(err, ErrSmartTargetingTagInvalid) {
		t.Fatalf("expected duplicate error, got %v", err)
	}
	if _, err := normalizeSelectedTagIDs([]uint{0}); !errors.Is(err, ErrSmartTargetingTagInvalid) {
		t.Fatalf("expected invalid-tag error, got %v", err)
	}
}

func TestCanonicalSmartTargetingCapacityTagIDsDoesNotChangeSelectionOrder(t *testing.T) {
	selected := []uint{9, 2, 5}
	canonical := canonicalSmartTargetingCapacityTagIDs(selected)
	if len(canonical) != 3 || canonical[0] != 2 || canonical[1] != 5 || canonical[2] != 9 {
		t.Fatalf("canonical capacity IDs = %v, want [2 5 9]", canonical)
	}
	if selected[0] != 9 || selected[1] != 2 || selected[2] != 5 {
		t.Fatalf("selection order mutated to %v", selected)
	}
}

func TestSelectionResponsePreservesRepositoryOrder(t *testing.T) {
	response := selectionResponse([]*models.CampaignSelectedTag{
		{TagID: 9, SelectionOrder: 0},
		{TagID: 2, SelectionOrder: 1},
		{TagID: 5, SelectionOrder: 2},
	}, &models.CampaignSelectedTagSummary{SelectedTagCount: 3})
	want := []uint{9, 2, 5}
	if len(response.SelectedTagIDs) != len(want) {
		t.Fatalf("selected tag IDs = %v, want %v", response.SelectedTagIDs, want)
	}
	for i := range want {
		if response.SelectedTagIDs[i] != want[i] {
			t.Fatalf("selected tag IDs = %v, want %v", response.SelectedTagIDs, want)
		}
	}
}

func TestSmartTargetingTagItemMapsEveryField(t *testing.T) {
	displayTitle := "Display title"
	audiencePersona := "Audience persona"
	capacity := int64(123)
	fitScore := 87.5
	evaluationRunID := int64(15)
	fitLevel := "high"
	relationType := "direct"
	reason := "Strong match"
	testCTR := 0.12
	overallCTR := 0.34
	row := &models.SmartTargetingTagRow{
		TagID:                   9,
		TagName:                 "tag-name",
		TagDisplayTitle:         &displayTitle,
		TagAudiencePersona:      &audiencePersona,
		TagAudienceCount:        &capacity,
		BundlePersonaFitScore:   &fitScore,
		EvaluationRunID:         &evaluationRunID,
		FitLevel:                &fitLevel,
		RelationType:            &relationType,
		Reason:                  &reason,
		TestPhaseAvgCTR:         &testCTR,
		OverallAvgCTR:           &overallCTR,
		UsedInBundle:            true,
		Selected:                true,
		UsedInCampaign:          true,
		AttributedAudienceCount: 4,
	}

	got := smartTargetingTagItem(row)
	if got.TagID != row.TagID ||
		got.TagDisplayTitle != row.TagDisplayTitle ||
		got.TagCapacity != row.TagAudienceCount ||
		got.BundlePersonaFitScore != row.BundlePersonaFitScore ||
		got.EvaluationRunID != row.EvaluationRunID ||
		got.FitLevel != row.FitLevel ||
		got.RelationType != row.RelationType ||
		got.TestPhaseAvgCTR != row.TestPhaseAvgCTR ||
		got.OverallAvgCTR != row.OverallAvgCTR ||
		got.UsedInBundle != row.UsedInBundle ||
		got.Selected != row.Selected ||
		got.UsedInCampaign != row.UsedInCampaign ||
		got.AttributedAudienceCount != row.AttributedAudienceCount {
		t.Fatalf("incomplete Smart Targeting tag mapping: %#v", got)
	}
}

func TestCampaignAudienceTargetingMethod(t *testing.T) {
	if got := campaignAudienceTargetingMethod(models.CampaignSpec{}); got != models.CampaignAudienceTargetingStandard {
		t.Fatalf("legacy campaign method = %q", got)
	}
	smart := models.CampaignAudienceTargetingSmart
	if got := campaignAudienceTargetingMethod(models.CampaignSpec{AudienceTargetingMethod: &smart}); got != smart {
		t.Fatalf("smart campaign method = %q", got)
	}
	excelUUID := "4a54766e-4330-4cff-8658-bcd3c742b469"
	if got := campaignAudienceTargetingMethod(models.CampaignSpec{TargetAudienceExcelFileUUID: &excelUUID}); got != models.CampaignAudienceTargetingExcel {
		t.Fatalf("legacy Excel campaign method = %q", got)
	}
	if got := campaignAudienceTargetingMethod(models.CampaignSpec{
		AudienceTargetingMethod:     &smart,
		TargetAudienceExcelFileUUID: &excelUUID,
	}); got != models.CampaignAudienceTargetingSmart {
		t.Fatalf("Smart priority campaign method = %q", got)
	}
	standard := models.CampaignAudienceTargetingStandard
	if got := campaignAudienceTargetingMethod(models.CampaignSpec{
		AudienceTargetingMethod:     &standard,
		TargetAudienceExcelFileUUID: &excelUUID,
	}); got != models.CampaignAudienceTargetingStandard {
		t.Fatalf("explicit standard campaign method = %q", got)
	}
}

func TestResolveAudienceTargetingMethodBackwardCompatibility(t *testing.T) {
	excelUUID := "4a54766e-4330-4cff-8658-bcd3c742b469"
	got, err := resolveAudienceTargetingMethod(nil, &excelUUID)
	if err != nil || got != models.CampaignAudienceTargetingExcel {
		t.Fatalf("legacy Excel payload = (%q, %v)", got, err)
	}

	standard := models.CampaignAudienceTargetingStandard
	got, err = resolveAudienceTargetingMethod(&standard, &excelUUID)
	if err != nil || got != models.CampaignAudienceTargetingStandard {
		t.Fatalf("explicit standard-plus-file payload = (%q, %v)", got, err)
	}

	smart := models.CampaignAudienceTargetingSmart
	got, err = resolveAudienceTargetingMethod(&smart, &excelUUID)
	if err != nil || got != models.CampaignAudienceTargetingSmart {
		t.Fatalf("Smart-plus-file payload = (%q, %v)", got, err)
	}
	excel := models.CampaignAudienceTargetingExcel
	got, err = resolveAudienceTargetingMethodWithSelectedTags(&excel, []uint{9}, &excelUUID)
	if err != nil || got != models.CampaignAudienceTargetingExcel {
		t.Fatalf("explicit Excel-plus-selected-tags payload = (%q, %v)", got, err)
	}

	got, err = resolveAudienceTargetingMethodWithSelectedTags(nil, []uint{9}, &excelUUID)
	if err != nil || got != models.CampaignAudienceTargetingSmart {
		t.Fatalf("method-less Smart-plus-file payload = (%q, %v)", got, err)
	}
}

func TestValidateCreateSmartTargetingAllowsEmptyLevelsAndRequiresTags(t *testing.T) {
	title := "Smart campaign"
	phase := models.CampaignPhaseExecution.String()
	platform := models.CampaignPlatformSMS
	method := models.CampaignAudienceTargetingSmart
	bundleID := uint(1)
	emptyLevel1 := ""
	req := &dto.CreateCampaignRequest{
		CustomerID:              1,
		Title:                   &title,
		Level1:                  &emptyLevel1,
		Level2s:                 []string{""},
		Level3s:                 []string{""},
		BundleID:                &bundleID,
		Phase:                   &phase,
		Platform:                &platform,
		AudienceTargetingMethod: &method,
		SelectedTagIDs:          []uint{9},
	}

	flow := &CampaignFlowImpl{}
	if err := flow.validateCreateCampaignRequest(t.Context(), req); err != nil {
		t.Fatalf("Smart request with empty levels failed: %v", err)
	}

	req.SelectedTagIDs = nil
	if err := flow.validateCreateCampaignRequest(t.Context(), req); !errors.Is(err, ErrSmartTargetingTagsRequired) {
		t.Fatalf("Smart request without tags error = %v", err)
	}
}

type smartTargetingCampaignRepoStub struct {
	repository.CampaignRepository
	campaign *models.Campaign
	err      error
}

func (s *smartTargetingCampaignRepoStub) ByUUID(context.Context, string) (*models.Campaign, error) {
	return s.campaign, s.err
}

type smartTargetingBundleRepoStub struct {
	repository.BundleRepository
	bundle *models.Bundle
}

func (s *smartTargetingBundleRepoStub) ByID(context.Context, uint) (*models.Bundle, error) {
	return s.bundle, nil
}

const smartTargetingTestCampaignUUID = "4a54766e-4330-4cff-8658-bcd3c742b469"

func TestBundleSelectedCampaignUUIDValidatesRequiredContext(t *testing.T) {
	tests := []struct {
		name    string
		used    bool
		uuid    string
		want    string
		wantErr bool
	}{
		{name: "filter requires campaign context", used: true, uuid: "   ", wantErr: true},
		{name: "trims supplied context", used: true, uuid: "  " + smartTargetingTestCampaignUUID + "  ", want: smartTargetingTestCampaignUUID},
		{name: "context stays optional", uuid: ""},
		{name: "context without filter", uuid: smartTargetingTestCampaignUUID, want: smartTargetingTestCampaignUUID},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := bundleSelectedCampaignUUID(&dto.ListSmartTargetingTagsRequest{
				SelectedCampaignUUID: tt.uuid,
				UsedInCampaignOnly:   tt.used,
			})
			if tt.wantErr {
				if !errors.Is(err, ErrSelectedCampaignUUIDRequired) {
					t.Fatalf("error = %v, want ErrSelectedCampaignUUIDRequired", err)
				}
				var businessErr *BusinessError
				if !errors.As(err, &businessErr) || businessErr.Code != "MISSING_SELECTED_CAMPAIGN_UUID" {
					t.Fatalf("business error = %v, want MISSING_SELECTED_CAMPAIGN_UUID", err)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("selected campaign UUID = (%q, %v), want (%q, nil)", got, err, tt.want)
			}
		})
	}
}

func TestSelectedBundleCampaignRejectsForeignCampaign(t *testing.T) {
	bundleID := uint(7)
	otherBundleID := uint(8)
	tests := []struct {
		name     string
		campaign *models.Campaign
		wantID   uint
		wantErr  error
	}{
		{
			name:     "campaign in requested bundle",
			campaign: &models.Campaign{ID: 77, CustomerID: 5, BundleID: &bundleID},
			wantID:   77,
		},
		{
			name:     "campaign in another bundle",
			campaign: &models.Campaign{ID: 78, CustomerID: 5, BundleID: &otherBundleID},
			wantErr:  ErrCampaignBundleMismatch,
		},
		{
			name:     "campaign owned by another customer",
			campaign: &models.Campaign{ID: 79, CustomerID: 6, BundleID: &bundleID},
			wantErr:  ErrCampaignAccessDenied,
		},
		{name: "campaign not found", wantErr: ErrCampaignNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			flow := &SmartTargetingFlowImpl{campaignRepo: &smartTargetingCampaignRepoStub{campaign: tt.campaign}}
			got, err := flow.selectedBundleCampaign(t.Context(), 5, bundleID, smartTargetingTestCampaignUUID)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("error = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil || got != tt.wantID {
				t.Fatalf("campaign ID = (%d, %v), want (%d, nil)", got, err, tt.wantID)
			}
		})
	}
}

func TestListBundleTagsAppliesCampaignSelectionContext(t *testing.T) {
	bundleID := uint(7)
	bundle := &models.Bundle{ID: bundleID, CustomerID: 5}
	campaign := &models.Campaign{ID: 77, CustomerID: 5, BundleID: &bundleID}
	selection := &samplingSelectedTagRepositoryStub{selected: []*models.CampaignSelectedTag{
		{TagID: 9, SelectionOrder: 0},
		{TagID: 2, SelectionOrder: 1},
	}}
	flow := &SmartTargetingFlowImpl{
		campaignRepo:   &smartTargetingCampaignRepoStub{campaign: campaign},
		bundleRepo:     &smartTargetingBundleRepoStub{bundle: bundle},
		selectionRepo:  selection,
		evaluationRepo: &smartTargetingEvaluationReadStub{},
	}

	response, err := flow.ListBundleTags(t.Context(), &dto.ListSmartTargetingTagsRequest{
		CustomerID:           5,
		BundleID:             bundleID,
		SelectedCampaignUUID: "  " + smartTargetingTestCampaignUUID + " ",
		UsedInCampaignOnly:   true,
		Page:                 1,
		PageSize:             20,
	})
	if err != nil {
		t.Fatalf("ListBundleTags() error = %v", err)
	}
	if selection.campaignID != campaign.ID || selection.bundleID != bundleID || !selection.usedInCampaignOnly {
		t.Fatalf("repository context = (campaign %d, bundle %d, used %t), want (77, 7, true)",
			selection.campaignID, selection.bundleID, selection.usedInCampaignOnly)
	}
	if len(response.SelectedTagIDs) != 2 || response.SelectedTagIDs[0] != 9 || response.SelectedTagIDs[1] != 2 {
		t.Fatalf("selected tag IDs = %v, want [9 2]", response.SelectedTagIDs)
	}
	if response.Summary.SelectedTagCount != 2 {
		t.Fatalf("selection summary = %#v, want 2 selected tags", response.Summary)
	}
	if response.EffectiveSortBy != "database_order" || response.EffectiveSortDirection != "asc" {
		t.Fatalf("bundle default ordering = (%q, %q), want database_order asc",
			response.EffectiveSortBy, response.EffectiveSortDirection)
	}
}

func TestListBundleTagsWithoutCampaignContextKeepsEmptySelection(t *testing.T) {
	bundle := &models.Bundle{ID: 7, CustomerID: 5}
	selection := &samplingSelectedTagRepositoryStub{selected: []*models.CampaignSelectedTag{{TagID: 9}}}
	flow := &SmartTargetingFlowImpl{
		campaignRepo:   &smartTargetingCampaignRepoStub{},
		bundleRepo:     &smartTargetingBundleRepoStub{bundle: bundle},
		selectionRepo:  selection,
		evaluationRepo: &smartTargetingEvaluationReadStub{},
	}

	response, err := flow.ListBundleTags(t.Context(), &dto.ListSmartTargetingTagsRequest{
		CustomerID: 5, BundleID: 7, Page: 1, PageSize: 20,
	})
	if err != nil {
		t.Fatalf("ListBundleTags() error = %v", err)
	}
	if response.SelectedTagIDs == nil || len(response.SelectedTagIDs) != 0 {
		t.Fatalf("selected tag IDs = %#v, want an empty non-nil slice", response.SelectedTagIDs)
	}
	if response.Summary.SelectedTagCount != 0 || response.Summary.SelectedRawCapacity != 0 {
		t.Fatalf("selection summary = %#v, want zero values", response.Summary)
	}
	if selection.campaignID != 0 || selection.usedInCampaignOnly {
		t.Fatalf("selection data was queried without campaign context: %#v", selection)
	}
}

func TestListBundleTagsRejectsUsedInCampaignWithoutCampaignUUID(t *testing.T) {
	flow := &SmartTargetingFlowImpl{}
	_, err := flow.ListBundleTags(t.Context(), &dto.ListSmartTargetingTagsRequest{
		CustomerID: 5, BundleID: 7, UsedInCampaignOnly: true, Page: 1, PageSize: 20,
	})
	if !errors.Is(err, ErrSelectedCampaignUUIDRequired) {
		t.Fatalf("error = %v, want ErrSelectedCampaignUUIDRequired", err)
	}
	var businessErr *BusinessError
	if !errors.As(err, &businessErr) || businessErr.Code != "MISSING_SELECTED_CAMPAIGN_UUID" {
		t.Fatalf("business error = %v, want MISSING_SELECTED_CAMPAIGN_UUID", err)
	}
}

func TestListBundleTagsRejectsCampaignFromAnotherBundle(t *testing.T) {
	requestedBundleID := uint(7)
	otherBundleID := uint(8)
	selection := &samplingSelectedTagRepositoryStub{}
	flow := &SmartTargetingFlowImpl{
		campaignRepo: &smartTargetingCampaignRepoStub{campaign: &models.Campaign{
			ID: 78, CustomerID: 5, BundleID: &otherBundleID,
		}},
		bundleRepo:     &smartTargetingBundleRepoStub{bundle: &models.Bundle{ID: requestedBundleID, CustomerID: 5}},
		selectionRepo:  selection,
		evaluationRepo: &smartTargetingEvaluationReadStub{},
	}

	_, err := flow.ListBundleTags(t.Context(), &dto.ListSmartTargetingTagsRequest{
		CustomerID:           5,
		BundleID:             requestedBundleID,
		SelectedCampaignUUID: smartTargetingTestCampaignUUID,
		Page:                 1,
		PageSize:             20,
	})
	if !errors.Is(err, ErrCampaignBundleMismatch) {
		t.Fatalf("error = %v, want ErrCampaignBundleMismatch", err)
	}
	if selection.campaignID != 0 || selection.bundleID != 0 {
		t.Fatalf("tag list ran before mismatch rejection: %#v", selection)
	}
}

func TestListTagsPopulatesSelectionForCampaignRoute(t *testing.T) {
	bundleID := uint(7)
	method := models.CampaignAudienceTargetingSmart
	campaign := &models.Campaign{
		ID:         77,
		BundleID:   &bundleID,
		CustomerID: 5,
		Phase:      models.CampaignPhaseExecution,
		Spec:       models.CampaignSpec{AudienceTargetingMethod: &method},
	}
	selection := &samplingSelectedTagRepositoryStub{selected: []*models.CampaignSelectedTag{{TagID: 5}}}
	flow := &SmartTargetingFlowImpl{
		campaignRepo:   &smartTargetingCampaignRepoStub{campaign: campaign},
		selectionRepo:  selection,
		evaluationRepo: &smartTargetingEvaluationReadStub{currentScoreCount: 2},
	}

	response, err := flow.ListTags(t.Context(), &dto.ListSmartTargetingTagsRequest{
		CustomerID: 5, CampaignUUID: smartTargetingTestCampaignUUID, Page: 1, PageSize: 20,
	})
	if err != nil {
		t.Fatalf("ListTags() error = %v", err)
	}
	if selection.campaignID != campaign.ID || selection.usedInCampaignOnly {
		t.Fatalf("campaign route selection context = %#v, want campaign 77 without the bundle filter", selection)
	}
	if len(response.SelectedTagIDs) != 1 || response.SelectedTagIDs[0] != 5 {
		t.Fatalf("selected tag IDs = %v, want [5]", response.SelectedTagIDs)
	}
	if response.EffectiveSortBy != "execution_default" || response.EffectiveSortDirection != "desc" {
		t.Fatalf("execution ordering = (%q, %q), want execution_default desc",
			response.EffectiveSortBy, response.EffectiveSortDirection)
	}
}
