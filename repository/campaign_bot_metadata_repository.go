package repository

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/internal/querylog"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/lib/pq"
)

// LatestCampaignReservationMetadata uses the bot price reader's original
// numeric ID, source, operation and deletion filters. It intentionally does
// not restrict transaction type or status.
func (r *TransactionRepositoryImpl) LatestCampaignReservationMetadata(ctx context.Context, campaignIDs []uint) (map[uint]json.RawMessage, error) {
	result := make(map[uint]json.RawMessage, len(campaignIDs))
	if len(campaignIDs) == 0 {
		return result, nil
	}
	ids := make([]int64, len(campaignIDs))
	for i, id := range campaignIDs {
		ids[i] = int64(id)
	}
	var rows []struct {
		CampaignID uint
		Metadata   json.RawMessage
	}
	start := time.Now()
	err := r.getDB(ctx).Raw(`
SELECT DISTINCT ON ((metadata->>'campaign_id')::bigint)
    (metadata->>'campaign_id')::bigint AS campaign_id, metadata
FROM transactions
WHERE deleted_at IS NULL
  AND metadata->>'source' = 'campaign_update'
  AND metadata->>'operation' = 'reserve_budget'
  AND metadata->>'campaign_id' IS NOT NULL
  AND (yamata_transaction_campaign_id(metadata->>'campaign_id') = ANY(?::bigint[])
       OR yamata_transaction_campaign_id(metadata->>'campaign_id') IS NULL)
  AND (metadata->>'campaign_id')::bigint = ANY(?::bigint[])
ORDER BY (metadata->>'campaign_id')::bigint, id DESC`, pq.Int64Array(ids), pq.Int64Array(ids)).Scan(&rows).Error
	querylog.LogQuery("Transaction.LatestCampaignReservationMetadata", time.Since(start), err, "", "")
	if err != nil {
		// Historically a per-campaign LIMIT could avoid malformed unrelated
		// metadata. Preserve that compatibility on a numeric cast failure.
		var pgErr *pgconn.PgError
		if ctx.Value(TxContextKey) == nil && errors.As(err, &pgErr) && (pgErr.Code == "22P02" || pgErr.Code == "22003") {
			return r.latestCampaignReservationMetadataInOrder(ctx, campaignIDs)
		}
		return nil, err
	}
	for _, row := range rows {
		result[row.CampaignID] = row.Metadata
	}
	return result, nil
}

func (r *TransactionRepositoryImpl) latestCampaignReservationMetadataInOrder(ctx context.Context, campaignIDs []uint) (map[uint]json.RawMessage, error) {
	result := make(map[uint]json.RawMessage, len(campaignIDs))
	for _, id := range campaignIDs {
		var rows []struct{ Metadata json.RawMessage }
		start := time.Now()
		err := r.getDB(ctx).Raw(`SELECT metadata FROM transactions
WHERE deleted_at IS NULL AND (metadata->>'campaign_id')::bigint = ?
AND metadata->>'source'='campaign_update' AND metadata->>'operation'='reserve_budget'
ORDER BY id DESC LIMIT 1`, id).Scan(&rows).Error
		querylog.LogQuery("Transaction.LatestCampaignReservationMetadataInOrder", time.Since(start), err, "", "")
		if err != nil {
			return nil, err
		}
		if len(rows) > 0 {
			result[id] = rows[0].Metadata
		}
	}
	return result, nil
}
