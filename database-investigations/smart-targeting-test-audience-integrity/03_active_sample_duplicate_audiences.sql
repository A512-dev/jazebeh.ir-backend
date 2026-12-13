-- Returns no rows when the active sample is unique across all assigned tags.
-- Usage: \set campaign_id 1927

WITH target AS (
    SELECT s.id AS selection_id
    FROM campaigns AS c
    JOIN campaign_targeting_test_sample_selections AS s
      ON s.id = c.active_smart_targeting_test_selection_id
    WHERE c.id = :'campaign_id'::integer
)
SELECT
    member.audience_id,
    COUNT(*) AS occurrences,
    ARRAY_AGG(DISTINCT member.assigned_tag_id) AS assigned_tag_ids,
    ARRAY_AGG(member.selection_order ORDER BY member.selection_order)
        AS selection_orders
FROM target
JOIN campaign_targeting_test_sample_selection_members AS member
  ON member.selection_id = target.selection_id
GROUP BY member.audience_id
HAVING COUNT(*) > 1
ORDER BY member.audience_id;
