package repository

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/internal/querylog"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestCampaignAudienceReportJobRepositoryLogsFailedQuery(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "queries.jsonl")
	logger, err := querylog.NewQueryLogger(logPath)
	if err != nil {
		t.Fatalf("NewQueryLogger() error = %v", err)
	}
	querylog.SetLogger(logger)
	defer querylog.SetLogger(nil)

	db, err := gorm.Open(postgres.New(postgres.Config{Conn: failingQueryConnPool{}}), &gorm.Config{
		DisableAutomaticPing: true,
	})
	if err != nil {
		t.Fatalf("open gorm database: %v", err)
	}
	repo := &campaignAudienceReportJobRepository{db: db}

	if _, err := repo.ReferencedOutputPaths(context.Background()); !errors.Is(err, errFailingQuery) {
		t.Fatalf("ReferencedOutputPaths() error = %v, want %v", err, errFailingQuery)
	}

	if err := logger.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	querylog.SetLogger(nil)

	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read query log: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 1 {
		t.Fatalf("expected 1 query log line, got %d: %v", len(lines), lines)
	}
	for _, fragment := range []string{
		`"operation":"CampaignAudienceReportJob.ReferencedOutputPaths"`,
		`"error":"simulated query failure"`,
	} {
		if !strings.Contains(lines[0], fragment) {
			t.Fatalf("query log missing %q: %s", fragment, lines[0])
		}
	}
}

func TestCampaignAudienceReportJobClaimIsTransactionalAndLeaseGuarded(t *testing.T) {
	source, err := os.ReadFile("campaign_audience_report_job_repository.go")
	if err != nil {
		t.Fatalf("read repository source: %v", err)
	}
	for _, want := range []string{"Transaction(func(tx *gorm.DB)", "FOR UPDATE SKIP LOCKED", "lease_token", "Where(\"id=? AND lease_token=?\""} {
		if !strings.Contains(string(source), want) {
			t.Fatalf("report job repository must contain %q", want)
		}
	}
}
