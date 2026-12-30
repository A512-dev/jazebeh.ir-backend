-- Run via psql in a disposable database migrated through 0199.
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
DECLARE n int; t text; a record;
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
  FOR a IN SELECT 2 AS id,'10' AS size UNION ALL SELECT 3,'N' LOOP
    PERFORM pg_temp.measure(n,'Upload '||a.size||' distinct join',format($q$
      SELECT count(*)-count(previous.uid),count(previous.uid),
             count(*) FILTER(WHERE u.validation_status='eligible')
      FROM bundle_action_file_uids u LEFT JOIN (
        SELECT DISTINCT x.uid FROM bundle_action_file_uids x JOIN bundle_action_files f ON f.id=x.bundle_action_file_id
        WHERE f.bundle_id=1 AND f.status='processed' AND f.id<>%s
      ) previous ON previous.uid=u.uid WHERE u.bundle_action_file_id=%s$q$,a.id,a.id));
    PERFORM pg_temp.measure(n,'Upload '||a.size||' bounded probe',format($q$
      SELECT count(*)-count(previous.hit),count(previous.hit),
             count(*) FILTER(WHERE u.validation_status='eligible')
      FROM bundle_action_file_uids u LEFT JOIN LATERAL (
        SELECT 1 AS hit FROM bundle_action_file_uids x JOIN bundle_action_files f ON f.id=x.bundle_action_file_id
        WHERE x.bundle_id=1 AND x.uid=u.uid AND f.bundle_id=1 AND f.status='processed' AND f.id<>%s LIMIT 1
      ) previous ON true WHERE u.bundle_action_file_id=%s$q$,a.id,a.id));
  END LOOP;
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
  PERFORM pg_temp.measure(n,'Campaign ID','SELECT * FROM campaigns WHERE id=123');
  PERFORM pg_temp.measure(n,'Campaign count','SELECT count(*) FROM campaigns WHERE customer_id=1');
  PERFORM pg_temp.measure(n,'Campaign exists','SELECT EXISTS(SELECT 1 FROM campaigns WHERE customer_id=1)');
  PERFORM pg_temp.measure(n,'Selective title',$q$SELECT count(*) FROM campaigns WHERE spec->>'title' ILIKE '%needle%'$q$);
  PERFORM pg_temp.measure(n,'Common title',$q$SELECT count(*) FROM campaigns WHERE spec->>'title' ILIKE '%summer%'$q$);
  PERFORM pg_temp.measure(n,'Customer newest','SELECT id FROM campaigns WHERE customer_id=1 ORDER BY updated_at DESC LIMIT 25');
  PERFORM pg_temp.measure(n,'Admin default',$q$SELECT id FROM campaigns ORDER BY
    CASE WHEN status IN ('initiated','in-progress') THEN 1 ELSE 0 END,
    CASE WHEN scheduled_at IS NULL AND COALESCE(spec->>'schedule_at','')='' THEN 0 ELSE 1 END,
    CASE WHEN scheduled_at>=now() THEN 0 ELSE 1 END,
    CASE WHEN scheduled_at>=now() THEN scheduled_at END ASC NULLS LAST,
    CASE WHEN scheduled_at<now() THEN scheduled_at END DESC NULLS LAST,id LIMIT 25$q$);
  PERFORM pg_temp.measure(n,'Joined bundle title',$q$SELECT count(*) FROM campaigns c LEFT JOIN bundles b ON b.id=c.bundle_id WHERE b.title ILIKE '%le 999%'$q$);
  PERFORM pg_temp.measure(n,'Customer name',$q$SELECT count(*) FROM customers WHERE company_name ILIKE '%ny 999%'$q$);
  PERFORM pg_temp.measure(n,'Active customers','SELECT * FROM customers WHERE is_active ORDER BY created_at DESC LIMIT 25');
  PERFORM pg_temp.measure(n,'Wallet history core','SELECT * FROM transactions WHERE wallet_id=1 AND customer_id=1 AND deleted_at IS NULL ORDER BY id DESC LIMIT 25');
  PERFORM pg_temp.measure(n,'Campaign transactions',$q$SELECT * FROM transactions WHERE (metadata->>'campaign_id')::bigint=123 AND metadata->>'source'='campaign_update' AND metadata->>'operation'='reserve_budget' AND deleted_at IS NULL ORDER BY id DESC LIMIT 1$q$);
  PERFORM pg_temp.measure(n,'Agency customer core',$q$SELECT count(*) FROM transactions WHERE (metadata->>'customer_id')::bigint=1$q$);
  PERFORM pg_temp.measure(n,'Click UID batch',$q$SELECT DISTINCT uid FROM short_link_clicks WHERE campaign_id=1 AND uid IN ('uid-1','uid-101','uid-201')$q$);
  PERFORM pg_temp.measure(n,'Scenario core','SELECT * FROM short_link_clicks WHERE scenario_id=1 ORDER BY short_link_id,id');
  PERFORM pg_temp.measure(n,'Bundle count','SELECT count(*) FROM bundles WHERE customer_id=1');
  PERFORM pg_temp.measure(n,'Bundle page','SELECT * FROM bundles WHERE customer_id=1 ORDER BY updated_at DESC,id DESC LIMIT 25');
  PERFORM pg_temp.measure(n,'Schedule page','SELECT id FROM campaigns ORDER BY scheduled_at ASC NULLS LAST,id LIMIT 25');
  CREATE INDEX ON pg_temp.bundles(customer_id,updated_at DESC,id DESC);
  CREATE INDEX ON pg_temp.campaigns(scheduled_at,id);
  CREATE INDEX ON pg_temp.transactions(((metadata->>'campaign_id')::bigint),id DESC) WHERE deleted_at IS NULL;
  CREATE INDEX ON pg_temp.transactions(((metadata->>'customer_id')::bigint));
  CREATE INDEX ON pg_temp.customers(created_at DESC) WHERE is_active;
  CREATE INDEX ON pg_temp.bundles USING gin(title gin_trgm_ops);
  ANALYZE pg_temp.bundles,pg_temp.campaigns,pg_temp.transactions,pg_temp.customers;
  PERFORM pg_temp.measure(n,'Bundle page + index','SELECT * FROM bundles WHERE customer_id=1 ORDER BY updated_at DESC,id DESC LIMIT 25');
  PERFORM pg_temp.measure(n,'Bundle count + index','SELECT count(*) FROM bundles WHERE customer_id=1');
  PERFORM pg_temp.measure(n,'Schedule page + index','SELECT id FROM campaigns ORDER BY scheduled_at ASC NULLS LAST,id LIMIT 25');
  PERFORM pg_temp.measure(n,'Campaign transactions + index',$q$SELECT * FROM transactions WHERE (metadata->>'campaign_id')::bigint=123 AND metadata->>'source'='campaign_update' AND metadata->>'operation'='reserve_budget' AND deleted_at IS NULL ORDER BY id DESC LIMIT 1$q$);
  PERFORM pg_temp.measure(n,'Agency customer core + index',$q$SELECT count(*) FROM transactions WHERE (metadata->>'customer_id')::bigint=1$q$);
  PERFORM pg_temp.measure(n,'Active customers + index','SELECT * FROM customers WHERE is_active ORDER BY created_at DESC LIMIT 25');
  PERFORM pg_temp.measure(n,'Joined bundle title + index',$q$SELECT count(*) FROM campaigns c LEFT JOIN bundles b ON b.id=c.bundle_id WHERE b.title ILIKE '%le 999%'$q$);
  DROP TABLE pg_temp.bundle_action_files,pg_temp.bundle_action_file_uids,pg_temp.bundles,pg_temp.campaigns,pg_temp.transactions,pg_temp.customers,pg_temp.short_link_clicks;
END LOOP;
END $$;
COPY (SELECT label,n,percentile_disc(0.5) WITHIN GROUP (ORDER BY ms) AS median_ms,
 percentile_disc(0.5) WITHIN GROUP (ORDER BY blocks) AS local_blocks,
 min(plan->>'Node Type') AS root_node FROM results GROUP BY label,n ORDER BY label,n) TO STDOUT WITH CSV HEADER;
