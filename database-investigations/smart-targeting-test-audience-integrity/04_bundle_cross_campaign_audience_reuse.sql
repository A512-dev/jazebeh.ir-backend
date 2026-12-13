-- Returns no rows when current runtime claims are unique across campaigns in
-- the bundle containing the target campaign. Historical previews and released
-- reservations are not current claims and are intentionally excluded.
-- Usage: \set campaign_id 1927

WITH target AS (
    SELECT c.bundle_id
    FROM campaigns AS c
    WHERE c.id = :'campaign_id'::integer
),
claims AS (
    SELECT
        member.audience_id,
        selection.campaign_id,
        'materialized'::text AS source
    FROM bundle_audience_selection_members AS member
    JOIN bundle_audience_selections AS selection
      ON selection.id = member.selection_id
     AND selection.bundle_id = member.bundle_id
    JOIN target
      ON target.bundle_id = member.bundle_id
    WHERE selection.campaign_id IS NOT NULL

    UNION ALL

    SELECT
        reservation.audience_id,
        reservation.campaign_id,
        'active_test_reservation'::text
    FROM campaign_targeting_test_sample_reservations AS reservation
    JOIN target
      ON target.bundle_id = reservation.bundle_id
    WHERE reservation.state = 'active'

    UNION ALL

    SELECT
        reservation.audience_id,
        reservation.campaign_id,
        'active_execution_reservation'::text
    FROM campaign_targeting_execution_reservations AS reservation
    JOIN target
      ON target.bundle_id = reservation.bundle_id
    WHERE reservation.state = 'active'

    UNION ALL

    SELECT
        member.audience_id,
        calculation.campaign_id,
        'committed_execution_calculation'::text
    FROM campaign_targeting_execution_calculations AS calculation
    JOIN campaign_targeting_execution_calculation_members AS member
      ON member.calculation_id = calculation.id
    JOIN target
      ON target.bundle_id = calculation.bundle_id
    WHERE calculation.status = 'committed'
)
SELECT
    audience_id,
    COUNT(DISTINCT campaign_id) AS claiming_campaign_count,
    ARRAY_AGG(DISTINCT campaign_id ORDER BY campaign_id) AS campaign_ids,
    ARRAY_AGG(DISTINCT source) AS sources,
    COUNT(*) AS claim_row_count
FROM claims
GROUP BY audience_id
HAVING COUNT(DISTINCT campaign_id) > 1
ORDER BY audience_id;
