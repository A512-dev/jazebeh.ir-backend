//go:build ignore

// Run explicitly against a disposable migrated database. All writes use a temporary table.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
	"github.com/lib/pq"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func check(err error) {
	if err != nil {
		panic(err)
	}
}
func main() {
	production := flag.Bool("production", false, "compare against the shipped repository batch")
	flag.Parse()
	dsn := os.Getenv("AUDIT_TEST_POSTGRES_DSN")
	if dsn == "" {
		panic("set AUDIT_TEST_POSTGRES_DSN")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	check(err)
	pool, err := db.DB()
	check(err)
	defer pool.Close()
	check(db.Connection(func(db *gorm.DB) error {
		check(db.Exec("SET search_path=pg_temp,public").Error)
		check(db.Exec("CREATE TEMP TABLE sent_sms (LIKE public.sent_sms INCLUDING INDEXES INCLUDING DEFAULTS)").Error)
		check(db.Exec(`INSERT INTO pg_temp.sent_sms(id,processed_campaign_id,phone_number,tracking_id,error_code,description)
 SELECT i,1,'09'||i,'key'||i,'old','old' FROM generate_series(1,100000)i`).Error)
		check(db.Exec("ANALYZE pg_temp.sent_sms").Error)

		for _, n := range []int{10, 100, 1000, 100000} {
			ids, values := make([]string, n), make([]string, n)
			updates := make([]repository.SentSMSProviderUpdate, n)
			campaign := uint(1)
			for i := range updates {
				ids[i] = fmt.Sprintf("key%d", i+1)
				values[i] = fmt.Sprintf("ack%d", i+1)
				updates[i] = repository.SentSMSProviderUpdate{TrackingID: ids[i], ProcessedCampaignID: &campaign, ServerID: &values[i]}
			}
			times := [2][]float64{}
			rounds := 6
			if n == 100000 {
				rounds = 4
			}
			for round := 0; round < rounds; round++ {
				for j := 0; j < 2; j++ {
					mode := (j + round) % 2
					tx := db.Begin()
					check(tx.Error)

					start := time.Now()
					if mode == 0 {
						for _, u := range updates {
							check(tx.Model(&models.SentSMS{}).Where("tracking_id = ? AND processed_campaign_id = ?", u.TrackingID, *u.ProcessedCampaignID).Updates(map[string]any{"server_id": u.ServerID, "error_code": u.ErrorCode, "description": u.Description}).Error)
						}
					} else if *production {
						check(repository.NewSentSMSRepository(tx).UpdateProviderFieldsByTrackingIDs(context.WithValue(context.Background(), repository.TxContextKey, tx), updates))
					} else {
						for lo := 0; lo < n; lo += 1000 {
							hi := min(n, lo+1000)
							check(tx.Exec(`UPDATE pg_temp.sent_sms s SET server_id=v.ack,error_code=NULL,description=NULL,updated_at=now()
 FROM unnest(?::varchar[],?::varchar[]) v(key,ack)
 WHERE s.tracking_id=v.key AND s.processed_campaign_id=?`, pq.Array(ids[lo:hi]), pq.Array(values[lo:hi]), campaign).Error)
						}
					}
					elapsed := float64(time.Since(start).Microseconds()) / 1000
					var bad int64
					check(tx.Raw(`SELECT count(*) FROM pg_temp.sent_sms WHERE
 server_id IS DISTINCT FROM CASE WHEN id<=? THEN 'ack'||id END OR
 error_code IS DISTINCT FROM CASE WHEN id>? THEN 'old' END OR
 description IS DISTINCT FROM CASE WHEN id>? THEN 'old' END`, n, n, n).Scan(&bad).Error)
					if bad != 0 {
						panic(fmt.Sprintf("%d mismatches", bad))
					}
					check(tx.Rollback().Error)
					if round > 0 {
						times[mode] = append(times[mode], elapsed)
					}
				}
			}
			for _, t := range times {
				sort.Float64s(t)
			}
			label := "arrays"
			if *production {
				label = "production batch"
			}
			fmt.Printf("%d updates, loop %.3f ms, %s %.3f ms\n", n, times[0][len(times[0])/2], label, times[1][len(times[1])/2])
		}
		return nil
	}))
}
