-- Runs inside the simulator transaction after the campaign and tags are copied.
DO $simulation$
DECLARE
    params jsonb := current_setting('demo.simulation')::jsonb;
    cid integer := (params->>'id')::integer;
    c campaigns%ROWTYPE;
    platform text;
    sent_table text;
    selection bigint;
    processed bigint;
    job bigint;
    action_file bigint;
    stats jsonb;
    deliveries integer;
    clicks integer;
    event_time timestamptz;
BEGIN
    -- Keep the event writer confined to the development database even if
    -- someone runs this SQL outside the simulator.
    IF current_database() !~ '_development$'
       OR to_regclass('public.yamata_development_migrations') IS NULL
       OR inet_server_addr() NOT IN ('127.0.0.1','::1') THEN
        RAISE EXCEPTION 'Campaign simulation requires a local development database';
    END IF;
    SELECT * INTO STRICT c FROM campaigns WHERE id = cid;
    event_time := c.created_at;
    platform := c.spec->>'platform';
    sent_table := CASE WHEN platform = 'sms' THEN 'sent_sms' ELSE 'sent_' || platform || '_messages' END;

    -- Allocate evenly in saved selection order. Round cumulative targets to
    -- keep a supplied percentage accurate even when tags have few recipients.
    CREATE TEMP TABLE simulation_recipients ON COMMIT DROP AS
    WITH tags AS (
        SELECT tag_id, row_number() OVER (ORDER BY selection_order, id) AS pos,
            count(*) OVER () AS n
        FROM campaign_selected_tags WHERE campaign_id = cid
    ), rates AS (
        SELECT tag_id, pos, c.num_audience / n + (pos <= c.num_audience % n)::int AS sends,
            coalesce((params->>'delivery')::numeric, floor(random()*15)::int+83) / 100 AS delivery,
            coalesce((params->>'ctr')::numeric, floor(random()*16)::int+5) / 100 AS ctr,
            coalesce((params->>'atr')::numeric, floor(random()*5)::int+1) / 100 AS atr
        FROM tags
    ), delivery_targets AS (
        SELECT *, sum(sends * delivery) OVER (ORDER BY pos) AS target FROM rates
    ), counts AS (
        SELECT *, round(target) - round(target - sends * delivery) AS received FROM delivery_targets
    ), outcomes AS (
        SELECT *, sum(received * ctr) OVER (ORDER BY pos) AS click_target,
                  sum(received * atr) OVER (ORDER BY pos) AS action_target
        FROM counts
    ), recipients AS (
        SELECT tag_id, row_number() OVER (ORDER BY pos, i) AS ordinal,
            i <= received AS delivered,
            i <= round(click_target) - round(click_target - received * ctr) AS clicked,
            i <= round(action_target) - round(action_target - received * atr) AS acted
        FROM outcomes CROSS JOIN LATERAL generate_series(1, sends) i
    )
    SELECT *, gen_random_uuid()::text AS uid,
           'sim-' || left(c.uuid::text, 8) || '-' || ordinal AS phone,
           NULL::bigint AS audience_id FROM recipients;

    WITH created AS (
        INSERT INTO audience_profiles (uid, phone_number, tags, color)
        SELECT uid, phone, ARRAY[tag_id::int], 'white' FROM simulation_recipients
        RETURNING id, uid
    )
    UPDATE simulation_recipients r SET audience_id = a.id FROM created a WHERE a.uid = r.uid;
    INSERT INTO blocked_audiences (audience_id) SELECT audience_id FROM simulation_recipients;

    SELECT count(*) FILTER (WHERE delivered), count(*) FILTER (WHERE clicked)
    INTO deliveries, clicks FROM simulation_recipients;
    stats := jsonb_build_object('aggregatedTotalRecords', c.num_audience, 'aggregatedTotalSent', c.num_audience,
        'aggregatedTotalParts', c.num_audience, 'aggregatedTotalDeliveredParts', deliveries,
        'aggregatedTotalUnDeliveredParts', c.num_audience - deliveries, 'aggregatedTotalUnKnownParts', 0,
        'updatedAt', now());
    UPDATE campaigns SET statistics = stats, click_count = clicks WHERE id = cid;

    INSERT INTO bundle_audience_selections (customer_id, bundle_id, campaign_id, correlation_id, audience_count)
    VALUES (c.customer_id, c.bundle_id, cid, 'simulation-' || cid, c.num_audience) RETURNING id INTO selection;
    INSERT INTO bundle_audience_selection_members (selection_id, bundle_id, audience_id, selection_order)
    SELECT selection, c.bundle_id, audience_id, ordinal-1 FROM simulation_recipients;
    INSERT INTO campaign_audience_tag_attributions (campaign_id, bundle_id, bundle_audience_selection_id,
        audience_id, assigned_tag_id, phase_type, selection_method, selection_order)
    SELECT cid, c.bundle_id, selection, audience_id, tag_id, c.phase,
           CASE WHEN c.phase = 'test' THEN 'random_per_tag' ELSE 'score_desc' END, ordinal-1
    FROM simulation_recipients;

    INSERT INTO processed_campaigns (campaign_id, campaign_json, audience_ids, audience_codes,
        statistics, bundle_audience_selection_id, is_current)
    SELECT cid, jsonb_build_object('bundle_id', c.bundle_id, 'platform', platform),
           array_agg(audience_id ORDER BY ordinal), array_agg(uid ORDER BY ordinal), stats, selection, true
    FROM simulation_recipients RETURNING id INTO processed;
    EXECUTE format('INSERT INTO %I (processed_campaign_id, phone_number, tracking_id, status, parts_delivered, created_at)
        SELECT $1, phone, uid, ''successful'', delivered::int, $2 FROM simulation_recipients', sent_table)
        USING processed, event_time;
    INSERT INTO campaign_status_jobs (processed_campaign_id, correlation_id, tracking_ids,
        scheduled_at, executed_at, platform)
    SELECT processed, 'simulation-status-' || cid, array_agg(uid ORDER BY ordinal), event_time, event_time, platform
    FROM simulation_recipients RETURNING id INTO job;
    EXECUTE format('INSERT INTO %I (job_id, processed_campaign_id, tracking_id, total_parts,
        total_delivered_parts, total_undelivered_parts, total_unknown_parts, created_at)
        SELECT $1, $2, uid, 1, delivered::int, 1-delivered::int, 0, $3 FROM simulation_recipients',
        platform || '_status_results') USING job, processed, event_time;

    -- Mark synthetic links complete so the external publisher skips them.
    INSERT INTO short_links (uid, campaign_id, phone_number, long_link, short_link, created_at, external_published_at)
    SELECT uid, cid, phone, 'https://example.invalid/simulation', 'https://example.invalid/' || uid,
           event_time, event_time FROM simulation_recipients;
    INSERT INTO short_link_clicks (short_link_id, uid, campaign_id, phone_number, user_agent, ip,
        long_link, short_link, created_at, is_test)
    SELECT l.id, l.uid, cid, r.phone, 'Mobile Safari', '192.0.2.1', l.long_link, l.short_link,
           event_time + random() * interval '59 minutes', false
    FROM simulation_recipients r JOIN short_links l ON l.uid = r.uid WHERE r.clicked;
    INSERT INTO campaign_click_rate_recipients (campaign_id, uid)
    SELECT cid, uid FROM simulation_recipients WHERE clicked;

    INSERT INTO bundle_action_files (bundle_id, original_file_name, storage_path, content_sha256,
        status, total_row_count, unique_uid_count, new_action_uid_count, eligible_action_uid_count,
        uploaded_by_customer_id, started_at, processed_at)
    SELECT c.bundle_id, 'simulation-' || cid || '.xlsx', 'demo/simulation-' || cid || '.xlsx',
           encode(sha256(convert_to(coalesce(string_agg(uid, ',' ORDER BY uid), ''), 'UTF8')), 'hex'),
           'processed', count(*), count(*), count(*), count(*), c.customer_id, now(), now()
    FROM simulation_recipients WHERE acted RETURNING id INTO action_file;
    INSERT INTO bundle_action_file_uids (bundle_action_file_id, bundle_id, uid, campaign_id,
        assigned_tag_id, phase_type, validation_status)
    SELECT action_file, c.bundle_id, uid, cid, tag_id, c.phase, 'eligible'
    FROM simulation_recipients WHERE acted;
END;
$simulation$;
