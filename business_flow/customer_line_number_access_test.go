package businessflow

import (
	"context"
	"errors"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
)

type customerLineAccessStub struct {
	repository.LineNumberRepository
	line          *models.LineNumber
	err           error
	sequence      []error
	calls         int
	gotCustomerID uint
	gotValue      string
}

func (s *customerLineAccessStub) ByValueForCustomer(
	_ context.Context,
	customerID uint,
	value string,
) (*models.LineNumber, error) {
	s.calls++
	s.gotCustomerID = customerID
	s.gotValue = value
	if len(s.sequence) > 0 {
		index := s.calls - 1
		if index >= len(s.sequence) {
			index = len(s.sequence) - 1
		}
		if err := s.sequence[index]; err != nil {
			return nil, err
		}
		return s.line, nil
	}
	return s.line, s.err
}

func TestFetchAssignedLineNumberMapsRepositoryAccessErrors(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		err  error
		want error
	}{
		{"unassigned", repository.ErrLineNumberNotAssigned, ErrLineNumberNotAssigned},
		{"unavailable", repository.ErrLineNumberUnavailable, ErrLineNumberUnavailable},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			lineNumber := "10001"
			repo := &customerLineAccessStub{err: tc.err}
			subject := &CampaignFlowImpl{lineNumberRepo: repo}
			_, err := subject.fetchAssignedLineNumber(context.Background(), 17, &lineNumber)
			if !errors.Is(err, tc.want) {
				t.Fatalf("fetch error = %v, want %v", err, tc.want)
			}
			if repo.gotCustomerID != 17 || repo.gotValue != lineNumber {
				t.Fatalf("lookup = (customer=%d, value=%q), want (17, %q)", repo.gotCustomerID, repo.gotValue, lineNumber)
			}
		})
	}
}

func TestCampaignTestSendRejectsUnassignedLineBeforeProviderWork(t *testing.T) {
	t.Parallel()

	campaign := previewTestCampaign()
	lineNumber := "10001"
	campaign.Spec.LineNumber = &lineNumber
	active := true
	repo := &customerLineAccessStub{err: repository.ErrLineNumberNotAssigned}
	subject := &CampaignFlowImpl{
		customerRepo:   &campaignTestSendCustomerRepository{customer: &models.Customer{ID: campaign.CustomerID, IsActive: &active}},
		campaignRepo:   &campaignTestSendCampaignRepository{campaign: &campaign},
		lineNumberRepo: repo,
		mockExternal:   true,
	}
	_, err := subject.SendCampaignTestMessage(context.Background(), &dto.SendCampaignTestMessageRequest{
		UUID:              campaign.UUID.String(),
		CustomerID:        campaign.CustomerID,
		TargetPhoneNumber: "+989121234567",
	}, nil)
	var businessErr *BusinessError
	if !errors.As(err, &businessErr) || businessErr.Code != "LINE_NUMBER_NOT_ASSIGNED" {
		t.Fatalf("test-send error = %v, want LINE_NUMBER_NOT_ASSIGNED", err)
	}
	if !errors.Is(err, ErrLineNumberNotAssigned) {
		t.Fatalf("test-send error = %v, want ErrLineNumberNotAssigned", err)
	}
	if repo.gotCustomerID != campaign.CustomerID || repo.gotValue != lineNumber {
		t.Fatalf("lookup = (customer=%d, value=%q), want (%d, %q)", repo.gotCustomerID, repo.gotValue, campaign.CustomerID, lineNumber)
	}
}

func TestCampaignTestSendRechecksAssignmentBeforeProviderDispatch(t *testing.T) {
	t.Parallel()

	campaign := previewTestCampaign()
	lineNumber := "10001"
	campaign.Spec.LineNumber = &lineNumber
	repo := &customerLineAccessStub{
		line:     previewTestActiveSMSLine(lineNumber),
		sequence: []error{nil, repository.ErrLineNumberNotAssigned},
	}
	subject := &CampaignFlowImpl{lineNumberRepo: repo, mockExternal: true}
	dispatched := false
	dispatch := func(
		ctx context.Context,
		_ string,
		_ string,
		send func(context.Context) error,
	) (bool, error) {
		dispatched = true
		return true, send(ctx)
	}
	_, hardErr := subject.deliverCampaignTestMessage(
		context.Background(),
		campaign,
		models.CampaignPlatformSMS,
		"+989121234567",
		"body",
		dispatch,
	)
	if !errors.Is(hardErr, ErrLineNumberNotAssigned) {
		t.Fatalf("delivery error = %v, want ErrLineNumberNotAssigned", hardErr)
	}
	if dispatched {
		t.Fatal("provider dispatch ran after line assignment was revoked")
	}
	if repo.calls != 2 {
		t.Fatalf("assignment checks = %d, want 2", repo.calls)
	}
}
