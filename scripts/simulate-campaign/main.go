//go:build campaign_demo

// Command simulate-campaign creates a local reporting copy of a Smart Targeting campaign.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/repository"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Read just the development database settings, without evaluating shell expressions.
func developmentDB() error {
	f, err := os.Open(".env.development")
	if err != nil {
		return err
	}
	defer f.Close()
	keys := map[string]string{
		"DB_HOST": "PGHOST", "DB_PORT": "PGPORT", "DB_NAME": "PGDATABASE",
		"DB_USER": "PGUSER", "DB_PASSWORD": "PGPASSWORD", "DB_SSL_MODE": "PGSSLMODE",
	}
	scan := bufio.NewScanner(f)
	for scan.Scan() {
		key, value, ok := strings.Cut(strings.TrimPrefix(strings.TrimSpace(scan.Text()), "export "), "=")
		name := keys[strings.TrimSpace(key)]
		if !ok || name == "" {
			continue
		}
		value = strings.TrimSpace(value)
		if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[0] == value[len(value)-1] {
			value = value[1 : len(value)-1]
		}
		if err := os.Setenv(name, value); err != nil {
			return err
		}
		delete(keys, strings.TrimSpace(key))
	}
	if err := scan.Err(); err != nil {
		return err
	}
	for _, key := range []string{"DB_HOST", "DB_NAME", "DB_USER", "DB_PORT"} {
		if keys[key] != "" {
			return fmt.Errorf("missing %s in .env.development", key)
		}
	}
	return nil
}

func percentage(p **float64) func(string) error {
	return func(raw string) error {
		value, err := strconv.ParseFloat(raw, 64)
		if err != nil || math.IsNaN(value) || value < 0 || value > 100 {
			return errors.New("expected a percentage from 0 to 100")
		}
		*p = &value
		return nil
	}
}

func run() error {
	var opts repository.CampaignSimulation
	source := flag.String("campaign", "", "source campaign ID or UUID (required)")
	dev := flag.Bool("development-env", false, "use only DB settings from .env.development (default: PostgreSQL PG* variables)")
	flag.Func("sends", "total synthetic sends (default: configured audience or 100 per tag)", func(raw string) error {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			return errors.New("sends must be positive")
		}
		opts.Sends = n
		return nil
	})
	flag.Func("delivery", "percent delivered out of sends (default: varied by tag)", percentage(&opts.Delivery))
	flag.Func("ctr", "percent of deliveries with a click (default: varied by tag)", percentage(&opts.CTR))
	flag.Func("atr", "percent of deliveries with an action (default: varied by tag)", percentage(&opts.ATR))
	dry := flag.Bool("dry-run", false, "preview the simulated copy without writing data")
	flag.Parse()
	if flag.NArg() != 0 {
		return errors.New("use --campaign ID or --campaign UUID")
	}
	if id, err := strconv.ParseUint(*source, 10, 31); err == nil && id > 0 {
		opts.ID = uint(id)
	} else if key, err := uuid.Parse(*source); err == nil && key != uuid.Nil {
		opts.UUID = key
	} else {
		return errors.New("provide --campaign with a positive ID or UUID")
	}
	if err := repository.RequireCampaignSimulationEnvironment(); err != nil {
		return err
	}
	if *dev {
		if err := developmentDB(); err != nil {
			return err
		}
	}
	host := os.Getenv("PGHOST")
	if host != "localhost" && host != "127.0.0.1" && host != "::1" && !strings.HasPrefix(host, "/") {
		return errors.New("set PGHOST to a local socket or loopback host, or use --development-env")
	}
	if os.Getenv("PGSERVICE") != "" || os.Getenv("PGHOSTADDR") != "" || strings.Contains(host, ",") {
		return errors.New("use a single direct local PostgreSQL connection")
	}
	name := os.Getenv("PGDATABASE")
	if !strings.HasSuffix(name, "_development") {
		return errors.New("database name must end in _development")
	}
	db, err := gorm.Open(postgres.Open(""), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return errors.New("could not connect to local PostgreSQL, check database settings")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	result, err := repository.SimulateCampaign(ctx, db, opts, *dry)
	if err != nil {
		return err
	}
	fmt.Printf("DB %s | source %d | bundle %d | %s %s | %d tags | %d sends\n", name, result.Source, result.Bundle, result.Phase, result.Platform, result.Tags, result.Sent)
	if *dry {
		fmt.Println("Preview only. Run without --dry-run to create a new executed copy.")
		return nil
	}
	fmt.Printf("Created campaign %d | %s\nDelivered %d | clicks %d | actions %d\nGET /api/v1/campaigns/%s/smart-targeting/tag-performance\n", result.ID, result.Title, result.Delivered, result.Clicks, result.Actions, result.UUID)
	return nil
}

func main() {
	log.SetFlags(0)
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
