-- Safe index key for the existing numeric JSON campaign-ID lookup.
-- The original query retains its cast and can still report invalid IDs.
CREATE OR REPLACE FUNCTION yamata_transaction_campaign_id(value text)
RETURNS bigint
LANGUAGE plpgsql IMMUTABLE STRICT AS $$
BEGIN
    RETURN value::bigint;
EXCEPTION WHEN invalid_text_representation OR numeric_value_out_of_range THEN
    RETURN NULL;
END;
$$;

-- Run outside a transaction. Missing IDs do not participate. Malformed IDs
-- use a NULL key so the index does not restrict accepted JSON writes.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_transactions_campaign_numeric_latest
    ON transactions (yamata_transaction_campaign_id(metadata->>'campaign_id'), id DESC)
    WHERE deleted_at IS NULL AND metadata->>'campaign_id' IS NOT NULL;
