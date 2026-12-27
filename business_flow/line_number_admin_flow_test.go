package businessflow

import (
	"context"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/models"
)

type lineNumberPriceFactorRepoStub struct {
	byValueResult    *models.LineNumber
	byFilterResult   []*models.LineNumber
	updated          *models.LineNumber
	batch            []*models.LineNumber
	saved            *models.LineNumber
	listCustomerID   uint
	listActiveByCust bool
	revisions        []*models.LineNumberRevision
}

func (s *lineNumberPriceFactorRepoStub) ListRevisions(context.Context, string) ([]*models.LineNumberRevision, error) {
	return s.revisions, nil
}

func TestAdminLineNumberRevisionHistory(t *testing.T) {
	repo := &lineNumberPriceFactorRepoStub{revisions: []*models.LineNumberRevision{{Revision: 2, LineNumber: "30001", PriceFactor: 2}, {Revision: 1, LineNumber: "30001", PriceFactor: 1}}}
	flow := &AdminLineNumberFlowImpl{lineRepo: repo}
	rows, err := flow.ListRevisions(context.Background(), "line-uuid", nil)
	if err != nil || len(rows) != 2 || rows[0].Revision != 2 || rows[1].PriceFactor != 1 || rows[0].UUID != "line-uuid" {
		t.Fatalf("history = %+v, %v", rows, err)
	}
	repo.revisions = nil
	if _, err := flow.ListRevisions(context.Background(), "missing", nil); !IsLineNumberNotFound(err) {
		t.Fatalf("missing history error = %v", err)
	}
}

func (s *lineNumberPriceFactorRepoStub) ByFilter(context.Context, models.LineNumberFilter, string, int, int) ([]*models.LineNumber, error) {
	return s.byFilterResult, nil
}

func (s *lineNumberPriceFactorRepoStub) Save(_ context.Context, line *models.LineNumber) error {
	s.saved = line
	return nil
}

func (s *lineNumberPriceFactorRepoStub) SaveBatch(context.Context, []*models.LineNumber) error {
	return nil
}

func (s *lineNumberPriceFactorRepoStub) Count(context.Context, models.LineNumberFilter) (int64, error) {
	return 0, nil
}

func (s *lineNumberPriceFactorRepoStub) Exists(context.Context, models.LineNumberFilter) (bool, error) {
	return false, nil
}

func (s *lineNumberPriceFactorRepoStub) ByID(context.Context, uint) (*models.LineNumber, error) {
	return nil, nil
}

func (s *lineNumberPriceFactorRepoStub) ByUUID(context.Context, string) (*models.LineNumber, error) {
	return nil, nil
}

func (s *lineNumberPriceFactorRepoStub) ByValue(context.Context, string) (*models.LineNumber, error) {
	return s.byValueResult, nil
}

func (s *lineNumberPriceFactorRepoStub) ByValueForCustomer(context.Context, uint, string) (*models.LineNumber, error) {
	return s.byValueResult, nil
}

func (s *lineNumberPriceFactorRepoStub) ListActiveByCustomerID(_ context.Context, customerID uint) ([]*models.LineNumber, error) {
	s.listCustomerID = customerID
	s.listActiveByCust = true
	return s.byFilterResult, nil
}

func (s *lineNumberPriceFactorRepoStub) Update(_ context.Context, line *models.LineNumber) error {
	if s.byValueResult != nil {
		current := s.byValueResult
		if line.Name != nil {
			current.Name = line.Name
		}
		if line.Provider != "" {
			current.Provider = line.Provider
		}
		if line.UsageType != "" {
			current.UsageType = line.UsageType
		}
		if line.SmartTargetingColorSelection != "" {
			current.SmartTargetingColorSelection = line.SmartTargetingColorSelection
		}
		if line.PriceFactor != 0 {
			current.PriceFactor = line.PriceFactor
		}
		if line.Priority != nil {
			current.Priority = line.Priority
		}
		if line.IsActive != nil {
			current.IsActive = line.IsActive
		}
		*line = *current
	}
	s.updated = line
	return nil
}

func (s *lineNumberPriceFactorRepoStub) UpdateBatch(_ context.Context, lines []*models.LineNumber) error {
	s.batch = lines
	return nil
}

func TestAdminLineNumberColorSelection(t *testing.T) {
	existing := &models.LineNumber{ID: 12, LineNumber: "30001234", Provider: models.SMSProviderCandoo, SmartTargetingColorSelection: models.SmartTargetingColorBlack}
	repo := &lineNumberPriceFactorRepoStub{byValueResult: existing}
	flow := &AdminLineNumberFlowImpl{lineRepo: repo}
	request := &dto.AdminCreateLineNumberRequest{LineNumber: existing.LineNumber, PriceFactor: 1}
	result, err := flow.Create(context.Background(), request, nil)
	if err != nil || result.SmartTargetingColorSelection != "black" {
		t.Fatalf("omitted selection must preserve existing value: result=%+v err=%v", result, err)
	}
	selection := "white-then-pink"
	request.SmartTargetingColorSelection = &selection
	result, err = flow.Create(context.Background(), request, nil)
	if err != nil || repo.updated.SmartTargetingColorSelection != models.SmartTargetingColorWhiteThenPink || result.SmartTargetingColorSelection != selection {
		t.Fatalf("updated selection: result=%+v err=%v", result, err)
	}
	err = flow.UpdateBatch(context.Background(), &dto.AdminUpdateLineNumbersRequest{Items: []dto.AdminUpdateLineNumberItem{{ID: 12, SmartTargetingColorSelection: &selection}}}, nil)
	if err != nil || len(repo.batch) != 1 || repo.batch[0].SmartTargetingColorSelection != models.SmartTargetingColorWhiteThenPink {
		t.Fatalf("batch selection: %+v, %v", repo.batch, err)
	}
	selection = "invalid"
	if err := flow.UpdateBatch(context.Background(), &dto.AdminUpdateLineNumbersRequest{Items: []dto.AdminUpdateLineNumberItem{{ID: 12, SmartTargetingColorSelection: &selection}}}, nil); err == nil {
		t.Fatal("invalid selection accepted")
	}
}

func TestAdminLineNumberFlowUpdatePriceFactor(t *testing.T) {
	existing := &models.LineNumber{ID: 12, LineNumber: "0912000000", PriceFactor: 1.0}
	repo := &lineNumberPriceFactorRepoStub{byValueResult: existing}
	flow := &AdminLineNumberFlowImpl{lineRepo: repo}

	got, err := flow.UpdatePriceFactor(context.Background(), &dto.AdminUpdateLineNumberPriceFactorRequest{
		LineNumber:  "0912000000",
		PriceFactor: 1.35,
	}, nil)
	if err != nil {
		t.Fatalf("UpdatePriceFactor returned error: %v", err)
	}
	if got == nil {
		t.Fatal("expected updated line number DTO")
	}
	if got.LineNumber != "0912000000" {
		t.Fatalf("line_number = %q, want %q", got.LineNumber, "0912000000")
	}
	if got.PriceFactor != 1.35 {
		t.Fatalf("price_factor = %v, want 1.35", got.PriceFactor)
	}
	if existing.PriceFactor != 1.35 {
		t.Fatalf("record price_factor = %v, want 1.35", existing.PriceFactor)
	}
}

func TestAdminLineNumberUsageType(t *testing.T) {
	tests := []struct {
		name      string
		provider  string
		usageType *string
		existing  *models.LineNumber
		want      models.LineNumberUsageType
		wantErr   bool
	}{
		{
			name:     "candoo defaults to own users",
			provider: string(models.SMSProviderCandoo),
			want:     models.LineNumberUsageOwnUsers,
		},
		{
			name:     "payamsms defaults to advertising",
			provider: string(models.SMSProviderPayamSMS),
			want:     models.LineNumberUsageAdvertising,
		},
		{
			name:      "explicit value overrides provider default",
			provider:  string(models.SMSProviderCandoo),
			usageType: stringPtr("advertising"),
			want:      models.LineNumberUsageAdvertising,
		},
		{
			name:      "explicit value updates existing row",
			provider:  string(models.SMSProviderCandoo),
			usageType: stringPtr("own_users"),
			existing: &models.LineNumber{
				ID:         12,
				LineNumber: "30001234",
				Provider:   models.SMSProviderPayamSMS,
				UsageType:  models.LineNumberUsageAdvertising,
			},
			want: models.LineNumberUsageOwnUsers,
		},
		{
			name:     "omitted value preserves existing row",
			provider: string(models.SMSProviderPayamSMS),
			existing: &models.LineNumber{
				ID:         12,
				LineNumber: "30001234",
				Provider:   models.SMSProviderCandoo,
				UsageType:  models.LineNumberUsageOwnUsers,
			},
			want: models.LineNumberUsageOwnUsers,
		},
		{
			name:      "invalid value is rejected",
			provider:  string(models.SMSProviderPayamSMS),
			usageType: stringPtr("transactional"),
			wantErr:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &lineNumberPriceFactorRepoStub{byValueResult: tt.existing}
			flow := &AdminLineNumberFlowImpl{lineRepo: repo}
			req := &dto.AdminCreateLineNumberRequest{
				LineNumber:  "30009999",
				Provider:    tt.provider,
				UsageType:   tt.usageType,
				PriceFactor: 1,
			}
			result, err := flow.Create(context.Background(), req, nil)
			if tt.wantErr {
				if err == nil || !IsLineNumberUsageTypeInvalid(err) {
					t.Fatalf("expected invalid usage type error, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Create returned error: %v", err)
			}
			if result.UsageType != string(tt.want) {
				t.Fatalf("usage_type = %q, want %q", result.UsageType, tt.want)
			}
		})
	}
}

func TestAdminLineNumberUsageTypeBatchUpdate(t *testing.T) {
	repo := &lineNumberPriceFactorRepoStub{}
	flow := &AdminLineNumberFlowImpl{lineRepo: repo}
	usageType := string(models.LineNumberUsageOwnUsers)
	err := flow.UpdateBatch(context.Background(), &dto.AdminUpdateLineNumbersRequest{
		Items: []dto.AdminUpdateLineNumberItem{{ID: 7, UsageType: &usageType}},
	}, nil)
	if err != nil {
		t.Fatalf("UpdateBatch returned error: %v", err)
	}
	if len(repo.batch) != 1 || repo.batch[0].UsageType != models.LineNumberUsageOwnUsers {
		t.Fatalf("batch usage_type = %+v, want own_users", repo.batch)
	}

	invalid := "transactional"
	err = flow.UpdateBatch(context.Background(), &dto.AdminUpdateLineNumbersRequest{
		Items: []dto.AdminUpdateLineNumberItem{{ID: 7, UsageType: &invalid}},
	}, nil)
	if err == nil || !IsLineNumberUsageTypeInvalid(err) {
		t.Fatalf("expected invalid usage type error, got %v", err)
	}
}

func TestListActiveLineNumbersIncludesUsageType(t *testing.T) {
	repo := &lineNumberPriceFactorRepoStub{byFilterResult: []*models.LineNumber{{
		LineNumber:  "30001234",
		UsageType:   models.LineNumberUsageOwnUsers,
		PriceFactor: 1.25,
	}}}
	flow := NewLineNumberFlow(repo)
	result, err := flow.ListActiveLineNumbers(context.Background(), 5, nil)
	if err != nil {
		t.Fatalf("ListActiveLineNumbers returned error: %v", err)
	}
	if len(result.Items) != 1 || result.Items[0].UsageType != string(models.LineNumberUsageOwnUsers) {
		t.Fatalf("items = %+v, want one own_users line", result.Items)
	}
	if !repo.listActiveByCust || repo.listCustomerID != 5 {
		t.Fatalf("line number list did not query customer scope: used=%t customer=%d", repo.listActiveByCust, repo.listCustomerID)
	}
}
