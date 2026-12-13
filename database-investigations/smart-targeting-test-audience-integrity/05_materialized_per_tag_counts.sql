-- Verifies the materialized Test attribution ledger, including selected tags
-- with no attribution rows. Run after the scheduler materializes the campaign.
-- Usage: \set campaign_id 1927
--        \set sample_size_per_tag 1000

WITH selected_tags AS (
    SELECT
        selected.selection_order,
        selected.tag_id,
        COALESCE(selected.tag_display_title_snapshot, tag.name) AS tag_title,
        c.sample_size_per_tag,
        (
            selected.tag_id = ANY (
                COALESCE(
                    c.smart_targeting_test_satisfied_tag_ids,
                    '{}'::integer[]
                )
            )
        ) AS is_satisfied
    FROM campaigns AS c
    JOIN campaign_selected_tags AS selected
      ON selected.campaign_id = c.id
    LEFT JOIN tags AS tag
      ON tag.id = selected.tag_id
    WHERE c.id = :'campaign_id'::integer
      AND c.phase = 'test'
)
SELECT
    selected.selection_order,
    selected.tag_id,
    selected.tag_title,
    selected.is_satisfied,
    CASE
        WHEN selected.is_satisfied THEN :'sample_size_per_tag'::bigint
        ELSE 0
    END AS expected_count,
    COUNT(attribution.id) AS selected_count,
    COUNT(DISTINCT attribution.audience_id) AS unique_audience_count,
    (
        COUNT(attribution.id) = CASE
            WHEN selected.is_satisfied THEN :'sample_size_per_tag'::bigint
            ELSE 0
        END
        AND COUNT(DISTINCT attribution.audience_id) = COUNT(attribution.id)
        AND selected.sample_size_per_tag = :'sample_size_per_tag'::bigint
    ) AS passed
FROM selected_tags AS selected
LEFT JOIN campaign_audience_tag_attributions AS attribution
  ON attribution.campaign_id = :'campaign_id'::integer
 AND attribution.assigned_tag_id = selected.tag_id
 AND attribution.phase_type = 'test'
GROUP BY
    selected.selection_order,
    selected.tag_id,
    selected.tag_title,
    selected.sample_size_per_tag,
    selected.is_satisfied
ORDER BY selected.selection_order;
