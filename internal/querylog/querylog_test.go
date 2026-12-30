package querylog

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"
)

func readLogLines(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read log file: %v", err)
	}
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "\n")
}

func TestQueryLoggerWritesSlowAndFailedQueries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "queries.jsonl")
	logger, err := NewQueryLogger(path)
	if err != nil {
		t.Fatalf("NewQueryLogger() error = %v", err)
	}

	logger.LogQuery("AudienceProfile.ByID", 5*time.Millisecond, nil, "req-fast", "SELECT 1")
	logger.LogQuery("AudienceProfile.ByID", 250*time.Millisecond, nil, "req-slow", "SELECT 2")
	logger.LogQuery("AudienceProfile.ByID", 2*time.Millisecond, errors.New("boom"), "req-failed", "SELECT 3")

	if err := logger.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	lines := readLogLines(t, path)
	if len(lines) != 2 {
		t.Fatalf("expected 2 log lines, got %d: %v", len(lines), lines)
	}
	if !strings.Contains(lines[0], `"operation":"AudienceProfile.ByID"`) ||
		!strings.Contains(lines[0], `"request_id":"req-slow"`) {
		t.Fatalf("unexpected slow query entry: %s", lines[0])
	}
	if !strings.Contains(lines[1], `"error":"boom"`) ||
		!strings.Contains(lines[1], `"request_id":"req-failed"`) {
		t.Fatalf("unexpected failed query entry: %s", lines[1])
	}
	for _, line := range lines {
		if strings.Contains(line, "req-fast") || strings.Contains(line, "SELECT 1") {
			t.Fatalf("fast successful query should not be logged: %s", line)
		}
	}
}

func TestLogQueryUsesRegisteredLogger(t *testing.T) {
	path := filepath.Join(t.TempDir(), "queries.jsonl")
	logger, err := NewQueryLogger(path)
	if err != nil {
		t.Fatalf("NewQueryLogger() error = %v", err)
	}
	SetLogger(logger)
	defer SetLogger(nil)

	LogQuery("Campaign.ByUUID", time.Second, nil, "req-global", "SELECT 1")

	if err := logger.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	lines := readLogLines(t, path)
	if len(lines) != 1 {
		t.Fatalf("expected 1 log line, got %d: %v", len(lines), lines)
	}
	if !strings.Contains(lines[0], `"operation":"Campaign.ByUUID"`) ||
		!strings.Contains(lines[0], `"request_id":"req-global"`) {
		t.Fatalf("unexpected entry: %s", lines[0])
	}
}

func TestLogQueryWithoutRegisteredLoggerIsNoop(t *testing.T) {
	SetLogger(nil)
	LogQuery("Campaign.ByUUID", time.Second, errors.New("boom"), "req-none", "")
}

func TestIsRecordNotFound(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil", err: nil, want: false},
		{name: "gorm sentinel", err: gorm.ErrRecordNotFound, want: true},
		{name: "wrapped gorm sentinel", err: fmt.Errorf("lookup customer: %w", gorm.ErrRecordNotFound), want: true},
		{name: "message", err: errors.New("record not found"), want: true},
		{name: "message mixed case", err: errors.New("Record Not Found"), want: true},
		{name: "other error", err: errors.New("connection refused"), want: false},
	}
	for _, tt := range tests {
		if got := IsRecordNotFound(tt.err); got != tt.want {
			t.Fatalf("%s: IsRecordNotFound() = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestLogQueryDoesNotLogRecordNotFoundAsError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "queries.jsonl")
	logger, err := NewQueryLogger(path)
	if err != nil {
		t.Fatalf("NewQueryLogger() error = %v", err)
	}

	logger.LogQuery("AudienceProfile.ByID", 5*time.Millisecond, gorm.ErrRecordNotFound, "req-gorm-fast", "")
	logger.LogQuery("AudienceProfile.ByID", 5*time.Millisecond, errors.New("record not found"), "req-string-fast", "")
	logger.LogQuery("AudienceProfile.ByID", 250*time.Millisecond, gorm.ErrRecordNotFound, "req-gorm-slow", "")

	if err := logger.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	lines := readLogLines(t, path)
	if len(lines) != 1 {
		t.Fatalf("expected 1 log line, got %d: %v", len(lines), lines)
	}
	if !strings.Contains(lines[0], `"request_id":"req-gorm-slow"`) {
		t.Fatalf("unexpected slow not-found entry: %s", lines[0])
	}
	if strings.Contains(lines[0], `"error"`) {
		t.Fatalf("not-found query must not be logged with an error: %s", lines[0])
	}
	for _, line := range lines {
		if strings.Contains(line, "req-gorm-fast") || strings.Contains(line, "req-string-fast") {
			t.Fatalf("fast not-found query should not be logged: %s", line)
		}
	}
}

func TestConcurrentLoggingAndClose(t *testing.T) {
	logger, err := NewQueryLogger(filepath.Join(t.TempDir(), "queries.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	SetLogger(logger)
	defer SetLogger(nil)
	var senders sync.WaitGroup
	for i := 0; i < 8; i++ {
		senders.Add(1)
		go func() {
			defer senders.Done()
			for j := 0; j < 100; j++ {
				LogQuery("shutdown", time.Second, nil, "", "")
			}
		}()
	}
	if err := logger.Close(); err != nil {
		t.Fatal(err)
	}
	senders.Wait()
	logger.LogQuery("after shutdown", time.Second, nil, "", "")
	if err := logger.Close(); err != nil {
		t.Fatal(err)
	}
}
