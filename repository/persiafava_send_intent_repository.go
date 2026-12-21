package repository

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/lib/pq"
	"gorm.io/gorm"
)

// SavePersiaFavaSendIntent allocates a non-reusable request ID and records its
// ordered recipients before any provider request. Sequence values never roll back.
func SavePersiaFavaSendIntent(ctx context.Context, db *gorm.DB, processedCampaignID *uint, trackingIDs []string) (string, error) {
	if db == nil || len(trackingIDs) == 0 {
		return "", fmt.Errorf("PersiaFava intent requires a database and tracking IDs")
	}
	tx := db.WithContext(ctx)
	if existing, ok := ctx.Value(TxContextKey).(*gorm.DB); ok && existing != nil {
		tx = existing
	}
	var value int64
	if err := tx.Raw("SELECT nextval('persiafava_request_id_seq')").Scan(&value).Error; err != nil {
		return "", fmt.Errorf("allocate PersiaFava request ID: %w", err)
	}
	if value <= 0 || value >= 2176782336 {
		return "", fmt.Errorf("PersiaFava request ID space exhausted")
	}
	id := strings.ToUpper(strconv.FormatInt(value, 36))
	id = strings.Repeat("0", 6-len(id)) + id
	if err := tx.Exec("INSERT INTO persiafava_send_intents (request_uniqueid, processed_campaign_id, tracking_ids) VALUES (?, ?, ?)", id, processedCampaignID, pq.Array(trackingIDs)).Error; err != nil {
		return "", fmt.Errorf("persist PersiaFava send intent: %w", err)
	}
	return id, nil
}
