//go:build campaign_demo

package main

import (
	"os"
	"testing"
)

func TestDevelopmentDB(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, key := range []string{"PGHOST", "PGPORT", "PGDATABASE", "PGUSER", "PGPASSWORD", "PGSSLMODE", "UNRELATED"} {
		t.Setenv(key, "")
	}
	const settings = `DB_HOST=127.0.0.1
DB_PORT=5432
DB_NAME=example_development
export DB_USER='example'
DB_PASSWORD="literal=$VALUE"
DB_SSL_MODE=disable
UNRELATED=ignore
`
	if err := os.WriteFile(".env.development", []byte(settings), 0600); err != nil {
		t.Fatal(err)
	}
	if err := developmentDB(); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("PGUSER") != "example" || os.Getenv("PGPASSWORD") != "literal=$VALUE" || os.Getenv("UNRELATED") != "" {
		t.Fatal("expected only literal database settings")
	}
}

func TestPercentage(t *testing.T) {
	for _, raw := range []string{"-1", "101", "NaN", "Inf", "", "2%"} {
		var value *float64
		if percentage(&value)(raw) == nil || value != nil {
			t.Errorf("accepted invalid percentage %q", raw)
		}
	}
	for raw, expected := range map[string]float64{"0": 0, "100": 100, "2.5": 2.5} {
		var value *float64
		if err := percentage(&value)(raw); err != nil || value == nil || *value != expected {
			t.Errorf("could not parse percentage %q", raw)
		}
	}
}
