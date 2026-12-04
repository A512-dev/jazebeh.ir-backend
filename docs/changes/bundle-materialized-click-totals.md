# Bundle click totals

Bundle list and detail responses sum materialized campaign click counts into
`statistics.aggregatedTotalClicks`. This avoids the historical live click-table
aggregate. Counts reflect the progress of click processing and backfill; bundle
enrichment still loads all campaigns belonging to the requested bundles.
