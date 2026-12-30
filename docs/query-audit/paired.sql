-- Run via psql in a disposable database migrated through 0201.
-- Temporary copies inherit real index expressions. All rows are synthetic.
\set ON_ERROR_STOP on
SET jit=off;
SET max_parallel_workers_per_gather=0;
CREATE TEMP TABLE results(n int, label text, ms numeric, blocks int, plan jsonb);
CREATE FUNCTION pg_temp.measure(n int, label text, q text) RETURNS void LANGUAGE plpgsql AS $$
DECLARE p jsonb;
BEGIN
  FOR i IN 1..6 LOOP
    EXECUTE 'EXPLAIN (ANALYZE, BUFFERS, TIMING OFF, FORMAT JSON) '||q INTO p;
    IF i>1 THEN
      INSERT INTO results VALUES(n,label,(p->0->>'Execution Time')::numeric,
        (p->0->'Plan'->>'Local Hit Blocks')::int+(p->0->'Plan'->>'Local Read Blocks')::int,p->0->'Plan');
    END IF;
  END LOOP;
END $$;
DO $$
DECLARE n int; t text; a record; q text; r text; x jsonb; y jsonb;
BEGIN
FOREACH n IN ARRAY ARRAY[1000,10000,100000] LOOP
  FOREACH t IN ARRAY ARRAY['campaigns','transactions','bundles','customers','short_link_clicks','bundle_action_files','bundle_action_file_uids'] LOOP
    EXECUTE format('CREATE TEMP TABLE %I (LIKE public.%I INCLUDING INDEXES)',t,t);
    FOR a IN SELECT attname FROM pg_attribute WHERE attrelid=('pg_temp.'||t)::regclass AND attnotnull AND attname<>'id' AND attnum>0 LOOP
      EXECUTE format('ALTER TABLE pg_temp.%I ALTER COLUMN %I DROP NOT NULL',t,a.attname);
    END LOOP;
  END LOOP;
  INSERT INTO pg_temp.bundle_action_files(id,bundle_id,status) VALUES (1,1,'processed'),(2,1,'processing'),(3,1,'processing');
  INSERT INTO pg_temp.bundle_action_file_uids(id,bundle_action_file_id,bundle_id,uid,validation_status)
    SELECT i,1,1,'user-'||i,'eligible' FROM generate_series(1,n)i
    UNION ALL SELECT n+i,2,1,'user-'||i*2,'eligible' FROM generate_series(1,10)i
    UNION ALL SELECT 2*n+i,3,1,'user-'||i*2,'eligible' FROM generate_series(1,n)i;
  ANALYZE pg_temp.bundle_action_files,pg_temp.bundle_action_file_uids;
  INSERT INTO pg_temp.bundles(id,customer_id,title,updated_at)
  SELECT i,i%100,'Bundle '||i,now()-i*interval '1 minute' FROM generate_series(1,n)i;
  INSERT INTO pg_temp.customers(id,company_name,is_active,created_at)
  SELECT i,'Company '||i,true,now()-i*interval '1 minute' FROM generate_series(1,n)i;
  INSERT INTO pg_temp.campaigns(id,customer_id,bundle_id,status,updated_at,scheduled_at,spec)
  SELECT i,i%100,i,'initiated',now()-i*interval '1 minute',s,
    jsonb_build_object('schedule_at',s,'title',CASE WHEN i%1000=0 THEN 'needle' ELSE 'summer' END||i)
  FROM (SELECT i,now()+(i-n/2)*interval '1 minute' s FROM generate_series(1,n)i) x;
  INSERT INTO pg_temp.transactions(id,customer_id,wallet_id,created_at,metadata)
  SELECT i,i%100,i%100,now()-i*interval '1 minute',jsonb_build_object('campaign_id',i,'customer_id',i%100,'source','campaign_update','operation','reserve_budget') FROM generate_series(1,n)i;
  INSERT INTO pg_temp.short_link_clicks(id,campaign_id,uid,scenario_id,short_link_id,is_test)
  SELECT i,i%100,'uid-'||i,i%100,i,false FROM generate_series(1,n)i;
  ANALYZE pg_temp.campaigns,pg_temp.bundles,pg_temp.transactions,pg_temp.customers,pg_temp.short_link_clicks;

 FOR a IN SELECT indexname FROM pg_indexes WHERE schemaname=(SELECT nspname FROM pg_namespace WHERE oid=pg_my_temp_schema()) AND tablename='campaigns' AND indexdef LIKE '%gin_trgm_ops%' LOOP
 EXECUTE format('DROP INDEX pg_temp.%I',a.indexname);
 END LOOP;

 q := $sql$ SELECT count(*) AS hits FROM campaigns WHERE spec->>'title' ILIKE '%needle%' $sql$;
 r := $sql$ SELECT count(*) AS hits FROM campaigns WHERE spec->>'title' ILIKE '%needle%' $sql$;
 EXECUTE 'SELECT jsonb_agg(v) FROM ('||q||') v' INTO x;
 PERFORM pg_temp.measure(n,'Title old',q);
 CREATE INDEX ON pg_temp.campaigns USING gin ((spec->>'title') gin_trgm_ops); ANALYZE pg_temp.campaigns;
 EXECUTE 'SELECT jsonb_agg(v) FROM ('||r||') v' INTO y;
 IF x IS DISTINCT FROM y THEN RAISE EXCEPTION 'Title mismatch % %',x,y; END IF;
 PERFORM pg_temp.measure(n,'Title new',r);

 q := $sql$ SELECT id FROM campaigns WHERE (spec->>'schedule_at')::timestamptz>now()-interval '1 hour' AND (spec->>'schedule_at')::timestamptz<now() ORDER BY id $sql$;
 r := $sql$ SELECT id FROM campaigns WHERE scheduled_at>now()-interval '1 hour' AND scheduled_at<now() ORDER BY id $sql$;
 EXECUTE 'SELECT jsonb_agg(v) FROM ('||q||') v' INTO x;
 PERFORM pg_temp.measure(n,'Window old',q);

 EXECUTE 'SELECT jsonb_agg(v) FROM ('||r||') v' INTO y;
 IF x IS DISTINCT FROM y THEN RAISE EXCEPTION 'Window mismatch % %',x,y; END IF;
 PERFORM pg_temp.measure(n,'Window new',r);

 q := $sql$ SELECT id FROM campaigns ORDER BY yamata_try_timestamptz(spec->>'schedule_at') NULLS LAST,id LIMIT 25 $sql$;
 r := $sql$ SELECT id FROM campaigns ORDER BY scheduled_at NULLS LAST,id LIMIT 25 $sql$;
 EXECUTE 'SELECT jsonb_agg(v) FROM ('||q||') v' INTO x;
 PERFORM pg_temp.measure(n,'Order old',q);

 EXECUTE 'SELECT jsonb_agg(v) FROM ('||r||') v' INTO y;
 IF x IS DISTINCT FROM y THEN RAISE EXCEPTION 'Order mismatch % %',x,y; END IF;
 PERFORM pg_temp.measure(n,'Order new',r);

 q := $sql$ SELECT count(*)>0 AS found FROM campaigns WHERE customer_id=1 $sql$;
 r := $sql$ SELECT EXISTS(SELECT 1 FROM campaigns WHERE customer_id=1) AS found $sql$;
 EXECUTE 'SELECT jsonb_agg(v) FROM ('||q||') v' INTO x;
 PERFORM pg_temp.measure(n,'Presence old',q);

 EXECUTE 'SELECT jsonb_agg(v) FROM ('||r||') v' INTO y;
 IF x IS DISTINCT FROM y THEN RAISE EXCEPTION 'Presence mismatch % %',x,y; END IF;
 PERFORM pg_temp.measure(n,'Presence new',r);

 q := $sql$ SELECT ARRAY[(SELECT COUNT(*) FROM bundle_action_file_uids u
      WHERE u.bundle_action_file_id=2
        AND NOT EXISTS (
          SELECT 1 FROM bundle_action_file_uids other_u
          JOIN bundle_action_files other_f ON other_f.id=other_u.bundle_action_file_id
          WHERE other_f.bundle_id=1 AND other_f.status='processed'
            AND other_f.id<>2 AND other_u.uid=u.uid
        )
    ),
    (SELECT COUNT(*) FROM bundle_action_file_uids u
      WHERE u.bundle_action_file_id=2
        AND EXISTS (
          SELECT 1 FROM bundle_action_file_uids other_u
          JOIN bundle_action_files other_f ON other_f.id=other_u.bundle_action_file_id
          WHERE other_f.bundle_id=1 AND other_f.status='processed'
            AND other_f.id<>2 AND other_u.uid=u.uid
        )
    ),
    (SELECT COUNT(*) FROM bundle_action_file_uids WHERE bundle_action_file_id=2 AND validation_status='outside_bundle'),
    (SELECT COUNT(*) FROM bundle_action_file_uids WHERE bundle_action_file_id=2 AND validation_status='unassigned_tag'),
    (SELECT COUNT(*) FROM bundle_action_file_uids WHERE bundle_action_file_id=2 AND validation_status='missing_delivery'),
    (SELECT COUNT(*) FROM bundle_action_file_uids WHERE bundle_action_file_id=2 AND validation_status='eligible')] AS counters $sql$;
 r := $sql$ SELECT ARRAY[COUNT(*) - COUNT(previous.uid), COUNT(previous.uid),
             COUNT(*) FILTER (WHERE u.validation_status='outside_bundle'),
             COUNT(*) FILTER (WHERE u.validation_status='unassigned_tag'),
             COUNT(*) FILTER (WHERE u.validation_status='missing_delivery'),
             COUNT(*) FILTER (WHERE u.validation_status='eligible')
      ] AS counters FROM bundle_action_file_uids u
      LEFT JOIN (
          SELECT DISTINCT other_u.uid
          FROM bundle_action_file_uids other_u
          JOIN bundle_action_files other_f ON other_f.id=other_u.bundle_action_file_id
          WHERE other_f.bundle_id=1 AND other_f.status='processed'
            AND other_f.id<>2
      ) previous ON previous.uid=u.uid
      WHERE u.bundle_action_file_id=2
     $sql$;
 EXECUTE 'SELECT jsonb_agg(v) FROM ('||q||') v' INTO x;
 PERFORM pg_temp.measure(n,'Small old',q);

 EXECUTE 'SELECT jsonb_agg(v) FROM ('||r||') v' INTO y;
 IF x IS DISTINCT FROM y THEN RAISE EXCEPTION 'Small mismatch % %',x,y; END IF;
 PERFORM pg_temp.measure(n,'Small new',r);

 q := $sql$ SELECT ARRAY[(SELECT COUNT(*) FROM bundle_action_file_uids u
      WHERE u.bundle_action_file_id=3
        AND NOT EXISTS (
          SELECT 1 FROM bundle_action_file_uids other_u
          JOIN bundle_action_files other_f ON other_f.id=other_u.bundle_action_file_id
          WHERE other_f.bundle_id=1 AND other_f.status='processed'
            AND other_f.id<>3 AND other_u.uid=u.uid
        )
    ),
    (SELECT COUNT(*) FROM bundle_action_file_uids u
      WHERE u.bundle_action_file_id=3
        AND EXISTS (
          SELECT 1 FROM bundle_action_file_uids other_u
          JOIN bundle_action_files other_f ON other_f.id=other_u.bundle_action_file_id
          WHERE other_f.bundle_id=1 AND other_f.status='processed'
            AND other_f.id<>3 AND other_u.uid=u.uid
        )
    ),
    (SELECT COUNT(*) FROM bundle_action_file_uids WHERE bundle_action_file_id=3 AND validation_status='outside_bundle'),
    (SELECT COUNT(*) FROM bundle_action_file_uids WHERE bundle_action_file_id=3 AND validation_status='unassigned_tag'),
    (SELECT COUNT(*) FROM bundle_action_file_uids WHERE bundle_action_file_id=3 AND validation_status='missing_delivery'),
    (SELECT COUNT(*) FROM bundle_action_file_uids WHERE bundle_action_file_id=3 AND validation_status='eligible')] AS counters $sql$;
 r := $sql$ SELECT ARRAY[COUNT(*) - COUNT(previous.uid), COUNT(previous.uid),
             COUNT(*) FILTER (WHERE u.validation_status='outside_bundle'),
             COUNT(*) FILTER (WHERE u.validation_status='unassigned_tag'),
             COUNT(*) FILTER (WHERE u.validation_status='missing_delivery'),
             COUNT(*) FILTER (WHERE u.validation_status='eligible')
      ] AS counters FROM bundle_action_file_uids u
      LEFT JOIN (
          SELECT DISTINCT other_u.uid
          FROM bundle_action_file_uids other_u
          JOIN bundle_action_files other_f ON other_f.id=other_u.bundle_action_file_id
          WHERE other_f.bundle_id=1 AND other_f.status='processed'
            AND other_f.id<>3
      ) previous ON previous.uid=u.uid
      WHERE u.bundle_action_file_id=3
     $sql$;
 EXECUTE 'SELECT jsonb_agg(v) FROM ('||q||') v' INTO x;
 PERFORM pg_temp.measure(n,'Bulk old',q);

 EXECUTE 'SELECT jsonb_agg(v) FROM ('||r||') v' INTO y;
 IF x IS DISTINCT FROM y THEN RAISE EXCEPTION 'Bulk mismatch % %',x,y; END IF;
 PERFORM pg_temp.measure(n,'Bulk new',r);

 CREATE TEMP TABLE calc(id bigint PRIMARY KEY, bundle_id int,campaign_id int,status text);
 CREATE INDEX ON calc(bundle_id,campaign_id,id) WHERE status='committed';
 INSERT INTO calc SELECT i,i%10,i,'committed' FROM generate_series(1,1000)i;
 CREATE TEMP TABLE members(id bigint PRIMARY KEY,calculation_id bigint,audience_id bigint,UNIQUE(calculation_id,audience_id));
 INSERT INTO members SELECT i,10,i FROM generate_series(1,n)i;
 ANALYZE pg_temp.calc,pg_temp.members;

 q := $sql$ SELECT c.campaign_id,c.id,count(m.id) AS members FROM calc c JOIN members m ON m.calculation_id=c.id WHERE c.bundle_id=0 AND c.campaign_id<>1 AND c.status='committed' GROUP BY c.campaign_id,c.id ORDER BY 1,2 $sql$;
 r := $sql$ SELECT c.campaign_id,c.id,count(*) AS members FROM calc c JOIN members m ON m.calculation_id=c.id WHERE c.bundle_id=0 AND c.campaign_id<>1 AND c.status='committed' GROUP BY c.campaign_id,c.id ORDER BY 1,2 $sql$;
 EXECUTE 'SELECT jsonb_agg(v) FROM ('||q||') v' INTO x;
 PERFORM pg_temp.measure(n,'Fingerprint old',q);

 EXECUTE 'SELECT jsonb_agg(v) FROM ('||r||') v' INTO y;
 IF x IS DISTINCT FROM y THEN RAISE EXCEPTION 'Fingerprint mismatch % %',x,y; END IF;
 PERFORM pg_temp.measure(n,'Fingerprint new',r);

 DROP TABLE pg_temp.calc,pg_temp.members;
 FOR a IN SELECT indexname FROM pg_indexes WHERE schemaname=(SELECT nspname FROM pg_namespace WHERE oid=pg_my_temp_schema()) AND tablename='transactions' AND indexdef LIKE '%yamata_transaction_campaign_id%' LOOP
 EXECUTE format('DROP INDEX pg_temp.%I',a.indexname);
 END LOOP;

 q := $sql$ SELECT metadata FROM transactions WHERE deleted_at IS NULL AND (metadata->>'campaign_id')::bigint=100 AND metadata->>'source'='campaign_update' AND metadata->>'operation'='reserve_budget' ORDER BY id DESC LIMIT 1 $sql$;
 r := $sql$ SELECT metadata FROM transactions WHERE deleted_at IS NULL AND metadata->>'campaign_id' IS NOT NULL AND (yamata_transaction_campaign_id(metadata->>'campaign_id')=100 OR yamata_transaction_campaign_id(metadata->>'campaign_id') IS NULL) AND (metadata->>'campaign_id')::bigint=100 AND metadata->>'source'='campaign_update' AND metadata->>'operation'='reserve_budget' ORDER BY id DESC LIMIT 1 $sql$;
 EXECUTE 'SELECT jsonb_agg(v) FROM ('||q||') v' INTO x;
 PERFORM pg_temp.measure(n,'Transaction old',q);
 CREATE INDEX ON pg_temp.transactions (yamata_transaction_campaign_id(metadata->>'campaign_id'),id DESC) WHERE deleted_at IS NULL AND metadata->>'campaign_id' IS NOT NULL; ANALYZE pg_temp.transactions;
 EXECUTE 'SELECT jsonb_agg(v) FROM ('||r||') v' INTO y;
 IF x IS DISTINCT FROM y THEN RAISE EXCEPTION 'Transaction mismatch % %',x,y; END IF;
 PERFORM pg_temp.measure(n,'Transaction new',r);

 DROP TABLE pg_temp.campaigns,pg_temp.bundles,pg_temp.transactions,pg_temp.customers,pg_temp.short_link_clicks,pg_temp.bundle_action_files,pg_temp.bundle_action_file_uids;
END LOOP;
END $$;
DO $$
DECLARE n int; a record; q text; x jsonb; y jsonb;
BEGIN
FOREACH n IN ARRAY ARRAY[1000,10000,100000] LOOP
 CREATE TEMP TABLE bundles (LIKE public.bundles INCLUDING INDEXES);
 FOR a IN SELECT attname FROM pg_attribute WHERE attrelid='pg_temp.bundles'::regclass AND attnotnull AND attname<>'id' AND attnum>0 LOOP
  EXECUTE format('ALTER TABLE pg_temp.bundles ALTER COLUMN %I DROP NOT NULL',a.attname);
 END LOOP;
 SELECT indexname INTO STRICT a FROM pg_indexes WHERE schemaname=(SELECT nspname FROM pg_namespace WHERE oid=pg_my_temp_schema()) AND tablename='bundles' AND indexdef LIKE '%(customer_id, updated_at DESC, id DESC)%';
 EXECUTE format('DROP INDEX pg_temp.%I',a.indexname);
 INSERT INTO pg_temp.bundles(id,customer_id,title,updated_at)
 SELECT i,i%100,'Bundle '||i,now()-(i/200)*interval '1 minute' FROM generate_series(1,n)i;
 ANALYZE pg_temp.bundles;
 q := 'SELECT * FROM bundles WHERE customer_id=1 ORDER BY updated_at DESC,id DESC LIMIT 25';
 EXECUTE 'SELECT jsonb_agg(v) FROM ('||q||') v' INTO x;
 PERFORM pg_temp.measure(n,'Page old',q);
 PERFORM pg_temp.measure(n,'Total old','SELECT count(*) FROM bundles WHERE customer_id=1');
 CREATE INDEX ON pg_temp.bundles(customer_id,updated_at DESC,id DESC);
 ANALYZE pg_temp.bundles;
 EXECUTE 'SELECT jsonb_agg(v) FROM ('||q||') v' INTO y;
 IF x IS DISTINCT FROM y OR (SELECT count(*) FROM pg_temp.bundles WHERE customer_id=1)<>n/100 THEN RAISE EXCEPTION 'Bundle results differ'; END IF;
 PERFORM pg_temp.measure(n,'Page new',q);
 PERFORM pg_temp.measure(n,'Total new','SELECT count(*) FROM bundles WHERE customer_id=1');
 DROP TABLE pg_temp.bundles;
END LOOP;
END $$;
COPY (SELECT label,n,percentile_disc(0.5) WITHIN GROUP (ORDER BY ms) AS median_ms FROM results GROUP BY label,n ORDER BY label,n) TO STDOUT WITH CSV HEADER;
