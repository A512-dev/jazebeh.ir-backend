-- PostgreSQL. Run all statements on one connection for one consistent snapshot.
BEGIN TRANSACTION ISOLATION LEVEL REPEATABLE READ READ ONLY;
SET LOCAL TIME ZONE 'UTC';

-- 1. Generation, saved inputs and today's selection (set comparison ignores order).
SELECT transaction_timestamp() AS audit_at, c.uuid, g.id AS calculation_id,
       g.campaign_id, g.bundle_id, g.platform, g.phase, g.allowed_colors,
       g.calculation_version, g.selected_score_classes, g.selected_tag_count,
       (SELECT count(DISTINCT tag) FROM unnest(g.selected_tag_ids) tag) AS distinct_saved_tags,
       g.selected_tag_ids, live.ids AS current_tag_ids,
       g.selected_tag_ids @> live.ids AND live.ids @> g.selected_tag_ids AS same_tag_set,
       g.status, g.created_at, g.started_at, g.finished_at, g.expires_at,
       g.raw_audience_count, g.eligible_unique_audience_count,
       g.approved_campaign_deduction, g.usable_unique_audience_count
FROM campaign_targeting_capacity_calculations g
JOIN campaigns c ON c.id = g.campaign_id
CROSS JOIN LATERAL (
    SELECT ARRAY(SELECT s.tag_id::bigint FROM campaign_selected_tags s
                 WHERE s.campaign_id = c.id ORDER BY s.tag_id) AS ids
) live
WHERE g.id = 6862 AND c.uuid = '1927a750-d8e3-41f4-ad6e-a3627e290c75';

-- 2. Independently total the still-unmaterialized allocations from other campaigns.
WITH allocations AS (
    SELECT c.id, c.num_audience
    FROM campaign_targeting_capacity_calculations g
    JOIN campaigns c ON c.bundle_id = g.bundle_id AND c.id <> g.campaign_id
    WHERE g.id = 6862 AND c.status IN ('approved','running')
      AND CASE lower(trim(c.spec->>'audience_targeting_method'))
            WHEN 'excel' THEN false WHEN 'standard' THEN true WHEN 'smart_targeting' THEN true
            ELSE nullif(trim(c.spec->>'target_audience_excel_file_uuid'),'') IS NULL END
      AND NOT EXISTS (SELECT FROM bundle_audience_selections s WHERE s.campaign_id = c.id)
      AND NOT EXISTS (SELECT FROM campaign_targeting_test_sample_reservations r
                      WHERE r.bundle_id = g.bundle_id AND r.campaign_id = c.id AND r.state = 'active')
      AND NOT EXISTS (SELECT FROM campaign_targeting_execution_reservations r
                      WHERE r.bundle_id = g.bundle_id AND r.campaign_id = c.id AND r.state = 'active')
      AND NOT EXISTS (SELECT FROM campaign_targeting_execution_calculations e
                      JOIN campaign_targeting_execution_calculation_members m ON m.calculation_id = e.id
                      WHERE e.bundle_id = g.bundle_id AND e.campaign_id = c.id AND e.status = 'committed')
)
SELECT count(*) AS contributing_campaigns, count(*) - count(num_audience) AS missing_amounts,
       coalesce(sum(num_audience),0) AS recomputed_deduction
FROM allocations;

-- 3. Most expensive statement. Each raw profile gets exactly one outcome.
-- If exclusions overlap, the first matching reason below receives the count.
WITH g AS (
    SELECT * FROM campaign_targeting_capacity_calculations WHERE id = 6862
), outcomes AS MATERIALIZED (
    SELECT a.normalized_score,
           CASE WHEN EXISTS (SELECT FROM bundle_audience_selection_members m
                             WHERE m.bundle_id = g.bundle_id AND m.audience_id = a.id) THEN 'used'
                WHEN EXISTS (SELECT FROM campaign_targeting_test_sample_reservations r
                             WHERE r.bundle_id = g.bundle_id AND r.audience_id = a.id AND r.state = 'active'
                               AND (g.phase <> 'test' OR r.campaign_id <> g.campaign_id)) THEN 'test_reserved'
                WHEN EXISTS (SELECT FROM campaign_targeting_execution_reservations r
                             WHERE r.bundle_id = g.bundle_id AND r.audience_id = a.id AND r.state = 'active'
                               AND (g.phase <> 'execution' OR r.campaign_id <> g.campaign_id)) THEN 'execution_reserved'
                WHEN EXISTS (SELECT FROM campaign_targeting_execution_calculations e
                             JOIN campaign_targeting_execution_calculation_members m ON m.calculation_id = e.id
                             WHERE e.bundle_id = g.bundle_id AND m.audience_id = a.id AND e.status = 'committed'
                               AND (g.phase <> 'execution' OR e.campaign_id <> g.campaign_id)) THEN 'committed'
                WHEN EXISTS (SELECT FROM bundle_audience_exclusions x
                             WHERE x.bundle_id = g.bundle_id AND x.audience_id = a.id) THEN 'excluded'
                ELSE 'candidate' END AS outcome
    FROM g JOIN audience_profiles a ON a.tags && g.selected_tag_ids::integer[]
    WHERE nullif(btrim(a.phone_number),'') IS NOT NULL
      AND (cardinality(g.allowed_colors) = 0 OR a.color = ANY(g.allowed_colors))
      AND NOT EXISTS (SELECT FROM blocked_audiences b WHERE b.audience_id = a.id)
), config AS (
    SELECT count(*) AS config_rows, min(p33) AS lo, min(p66) AS hi
    FROM src_layer_all_stats
    WHERE layer1_category = 'all' AND layer2_category = 'all' AND layer3_category = 'all'
), mode AS (
    SELECT *, CASE WHEN config_rows > 1 THEN 'duplicate config: worker error'
                   WHEN lo > '-Infinity'::float8 AND hi < 'Infinity'::float8 AND lo <= hi
                       THEN 'configured' ELSE 'candidate percentiles' END AS source
    FROM config
), bounds AS (
    SELECT source, CASE WHEN source = 'configured' THEN lo ELSE pct[1] END AS p33,
                   CASE WHEN source = 'configured' THEN hi ELSE pct[2] END AS p66
    FROM mode LEFT JOIN LATERAL (
        SELECT percentile_disc(ARRAY[0.33,0.66]::float8[]) WITHIN GROUP (ORDER BY normalized_score) AS pct
        FROM outcomes WHERE mode.source = 'candidate percentiles' AND outcome = 'candidate'
                        AND normalized_score IS NOT NULL
    ) fallback ON true
), classified AS (
    SELECT normalized_score, outcome = 'candidate' AS is_candidate,
           CASE WHEN outcome <> 'candidate' THEN outcome
                WHEN normalized_score IS NULL OR p33 IS NULL OR p66 IS NULL THEN 'unscored'
                WHEN normalized_score <= p33 THEN 'C'
                WHEN normalized_score <= p66 THEN 'B' ELSE 'A' END AS bucket
    FROM outcomes CROSS JOIN bounds
), tally AS (
    SELECT min(normalized_score) FILTER (WHERE is_candidate) AS candidate_min_score,
           max(normalized_score) FILTER (WHERE is_candidate) AS candidate_max_score,
           count(normalized_score) FILTER (WHERE is_candidate) AS scored_candidates,
           count(*) FILTER (WHERE is_candidate AND normalized_score BETWEEN 0 AND 1) AS scores_in_0_to_1,
           count(*) AS raw, count(*) FILTER (WHERE bucket = 'used') AS used,
           count(*) FILTER (WHERE bucket = 'test_reserved') AS test_reserved,
           count(*) FILTER (WHERE bucket = 'execution_reserved') AS execution_reserved,
           count(*) FILTER (WHERE bucket = 'committed') AS committed,
           count(*) FILTER (WHERE bucket = 'excluded') AS bundle_excluded,
           count(*) FILTER (WHERE bucket = 'unscored') AS unscored,
           count(*) FILTER (WHERE bucket = 'C') AS class_c,
           count(*) FILTER (WHERE bucket = 'B') AS class_b,
           count(*) FILTER (WHERE bucket = 'A') AS class_a
    FROM classified
)
SELECT bounds.*, tally.*, unscored + class_c + class_b + class_a AS candidates_before_score,
       class_a + class_b AS eligible_ab
FROM tally CROSS JOIN bounds;

COMMIT;
