-- Usage: \set campaign_id 1927
--        \set sample_size_per_tag 1000

WITH target AS (
    SELECT
        c.id AS campaign_id,
        c.sample_size_per_tag,
        c.smart_targeting_test_satisfied_tag_ids,
        s.id AS selection_id
    FROM campaigns AS c
    JOIN campaign_targeting_test_sample_selections AS s
      ON s.id = c.active_smart_targeting_test_selection_id
    WHERE c.id = :'campaign_id'::integer
      AND c.phase = 'test'
),
tag_counts AS (
    SELECT
        selected.selection_order,
        selected.tag_id,
        COALESCE(selected.tag_display_title_snapshot, tag.name) AS tag_title,
        target.sample_size_per_tag,
        (
            selected.tag_id = ANY (
                COALESCE(
                    target.smart_targeting_test_satisfied_tag_ids,
                    '{}'::integer[]
                )
            )
        ) AS is_satisfied,
        COUNT(member.id) AS selected_count,
        COUNT(DISTINCT member.audience_id) AS unique_audience_count
    FROM target
    JOIN campaign_selected_tags AS selected
      ON selected.campaign_id = target.campaign_id
    LEFT JOIN tags AS tag
      ON tag.id = selected.tag_id
    LEFT JOIN campaign_targeting_test_sample_selection_members AS member
      ON member.selection_id = target.selection_id
     AND member.assigned_tag_id = selected.tag_id
    GROUP BY
        selected.selection_order,
        selected.tag_id,
        selected.tag_display_title_snapshot,
        tag.name,
        target.sample_size_per_tag,
        target.smart_targeting_test_satisfied_tag_ids
)
SELECT
    tag_counts.*,
    CASE
        WHEN is_satisfied THEN :'sample_size_per_tag'::bigint
        ELSE 0
    END AS expected_count,
    (
        selected_count = CASE
            WHEN is_satisfied THEN :'sample_size_per_tag'::bigint
            ELSE 0
        END
        AND unique_audience_count = selected_count
        AND sample_size_per_tag = :'sample_size_per_tag'::bigint
    ) AS passed
FROM tag_counts
ORDER BY selection_order;
