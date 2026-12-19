package businessflow

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
)

type customerLineNumberRepoStub struct {
	listFn                 func(context.Context, models.CustomerLineNumberFilter, int, int) ([]*models.CustomerLineNumberAssignment, bool, error)
	customerExistsFn       func(context.Context, uint) (bool, error)
	lineNumberExistsFn     func(context.Context, uint) (bool, error)
	createFn               func(context.Context, uint, uint) error
	deleteFn               func(context.Context, uint, uint) (bool, error)
	deleteAllForCustomerFn func(context.Context, uint) (int64, error)
}

func (s *customerLineNumberRepoStub) List(
	ctx context.Context,
	filter models.CustomerLineNumberFilter,
	offset, limit int,
) ([]*models.CustomerLineNumberAssignment, bool, error) {
	if s.listFn == nil {
		return nil, false, nil
	}
	return s.listFn(ctx, filter, offset, limit)
}

func (s *customerLineNumberRepoStub) CustomerExists(ctx context.Context, customerID uint) (bool, error) {
	if s.customerExistsFn == nil {
		return false, nil
	}
	return s.customerExistsFn(ctx, customerID)
}

func (s *customerLineNumberRepoStub) LineNumberExists(ctx context.Context, lineNumberID uint) (bool, error) {
	if s.lineNumberExistsFn == nil {
		return false, nil
	}
	return s.lineNumberExistsFn(ctx, lineNumberID)
}

func (s *customerLineNumberRepoStub) Create(ctx context.Context, customerID, lineNumberID uint) error {
	if s.createFn == nil {
		return nil
	}
	return s.createFn(ctx, customerID, lineNumberID)
}

func (s *customerLineNumberRepoStub) Delete(ctx context.Context, customerID, lineNumberID uint) (bool, error) {
	if s.deleteFn == nil {
		return false, nil
	}
	return s.deleteFn(ctx, customerID, lineNumberID)
}

func (s *customerLineNumberRepoStub) DeleteAllForCustomer(ctx context.Context, customerID uint) (int64, error) {
	if s.deleteAllForCustomerFn == nil {
		return 0, nil
	}
	return s.deleteAllForCustomerFn(ctx, customerID)
}

func assignmentUintPtr(value uint) *uint { return &value }
func assignmentBoolPtr(value bool) *bool { return &value }

func businessCode(err error) string {
	var be *BusinessError
	if errors.As(err, &be) {
		return be.Code
	}
	return ""
}

func TestAdminLineNumberAssignmentFlowList(t *testing.T) {
	createdAt := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	name := "Sales line"
	active := true
	var gotFilter models.CustomerLineNumberFilter
	var gotOffset, gotLimit int
	repo := &customerLineNumberRepoStub{
		listFn: func(
			_ context.Context,
			filter models.CustomerLineNumberFilter,
			offset, limit int,
		) ([]*models.CustomerLineNumberAssignment, bool, error) {
			gotFilter = filter
			gotOffset = offset
			gotLimit = limit
			return []*models.CustomerLineNumberAssignment{
				{
					ID:           9,
					CustomerID:   5,
					LineNumberID: 7,
					LineNumber:   "30001234",
					Name:         &name,
					Provider:     models.SMSProviderCandoo,
					UsageType:    models.LineNumberUsageOwnUsers,
					IsActive:     &active,
					CreatedAt:    createdAt,
				},
				nil,
			}, true, nil
		},
	}
	flow := NewAdminLineNumberAssignmentFlow(repo)
	resp, err := flow.List(context.Background(), &dto.AdminLineNumberAssignmentsListRequest{
		CustomerID:   assignmentUintPtr(5),
		LineNumberID: assignmentUintPtr(7),
		IsActive:     assignmentBoolPtr(true),
		Page:         2,
		PageSize:     2,
	})
	if err != nil {
		t.Fatalf("List returned error: %v", err)
	}
	if gotFilter.CustomerID == nil || *gotFilter.CustomerID != 5 ||
		gotFilter.LineNumberID == nil || *gotFilter.LineNumberID != 7 ||
		gotFilter.IsActive == nil || !*gotFilter.IsActive {
		t.Fatalf("unexpected filter: %+v", gotFilter)
	}
	if gotOffset != 2 || gotLimit != 2 {
		t.Fatalf("offset/limit = %d/%d, want 2/2", gotOffset, gotLimit)
	}
	if len(resp.Items) != 1 {
		t.Fatalf("items len = %d, want 1", len(resp.Items))
	}
	item := resp.Items[0]
	if item.ID != 9 || item.CustomerID != 5 || item.LineNumberID != 7 ||
		item.LineNumber != "30001234" || item.Name == nil || *item.Name != "Sales line" ||
		item.Provider != "candoo" || item.UsageType != "own_users" ||
		item.IsActive == nil || !*item.IsActive || !item.CreatedAt.Equal(createdAt) {
		t.Fatalf("unexpected item: %+v", item)
	}
	if resp.Page != 2 || resp.PageSize != 2 || !resp.HasMore {
		t.Fatalf("unexpected pagination: %+v", resp)
	}
}

func TestAdminLineNumberAssignmentFlowListDefaults(t *testing.T) {
	var gotOffset, gotLimit int
	repo := &customerLineNumberRepoStub{
		listFn: func(
			_ context.Context,
			_ models.CustomerLineNumberFilter,
			offset, limit int,
		) ([]*models.CustomerLineNumberAssignment, bool, error) {
			gotOffset = offset
			gotLimit = limit
			return nil, false, nil
		},
	}
	flow := NewAdminLineNumberAssignmentFlow(repo)
	resp, err := flow.List(context.Background(), nil)
	if err != nil {
		t.Fatalf("List returned error: %v", err)
	}
	if gotOffset != 0 || gotLimit != adminLineNumberAssignmentDefaultPageSize {
		t.Fatalf("offset/limit = %d/%d, want 0/%d", gotOffset, gotLimit, adminLineNumberAssignmentDefaultPageSize)
	}
	if resp.Page != 1 || resp.PageSize != adminLineNumberAssignmentDefaultPageSize {
		t.Fatalf("unexpected defaults: %+v", resp)
	}
	if resp.Items == nil {
		t.Fatal("items must be an empty non-nil slice")
	}
}

func TestAdminLineNumberAssignmentFlowListRejectsInvalidInput(t *testing.T) {
	called := false
	repo := &customerLineNumberRepoStub{
		listFn: func(
			context.Context,
			models.CustomerLineNumberFilter,
			int, int,
		) ([]*models.CustomerLineNumberAssignment, bool, error) {
			called = true
			return nil, false, nil
		},
	}
	flow := NewAdminLineNumberAssignmentFlow(repo)
	cases := []struct {
		name string
		req  *dto.AdminLineNumberAssignmentsListRequest
	}{
		{name: "zero customer", req: &dto.AdminLineNumberAssignmentsListRequest{CustomerID: assignmentUintPtr(0)}},
		{name: "zero line", req: &dto.AdminLineNumberAssignmentsListRequest{LineNumberID: assignmentUintPtr(0)}},
		{name: "negative page", req: &dto.AdminLineNumberAssignmentsListRequest{Page: -1}},
		{name: "page size too large", req: &dto.AdminLineNumberAssignmentsListRequest{PageSize: 101}},
		{name: "overflow offset", req: &dto.AdminLineNumberAssignmentsListRequest{Page: int(^uint(0) >> 1), PageSize: 2}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			called = false
			resp, err := flow.List(context.Background(), tc.req)
			if err == nil || resp != nil {
				t.Fatalf("List() = %+v, %v; want validation error", resp, err)
			}
			if businessCode(err) != "VALIDATION_ERROR" {
				t.Fatalf("code = %q, want VALIDATION_ERROR", businessCode(err))
			}
			if called {
				t.Fatal("repository must not be called for invalid input")
			}
		})
	}
}

func TestAdminLineNumberAssignmentFlowListPropagatesRepositoryError(t *testing.T) {
	repoErr := errors.New("database unavailable")
	repo := &customerLineNumberRepoStub{
		listFn: func(
			context.Context,
			models.CustomerLineNumberFilter,
			int, int,
		) ([]*models.CustomerLineNumberAssignment, bool, error) {
			return nil, false, repoErr
		},
	}
	flow := NewAdminLineNumberAssignmentFlow(repo)
	resp, err := flow.List(context.Background(), &dto.AdminLineNumberAssignmentsListRequest{})
	if err == nil || resp != nil {
		t.Fatalf("List() = %+v, %v; want error", resp, err)
	}
	if businessCode(err) != "LINE_NUMBER_ASSIGNMENT_LIST_FAILED" {
		t.Fatalf("code = %q, want LINE_NUMBER_ASSIGNMENT_LIST_FAILED", businessCode(err))
	}
	if !errors.Is(err, repoErr) {
		t.Fatalf("repository error was not preserved: %v", err)
	}
}

func TestAdminLineNumberAssignmentFlowAssignProcessesPairsIndependently(t *testing.T) {
	customers := map[uint]bool{1: true, 2: true, 3: false}
	lines := map[uint]bool{10: true, 11: true, 12: false}
	assigned := map[[2]uint]bool{{1, 10}: true}
	repo := &customerLineNumberRepoStub{
		customerExistsFn: func(_ context.Context, id uint) (bool, error) {
			return customers[id], nil
		},
		lineNumberExistsFn: func(_ context.Context, id uint) (bool, error) {
			return lines[id], nil
		},
		createFn: func(_ context.Context, customerID, lineNumberID uint) error {
			pair := [2]uint{customerID, lineNumberID}
			if assigned[pair] {
				return repository.ErrCustomerLineNumberAlreadyExists
			}
			assigned[pair] = true
			return nil
		},
	}
	flow := NewAdminLineNumberAssignmentFlow(repo)
	resp, err := flow.Assign(context.Background(), &dto.AdminLineNumberAssignmentRequest{
		Items: []dto.AdminLineNumberAssignmentPair{
			{CustomerID: 1, LineNumberID: 10},
			{CustomerID: 1, LineNumberID: 11},
			{CustomerID: 1, LineNumberID: 11},
			{CustomerID: 3, LineNumberID: 10},
			{CustomerID: 2, LineNumberID: 12},
		},
	})
	if err != nil {
		t.Fatalf("Assign returned error: %v", err)
	}
	want := []dto.AdminLineNumberAssignmentResult{
		{CustomerID: 1, LineNumberID: 10, Status: dto.LineNumberAssignmentStatusAlreadyAssigned},
		{CustomerID: 1, LineNumberID: 11, Status: dto.LineNumberAssignmentStatusAssigned},
		{CustomerID: 1, LineNumberID: 11, Status: dto.LineNumberAssignmentStatusAlreadyAssigned},
		{CustomerID: 3, LineNumberID: 10, Status: dto.LineNumberAssignmentStatusCustomerNotFound},
		{CustomerID: 2, LineNumberID: 12, Status: dto.LineNumberAssignmentStatusLineNumberNotFound},
	}
	if len(resp.Results) != len(want) {
		t.Fatalf("results len = %d, want %d", len(resp.Results), len(want))
	}
	for i := range want {
		if resp.Results[i] != want[i] {
			t.Fatalf("result[%d] = %+v, want %+v", i, resp.Results[i], want[i])
		}
	}
}

func TestAdminLineNumberAssignmentFlowAssignReportsInternalErrorAndPropagates(t *testing.T) {
	customerErr := errors.New("customer lookup failed")
	createErr := errors.New("insert failed")
	repo := &customerLineNumberRepoStub{
		customerExistsFn: func(_ context.Context, id uint) (bool, error) {
			if id == 1 {
				return false, customerErr
			}
			return true, nil
		},
		lineNumberExistsFn: func(context.Context, uint) (bool, error) {
			return true, nil
		},
		createFn: func(_ context.Context, customerID, _ uint) error {
			if customerID == 3 {
				return createErr
			}
			return nil
		},
	}
	flow := NewAdminLineNumberAssignmentFlow(repo)
	resp, err := flow.Assign(context.Background(), &dto.AdminLineNumberAssignmentRequest{
		Items: []dto.AdminLineNumberAssignmentPair{
			{CustomerID: 1, LineNumberID: 10},
			{CustomerID: 2, LineNumberID: 10},
			{CustomerID: 3, LineNumberID: 10},
		},
	})
	if err == nil {
		t.Fatal("expected internal assignment errors to propagate")
	}
	if businessCode(err) != "LINE_NUMBER_ASSIGNMENT_FAILED" {
		t.Fatalf("code = %q, want LINE_NUMBER_ASSIGNMENT_FAILED", businessCode(err))
	}
	if !errors.Is(err, customerErr) || !errors.Is(err, createErr) {
		t.Fatalf("internal errors were not preserved: %v", err)
	}
	if resp == nil {
		t.Fatal("expected partial results alongside the error")
	}
	wantStatuses := []string{
		dto.LineNumberAssignmentStatusInternalError,
		dto.LineNumberAssignmentStatusAssigned,
		dto.LineNumberAssignmentStatusInternalError,
	}
	if len(resp.Results) != len(wantStatuses) {
		t.Fatalf("results len = %d, want %d", len(resp.Results), len(wantStatuses))
	}
	for i, status := range wantStatuses {
		if resp.Results[i].Status != status {
			t.Fatalf("result[%d].status = %q, want %q", i, resp.Results[i].Status, status)
		}
	}
}

func TestAdminLineNumberAssignmentFlowBatchValidation(t *testing.T) {
	repoCalled := false
	repo := &customerLineNumberRepoStub{
		customerExistsFn: func(context.Context, uint) (bool, error) {
			repoCalled = true
			return true, nil
		},
	}
	flow := NewAdminLineNumberAssignmentFlow(repo)
	cases := []*dto.AdminLineNumberAssignmentRequest{
		nil,
		{},
		{Items: []dto.AdminLineNumberAssignmentPair{{CustomerID: 0, LineNumberID: 1}}},
		{Items: []dto.AdminLineNumberAssignmentPair{{CustomerID: 1, LineNumberID: 0}}},
	}
	for i, req := range cases {
		for _, call := range []string{"assign", "deassign"} {
			repoCalled = false
			var err error
			if call == "assign" {
				_, err = flow.Assign(context.Background(), req)
			} else {
				_, err = flow.Deassign(context.Background(), req)
			}
			if err == nil || businessCode(err) != "VALIDATION_ERROR" {
				t.Fatalf("case %d %s: err = %v, want VALIDATION_ERROR", i, call, err)
			}
			if repoCalled {
				t.Fatalf("case %d %s: repository must not be called", i, call)
			}
		}
	}
}

func TestAdminLineNumberAssignmentFlowDeassignProcessesPairsIndependently(t *testing.T) {
	customers := map[uint]bool{1: true, 2: true, 3: false}
	lines := map[uint]bool{10: true, 11: true, 12: false}
	removed := map[[2]uint]bool{{1, 10}: true}
	repo := &customerLineNumberRepoStub{
		customerExistsFn: func(_ context.Context, id uint) (bool, error) {
			return customers[id], nil
		},
		lineNumberExistsFn: func(_ context.Context, id uint) (bool, error) {
			return lines[id], nil
		},
		deleteFn: func(_ context.Context, customerID, lineNumberID uint) (bool, error) {
			pair := [2]uint{customerID, lineNumberID}
			if removed[pair] {
				delete(removed, pair)
				return true, nil
			}
			return false, nil
		},
	}
	flow := NewAdminLineNumberAssignmentFlow(repo)
	resp, err := flow.Deassign(context.Background(), &dto.AdminLineNumberAssignmentRequest{
		Items: []dto.AdminLineNumberAssignmentPair{
			{CustomerID: 1, LineNumberID: 10},
			{CustomerID: 1, LineNumberID: 10},
			{CustomerID: 1, LineNumberID: 11},
			{CustomerID: 3, LineNumberID: 10},
			{CustomerID: 2, LineNumberID: 12},
		},
	})
	if err != nil {
		t.Fatalf("Deassign returned error: %v", err)
	}
	want := []dto.AdminLineNumberAssignmentResult{
		{CustomerID: 1, LineNumberID: 10, Status: dto.LineNumberAssignmentStatusDeassigned},
		{CustomerID: 1, LineNumberID: 10, Status: dto.LineNumberAssignmentStatusAlreadyDeassigned},
		{CustomerID: 1, LineNumberID: 11, Status: dto.LineNumberAssignmentStatusAlreadyDeassigned},
		{CustomerID: 3, LineNumberID: 10, Status: dto.LineNumberAssignmentStatusCustomerNotFound},
		{CustomerID: 2, LineNumberID: 12, Status: dto.LineNumberAssignmentStatusLineNumberNotFound},
	}
	if len(resp.Results) != len(want) {
		t.Fatalf("results len = %d, want %d", len(resp.Results), len(want))
	}
	for i := range want {
		if resp.Results[i] != want[i] {
			t.Fatalf("result[%d] = %+v, want %+v", i, resp.Results[i], want[i])
		}
	}
}

func TestAdminLineNumberAssignmentFlowDeassignReportsInternalErrorAndPropagates(t *testing.T) {
	lineLookupErr := errors.New("line lookup failed")
	deleteErr := errors.New("delete failed")
	repo := &customerLineNumberRepoStub{
		customerExistsFn: func(context.Context, uint) (bool, error) {
			return true, nil
		},
		lineNumberExistsFn: func(_ context.Context, id uint) (bool, error) {
			if id == 11 {
				return false, lineLookupErr
			}
			return true, nil
		},
		deleteFn: func(_ context.Context, customerID, _ uint) (bool, error) {
			if customerID == 2 {
				return false, deleteErr
			}
			return true, nil
		},
	}
	flow := NewAdminLineNumberAssignmentFlow(repo)
	resp, err := flow.Deassign(context.Background(), &dto.AdminLineNumberAssignmentRequest{
		Items: []dto.AdminLineNumberAssignmentPair{
			{CustomerID: 1, LineNumberID: 10},
			{CustomerID: 1, LineNumberID: 11},
			{CustomerID: 2, LineNumberID: 10},
		},
	})
	if err == nil {
		t.Fatal("expected internal deassignment errors to propagate")
	}
	if businessCode(err) != "LINE_NUMBER_DEASSIGNMENT_FAILED" {
		t.Fatalf("code = %q, want LINE_NUMBER_DEASSIGNMENT_FAILED", businessCode(err))
	}
	if !errors.Is(err, lineLookupErr) || !errors.Is(err, deleteErr) {
		t.Fatalf("internal errors were not preserved: %v", err)
	}
	if resp == nil {
		t.Fatal("expected partial results alongside the error")
	}
	wantStatuses := []string{
		dto.LineNumberAssignmentStatusDeassigned,
		dto.LineNumberAssignmentStatusInternalError,
		dto.LineNumberAssignmentStatusInternalError,
	}
	if len(resp.Results) != len(wantStatuses) {
		t.Fatalf("results len = %d, want %d", len(resp.Results), len(wantStatuses))
	}
	for i, status := range wantStatuses {
		if resp.Results[i].Status != status {
			t.Fatalf("result[%d].status = %q, want %q", i, resp.Results[i].Status, status)
		}
	}
}

func TestAdminLineNumberAssignmentFlowClearForCustomer(t *testing.T) {
	repo := &customerLineNumberRepoStub{
		customerExistsFn: func(context.Context, uint) (bool, error) {
			return true, nil
		},
		deleteAllForCustomerFn: func(context.Context, uint) (int64, error) {
			return 3, nil
		},
	}
	flow := NewAdminLineNumberAssignmentFlow(repo)
	resp, err := flow.ClearForCustomer(context.Background(), 5)
	if err != nil {
		t.Fatalf("ClearForCustomer returned error: %v", err)
	}
	if resp.CustomerID != 5 || resp.Removed != 3 {
		t.Fatalf("unexpected response: %+v", resp)
	}

	emptyRepo := &customerLineNumberRepoStub{
		customerExistsFn: func(context.Context, uint) (bool, error) {
			return true, nil
		},
		deleteAllForCustomerFn: func(context.Context, uint) (int64, error) {
			return 0, nil
		},
	}
	resp, err = NewAdminLineNumberAssignmentFlow(emptyRepo).ClearForCustomer(context.Background(), 5)
	if err != nil {
		t.Fatalf("empty clear returned error: %v", err)
	}
	if resp.Removed != 0 {
		t.Fatalf("removed = %d, want 0", resp.Removed)
	}
}

func TestAdminLineNumberAssignmentFlowClearForCustomerErrors(t *testing.T) {
	missingRepo := &customerLineNumberRepoStub{
		customerExistsFn: func(context.Context, uint) (bool, error) {
			return false, nil
		},
	}
	resp, err := NewAdminLineNumberAssignmentFlow(missingRepo).ClearForCustomer(context.Background(), 5)
	if err == nil || resp != nil {
		t.Fatalf("ClearForCustomer() = %+v, %v; want CUSTOMER_NOT_FOUND", resp, err)
	}
	if !errors.Is(err, ErrCustomerNotFound) || businessCode(err) != "CUSTOMER_NOT_FOUND" {
		t.Fatalf("err = %v, want CUSTOMER_NOT_FOUND wrapping ErrCustomerNotFound", err)
	}

	lookupErr := errors.New("lookup failed")
	lookupRepo := &customerLineNumberRepoStub{
		customerExistsFn: func(context.Context, uint) (bool, error) {
			return false, lookupErr
		},
	}
	if _, err := NewAdminLineNumberAssignmentFlow(lookupRepo).ClearForCustomer(context.Background(), 5); !errors.Is(err, lookupErr) {
		t.Fatalf("lookup error was not preserved: %v", err)
	}

	deleteErr := errors.New("delete failed")
	deleteRepo := &customerLineNumberRepoStub{
		customerExistsFn: func(context.Context, uint) (bool, error) {
			return true, nil
		},
		deleteAllForCustomerFn: func(context.Context, uint) (int64, error) {
			return 0, deleteErr
		},
	}
	if _, err := NewAdminLineNumberAssignmentFlow(deleteRepo).ClearForCustomer(context.Background(), 5); !errors.Is(err, deleteErr) {
		t.Fatalf("delete error was not preserved: %v", err)
	}

	if _, err := NewAdminLineNumberAssignmentFlow(missingRepo).ClearForCustomer(context.Background(), 0); businessCode(err) != "VALIDATION_ERROR" {
		t.Fatalf("zero customer err = %v, want VALIDATION_ERROR", err)
	}
}
