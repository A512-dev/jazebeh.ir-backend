package scheduler

import (
	"context"
	"errors"
	"io"
	"log"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
)

type schedulerLineNumberRepoStub struct {
	repository.LineNumberRepository
	line     *models.LineNumber
	err      error
	gotValue string
}

func (s *schedulerLineNumberRepoStub) ByValue(_ context.Context, value string) (*models.LineNumber, error) {
	s.gotValue = value
	return s.line, s.err
}

func TestResolveCampaignSMSProviderUsesLineConfigurationWithoutAccessCheck(t *testing.T) {
	inactive := false
	repo := &schedulerLineNumberRepoStub{line: &models.LineNumber{
		LineNumber: "10001", Provider: models.SMSProviderPayamSMS, IsActive: &inactive,
	}}
	subject := &SMSCampaignScheduler{
		lineRepo: repo, providers: NewSMSProviderRegistry(newPayamSMSProvider(nil)),
		logger: log.New(io.Discard, "", 0),
	}
	name, provider, err := subject.resolveCampaignSMSProvider(context.Background(), " 10001 ")
	if err != nil || name != models.SMSProviderPayamSMS || provider == nil {
		t.Fatalf("resolve provider = (%q, %v, %v), want PayamSMS", name, provider, err)
	}
	if repo.gotValue != "10001" {
		t.Fatalf("lookup value = %q, want 10001", repo.gotValue)
	}
}

func TestResolveCampaignSMSProviderPropagatesLookupErrors(t *testing.T) {
	lookupErr := errors.New("database failure")
	subject := &SMSCampaignScheduler{lineRepo: &schedulerLineNumberRepoStub{err: lookupErr}}
	_, _, err := subject.resolveCampaignSMSProvider(context.Background(), "10001")
	if !errors.Is(err, lookupErr) {
		t.Fatalf("resolve error = %v, want %v", err, lookupErr)
	}
}

func TestResolveCampaignSMSProviderFallsBackWhenLineMissing(t *testing.T) {
	subject := &SMSCampaignScheduler{
		lineRepo: &schedulerLineNumberRepoStub{}, providers: NewSMSProviderRegistry(newPayamSMSProvider(nil)),
		logger: log.New(io.Discard, "", 0),
	}
	name, provider, err := subject.resolveCampaignSMSProvider(context.Background(), "10001")
	if err != nil || name != models.SMSProviderPayamSMS || provider == nil {
		t.Fatalf("resolve provider = (%q, %v, %v), want PayamSMS", name, provider, err)
	}
}
