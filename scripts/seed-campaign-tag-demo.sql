-- APP_ENV=development EXTERNAL_SERVICES_MODE=mock psql -X -d yamata_development -v customer_id=6 -f scripts/seed-campaign-tag-demo.sql
-- Requires migrations through 0199. All recipients are synthetic and blocked.
\set ON_ERROR_STOP on
\set demo_env ''
\set demo_mode ''
\getenv demo_env APP_ENV
\getenv demo_mode EXTERNAL_SERVICES_MODE
BEGIN;
SET LOCAL lock_timeout = '5s';
SELECT set_config('demo.environment', :'demo_env', true) AS environment,
       set_config('demo.mode', :'demo_mode', true) AS mode \gset
SELECT set_config('demo.customer_id', :'customer_id', true) AS owner_id \gset

DO $seed$
DECLARE
    owner_id integer := current_setting('demo.customer_id')::integer;
    bid integer;
    cid integer;
    run_id bigint;
    batch bigint;
    attempt bigint;
    selection bigint;
    processed bigint;
    job_id bigint;
    file_id bigint;
    campaign record;
    sent integer;
    delivered integer;
    clicks integer;
    stats jsonb;
    event_time timestamptz;
    marker constant text := 'campaign-tag-performance-v1';
BEGIN
    IF current_setting('demo.environment') <> 'development' OR current_setting('demo.mode') <> 'mock' THEN
        RAISE EXCEPTION 'Campaign demo requires APP_ENV=development and EXTERNAL_SERVICES_MODE=mock';
    END IF;
    IF current_database() !~ '_development$'
       OR to_regclass('public.yamata_development_migrations') IS NULL
       OR inet_server_addr() NOT IN ('127.0.0.1','::1') THEN
        RAISE EXCEPTION 'Choose a local _development database initialized by scripts/setup-development.sh';
    END IF;
    IF NOT EXISTS (SELECT FROM customers WHERE id = owner_id AND is_active) THEN
        RAISE EXCEPTION 'Expected an active customer, got %', owner_id;
    END IF;
    PERFORM pg_advisory_xact_lock(hashtext(marker), owner_id);
    SELECT id INTO bid FROM bundles WHERE customer_id = owner_id AND metadata->>'demo_seed' = marker;
    IF FOUND THEN
        RAISE NOTICE 'Demo already exists for customer % in bundle %', owner_id, bid;
        RETURN;
    END IF;

    INSERT INTO bundles (title, customer_id, objective, target_audience_persona, description,
                         metadata, action_data_updated_at)
    VALUES ('Demo | Trail Store', owner_id, 'Promote a weekend hiking collection',
            'Weekend hikers and outdoor shoppers', 'Synthetic campaign reporting demo',
            jsonb_build_object('demo_seed', marker), now())
    RETURNING id INTO bid;

    CREATE TEMP TABLE demo_tags ON COMMIT DROP AS
    SELECT * FROM (VALUES
        (1, 'Hiking', 96, 7500), (2, 'Camping', 84, 5200),
        (3, 'Running', 72, 3800), (4, 'Cycling', 58, 2400)
    ) AS t(pos, title, fit, capacity);
    ALTER TABLE demo_tags ADD COLUMN tag_id bigint;
    WITH created AS (
        INSERT INTO tags (name, display_title, audience_count, audience_persona)
        SELECT 'demo-trail-' || bid || '-' || pos, 'Demo · ' || title, capacity, title || ' enthusiasts'
        FROM demo_tags ORDER BY pos RETURNING id, name
    )
    UPDATE demo_tags t SET tag_id = c.id FROM created c
    WHERE c.name = 'demo-trail-' || bid || '-' || t.pos;

    INSERT INTO bundle_tag_evaluation_runs (bundle_id, customer_id, target_persona_snapshot,
                                            persona_analysis_prompt_snapshot, tag_batch_size)
    SELECT bid, owner_id, target_audience_persona, 'Synthetic evaluation', 4 FROM bundles WHERE id = bid
    RETURNING id INTO run_id;
    INSERT INTO bundle_tag_evaluation_batches (evaluation_run_id, batch_number, tag_count, first_tag_id,
                                               last_tag_id, tags_snapshot)
    SELECT run_id, 1, count(*), min(tag_id), max(tag_id), jsonb_agg(t ORDER BY pos) FROM demo_tags t
    RETURNING id INTO batch;
    INSERT INTO bundle_tag_evaluation_batch_attempts
        (batch_id, attempt_number, request_payload, model_name, requested_at, responded_at)
    VALUES (batch, 1, '{}', 'synthetic', now(), now()) RETURNING id INTO attempt;
    INSERT INTO bundle_tag_scores (evaluation_run_id, batch_id, batch_attempt_id, bundle_id, tag_id,
        tag_name_snapshot, tag_display_title_snapshot, tag_audience_count_snapshot, bundle_fit_score,
        fit_level, relation_type, reason, raw_result)
    SELECT run_id, batch, attempt, bid, t.id, t.name, t.display_title, t.audience_count, d.fit,
           CASE WHEN d.fit >= 80 THEN 'high' ELSE 'medium' END, 'direct', 'Demo score', '{}'
    FROM demo_tags d JOIN tags t ON t.id = d.tag_id;
    INSERT INTO bundle_tag_evaluation_events (evaluation_run_id, event_type)
    VALUES (run_id, 'evaluation_completed');

    CREATE TEMP TABLE demo_recipients (
        campaign_id integer, tag_id bigint, ordinal integer, uid text, phone text,
        delivered boolean, clicked boolean, acted boolean, audience_id bigint
    ) ON COMMIT DROP;

    -- Each of the first three tags has 25 sends. Cycling exercises the empty state.
    FOR campaign IN SELECT * FROM (VALUES
        (1, 'Test | Trail essentials', 'test', ARRAY[20,20,20], ARRAY[4,2,0], ARRAY[2,1,0]),
        (2, 'Execution | Weekend offer', 'execution', ARRAY[25,20,20], ARRAY[3,6,2], ARRAY[1,3,0]),
        (3, 'Execution | Final reminder', 'execution', ARRAY[20,25,20], ARRAY[1,4,5], ARRAY[0,2,3])
    ) AS c(seq, title, phase, deliveries, clickers, actions)
    LOOP
        event_time := now() - (4 - campaign.seq) * interval '1 day';
        INSERT INTO campaigns (customer_id, status, spec, bundle_id, phase, num_audience, created_at, updated_at)
        VALUES (owner_id, 'executed',
                jsonb_build_object('title', campaign.title, 'audience_targeting_method', 'smart_targeting',
                  'platform', 'sms', 'content', 'Demo hiking collection', 'adlink', 'https://example.invalid/trail',
                  'schedule_at', event_time), bid, campaign.phase::campaign_phase, 75, event_time, event_time)
        RETURNING id INTO cid;

        INSERT INTO campaign_selected_tags (campaign_id, bundle_id, tag_id, selection_order,
            bundle_persona_fit_score_snapshot, tag_display_title_snapshot, tag_audience_count_snapshot,
            selected_by_customer_id)
        SELECT cid, bid, tag_id, pos-1, CASE WHEN pos <> 2 THEN fit END, 'Demo · ' || title, capacity, owner_id
        FROM demo_tags;

        INSERT INTO demo_recipients
        SELECT cid, tag_id, (pos-1)*25 + n, 'trail-' || cid || '-' || pos || '-' || n,
               'demo-' || cid || '-' || ((pos-1)*25 + n),
               n <= campaign.deliveries[pos], n <= campaign.clickers[pos], n <= campaign.actions[pos], NULL
        FROM demo_tags CROSS JOIN generate_series(1,25) n WHERE pos <= 3;

        WITH created AS (
            INSERT INTO audience_profiles (uid, phone_number, tags, color)
            SELECT uid, phone, ARRAY[tag_id::int], 'white' FROM demo_recipients WHERE campaign_id = cid
            RETURNING id, uid
        )
        UPDATE demo_recipients d SET audience_id = a.id FROM created a WHERE a.uid = d.uid;
        INSERT INTO blocked_audiences (audience_id)
        SELECT audience_id FROM demo_recipients WHERE campaign_id = cid;

        SELECT count(*), count(*) FILTER (WHERE d.delivered), count(*) FILTER (WHERE clicked)
        INTO sent, delivered, clicks FROM demo_recipients d WHERE campaign_id = cid;
        stats := jsonb_build_object('aggregatedTotalRecords', sent, 'aggregatedTotalSent', sent,
            'aggregatedTotalParts', sent, 'aggregatedTotalDeliveredParts', delivered,
            'aggregatedTotalUnDeliveredParts', sent-delivered, 'aggregatedTotalUnKnownParts', 0,
            'updatedAt', event_time);
        UPDATE campaigns SET statistics = stats, click_count = clicks WHERE id = cid;
        INSERT INTO bundle_audience_selections (customer_id, bundle_id, campaign_id, correlation_id, audience_count)
        VALUES (owner_id, bid, cid, 'trail-selection-' || cid, sent) RETURNING id INTO selection;
        INSERT INTO bundle_audience_selection_members (selection_id, bundle_id, audience_id, selection_order)
        SELECT selection, bid, audience_id, ordinal-1 FROM demo_recipients WHERE campaign_id = cid;
        INSERT INTO campaign_audience_tag_attributions (campaign_id, bundle_id, bundle_audience_selection_id,
            audience_id, assigned_tag_id, phase_type, selection_method, selection_order)
        SELECT cid, bid, selection, audience_id, tag_id, campaign.phase::campaign_phase,
               CASE WHEN campaign.phase = 'test' THEN 'random_per_tag' ELSE 'score_desc' END, ordinal-1
        FROM demo_recipients WHERE campaign_id = cid;
        INSERT INTO processed_campaigns (campaign_id, campaign_json, audience_ids, audience_codes,
            statistics, bundle_audience_selection_id, is_current)
        SELECT cid, jsonb_build_object('bundle_id', bid, 'platform', 'sms'), array_agg(audience_id ORDER BY ordinal),
               array_agg(uid ORDER BY ordinal), stats, selection, true
        FROM demo_recipients WHERE campaign_id = cid RETURNING id INTO processed;
        INSERT INTO sent_sms (processed_campaign_id, phone_number, tracking_id, status, created_at)
        SELECT processed, phone, uid, 'successful', event_time FROM demo_recipients WHERE campaign_id = cid;
        INSERT INTO campaign_status_jobs (processed_campaign_id, correlation_id, tracking_ids,
            scheduled_at, executed_at, platform)
        SELECT processed, 'trail-status-' || cid, array_agg(uid ORDER BY ordinal), event_time, event_time, 'sms'
        FROM demo_recipients WHERE campaign_id = cid RETURNING id INTO job_id;
        INSERT INTO sms_status_results (job_id, processed_campaign_id, tracking_id, total_parts,
            total_delivered_parts, total_undelivered_parts, total_unknown_parts, created_at)
        SELECT job_id, processed, uid, 1, d.delivered::int, 1-d.delivered::int, 0, event_time
        FROM demo_recipients d WHERE campaign_id = cid;
        INSERT INTO short_links (uid, campaign_id, phone_number, long_link, short_link, created_at)
        SELECT uid, cid, phone, 'https://example.invalid/trail', 'https://example.invalid/' || uid, event_time
        FROM demo_recipients WHERE campaign_id = cid;
        INSERT INTO short_link_clicks (short_link_id, uid, campaign_id, phone_number, user_agent, ip,
            long_link, short_link, created_at, is_test)
        SELECT l.id, l.uid, cid, d.phone, 'Mobile Safari', '192.0.2.1', l.long_link, l.short_link,
               event_time + d.ordinal * interval '1 minute', false
        FROM demo_recipients d JOIN short_links l ON l.uid = d.uid WHERE d.campaign_id = cid AND d.clicked;
        INSERT INTO campaign_click_rate_recipients (campaign_id, uid)
        SELECT cid, uid FROM demo_recipients WHERE campaign_id = cid AND clicked;
    END LOOP;

    INSERT INTO bundle_action_files (bundle_id, original_file_name, storage_path, content_sha256,
        status, total_row_count, unique_uid_count, new_action_uid_count, eligible_action_uid_count,
        uploaded_by_customer_id, started_at, processed_at)
    SELECT bid, 'demo-actions.xlsx', 'demo/trail-' || bid || '/demo-actions.xlsx',
           encode(sha256(convert_to(string_agg(uid, ',' ORDER BY uid), 'UTF8')), 'hex'),
           'processed', count(*), count(*), count(*), count(*), owner_id, now(), now()
    FROM demo_recipients WHERE acted RETURNING id INTO file_id;
    INSERT INTO bundle_action_file_uids (bundle_action_file_id, bundle_id, uid, campaign_id,
        assigned_tag_id, phase_type, validation_status)
    SELECT file_id, bid, d.uid, c.id, d.tag_id, c.phase, 'eligible'
    FROM demo_recipients d JOIN campaigns c ON c.id = d.campaign_id WHERE acted;

    INSERT INTO campaign_tag_test_reports (campaign_id, bundle_id, status, calculation_version,
        attempt_count, started_at, finished_at, last_calculated_click_id)
    SELECT campaign_id, bid, 'prepared', 3, 1, now(), now(), max(id)
    FROM short_link_clicks WHERE campaign_id IN (SELECT id FROM campaigns WHERE bundle_id = bid)
    GROUP BY campaign_id;

    INSERT INTO campaign_tag_test_performances (campaign_id, bundle_id, tag_id, phase_type,
        tag_display_title_snapshot, bundle_persona_fit_score_snapshot, selected_count, sent_count,
        delivered_count, click_count, calculation_version)
    SELECT c.id, bid, d.tag_id, c.phase, 'Demo · ' || t.title, t.fit, count(*), count(*),
           count(*) FILTER (WHERE d.delivered), count(*) FILTER (WHERE d.clicked), 3
    FROM demo_recipients d JOIN campaigns c ON c.id = d.campaign_id JOIN demo_tags t USING (tag_id)
    GROUP BY c.id, d.tag_id, t.title, t.fit;

    INSERT INTO tag_test_phase_performance_summaries (bundle_id, tag_id, total_test_selected_count,
        total_test_sent_count, total_test_delivered_count, total_test_click_count, calculation_version)
    SELECT bid, tag_id, sum(selected_count), sum(sent_count), sum(delivered_count), sum(click_count), 3
    FROM campaign_tag_test_performances WHERE bundle_id = bid AND phase_type = 'test' GROUP BY tag_id;
    INSERT INTO tag_overall_performance_summaries (bundle_id, tag_id, total_selected_count,
        total_sent_count, total_delivered_count, total_click_count, calculation_version)
    SELECT bid, tag_id, sum(selected_count), sum(sent_count), sum(delivered_count), sum(click_count), 3
    FROM campaign_tag_test_performances WHERE bundle_id = bid GROUP BY tag_id;

    INSERT INTO campaign_tag_action_metrics (bundle_id, campaign_id, tag_id, action_count, eligible_delivered_count)
    SELECT bid, campaign_id, tag_id, count(*) FILTER (WHERE acted), count(*)
    FROM demo_recipients d WHERE d.delivered GROUP BY campaign_id, tag_id;
    INSERT INTO bundle_action_campaign_metrics (bundle_id, campaign_id, action_count, eligible_delivered_count)
    SELECT bid, campaign_id, sum(action_count), sum(eligible_delivered_count)
    FROM campaign_tag_action_metrics WHERE bundle_id = bid GROUP BY campaign_id;
    INSERT INTO bundle_action_tag_metrics (bundle_id, tag_id, test_action_count, test_eligible_delivered_count,
        overall_action_count, overall_eligible_delivered_count)
    SELECT bid, tag_id, sum(action_count) FILTER (WHERE phase = 'test'),
           sum(eligible_delivered_count) FILTER (WHERE phase = 'test'), sum(action_count), sum(eligible_delivered_count)
    FROM campaign_tag_action_metrics a JOIN campaigns c ON c.id = a.campaign_id WHERE a.bundle_id = bid GROUP BY tag_id;
    INSERT INTO bundle_action_summaries (bundle_id, has_active_action_files, action_count, eligible_delivered_count)
    SELECT bid, true, sum(action_count), sum(eligible_delivered_count)
    FROM campaign_tag_action_metrics WHERE bundle_id = bid;
END;
$seed$;

SELECT b.id AS bundle_id, c.id AS campaign_id, c.uuid, c.spec->>'title' AS title,
       c.click_count, a.action_count, a.eligible_delivered_count
FROM bundles b JOIN campaigns c ON c.bundle_id = b.id
JOIN bundle_action_campaign_metrics a ON a.campaign_id = c.id AND a.bundle_id = b.id
WHERE b.customer_id = :'customer_id' AND b.metadata->>'demo_seed' = 'campaign-tag-performance-v1'
ORDER BY c.id;
COMMIT;
