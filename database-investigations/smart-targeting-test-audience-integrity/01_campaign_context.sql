-- Usage: \set campaign_id 1927
--        \set sample_size_per_tag 1000

SELECT
    c.id AS campaign_id,
    c.bundle_id,
    b.title AS bundle_title,
    NULLIF(BTRIM(c.spec->>'title'), '') AS campaign_title,
    c.spec->>'audience_targeting_method' AS audience_targeting_method,
    c.phase,
    c.status,
    c.sample_size_per_tag,
    c.num_audience,
    c.smart_targeting_test_satisfied_tag_ids,
    c.active_smart_targeting_test_selection_id,
    s.generation AS selection_generation,
    s.effective_audience_count,
    calc.id AS calculation_id,
    calc.status AS calculation_status,
    calc.sample_size_per_tag AS calculation_sample_size_per_tag,
    (
        c.sample_size_per_tag = :'sample_size_per_tag'::bigint
        AND calc.sample_size_per_tag = c.sample_size_per_tag
    ) AS configured_for_expected_sample_size,
    (
        s.generation = c.smart_targeting_test_sampling_generation
    ) AS active_selection_generation_matches,
    (
        s.input_hash = c.smart_targeting_test_sampling_input_hash
    ) AS active_selection_input_hash_matches
FROM campaigns AS c
LEFT JOIN bundles AS b
  ON b.id = c.bundle_id
LEFT JOIN campaign_targeting_test_sample_selections AS s
  ON s.id = c.active_smart_targeting_test_selection_id
LEFT JOIN campaign_targeting_test_sampling_calculations AS calc
  ON calc.id = s.calculation_id
WHERE c.id = :'campaign_id'::integer;
