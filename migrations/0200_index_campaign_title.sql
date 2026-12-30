-- pg_trgm is installed by 0048. Run outside a transaction.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_campaigns_title_trgm
    ON campaigns USING gin ((spec->>'title') gin_trgm_ops);
