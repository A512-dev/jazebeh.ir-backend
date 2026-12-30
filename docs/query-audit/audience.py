"""Run from the repo root after audience.sql in the same disposable database."""
from pathlib import Path
import subprocess
import sys

source = Path('repository/smart_targeting_audience_repository.go').read_text()


def cte(name):
    return source.split('const smartTargeting'+name+' = `')[1].split('`')[0]


def population(name, tag):
    query = cte(name+'BaseCTE')
    args = [f'ARRAY[{tag}]', 'true', 'ARRAY[]', 1, 1, 0, 0, 1, 0, 0, 1, 0, 0, 1]
    assert query.count('?') == len(args)
    for value in args:
        query = query.replace('?', str(value), 1)
    return query


sql = ["""
SET search_path=audience_trial,public;
SET jit=off;
SET max_parallel_workers_per_gather=0;
SET work_mem='16MB';
SET statement_timeout='120s';
CREATE TEMP TABLE campaign_targeting_execution_calculations
(id bigint PRIMARY KEY, bundle_id int, campaign_id int, status text, started_at timestamptz, created_at timestamptz);
CREATE INDEX ON campaign_targeting_execution_calculations(started_at,created_at,id) WHERE status='pending';
CREATE INDEX ON campaign_targeting_execution_calculations(bundle_id,campaign_id,id) WHERE status='committed';
INSERT INTO campaign_targeting_execution_calculations
SELECT i,1,i,CASE WHEN i=1 THEN 'committed' WHEN i>99000 THEN 'pending' ELSE 'ready' END,NULL,now()
FROM generate_series(1,100000)i;
CREATE TEMP TABLE campaign_targeting_execution_calculation_members
(LIKE public.campaign_targeting_execution_calculation_members INCLUDING INDEXES);
INSERT INTO campaign_targeting_execution_calculation_members
SELECT i,1,10*i,1000,i-1,0.5 FROM generate_series(1,100000)i;
ANALYZE pg_temp.campaign_targeting_execution_calculations,pg_temp.campaign_targeting_execution_calculation_members;
CREATE TEMP TABLE timings(label text,run int,ms numeric,rows bigint,temp_blocks bigint);
CREATE FUNCTION pg_temp.trial(label text, query text) RETURNS void LANGUAGE plpgsql AS $$
DECLARE p jsonb;
BEGIN
 FOR i IN 0..3 LOOP
 EXECUTE 'EXPLAIN (ANALYZE,BUFFERS,TIMING OFF,FORMAT JSON) '||query INTO p;
 IF i>0 THEN INSERT INTO timings VALUES(label,i,(p->0->>'Execution Time')::numeric,
 (p->0->'Plan'->>'Actual Rows')::numeric::bigint,(p->0->'Plan'->>'Temp Written Blocks')::numeric::bigint); END IF;
 END LOOP;
END $$;
"""]


def trial(label, query):
    sql.append("SELECT pg_temp.trial('%s', $query$%s$query$);" % (label, query))


if '--worker' in sys.argv:
    sql.append('ALTER TABLE pg_temp.campaign_targeting_execution_calculations ADD requested_audience_count bigint DEFAULT 100000;')

slim = population('EligiblePopulation', 1000)
wide = population('SelectableAudience', 1000)
count = """ SELECT (SELECT count(*) FROM tagged_population) raw,
(SELECT count(*) FROM candidate_population) eligible"""
rank = ' FROM candidate_population ORDER BY normalized_score DESC NULLS LAST,id ASC LIMIT 100000'
if '--worker' in sys.argv:
    trial('Count committed members', """SELECT c.campaign_id,c.id,count(m.id)
    FROM campaign_targeting_execution_calculations c
    JOIN campaign_targeting_execution_calculation_members m ON c.id=m.calculation_id
    WHERE c.bundle_id=1 AND c.status='committed' GROUP BY c.campaign_id,c.id""")
    trial('Read member count from header', """SELECT campaign_id,id,requested_audience_count
    FROM campaign_targeting_execution_calculations WHERE bundle_id=1 AND status='committed'""")
    current = wide+' SELECT id,uid,phone_number,tags,normalized_score'+rank
    worker = wide+' SELECT id,tags,normalized_score'+rank
    trial('Rank wide control',current)
    trial('Rank worker fields only',worker)
    sql.append(f"""CREATE TEMP TABLE original AS SELECT row_number() OVER () AS pos,id,tags,normalized_score FROM ({current}) q;
    CREATE TEMP TABLE proposed AS SELECT row_number() OVER () AS pos,q.* FROM ({worker}) q;
    DO $$ BEGIN IF (SELECT count(*) FROM original)<>100000 OR EXISTS(
    (SELECT * FROM original EXCEPT ALL SELECT * FROM proposed) UNION ALL
    (SELECT * FROM proposed EXCEPT ALL SELECT * FROM original)) THEN RAISE EXCEPTION 'ranking mismatch'; END IF; END $$;""")
    sql.append("""COPY (SELECT label,percentile_disc(0.5) WITHIN GROUP (ORDER BY ms) AS median_ms,
    max(rows) AS result_rows,max(temp_blocks) AS peak_temp_blocks FROM timings GROUP BY label ORDER BY label) TO STDOUT WITH CSV HEADER;""")
    subprocess.run(['psql','-Xq','-v','ON_ERROR_STOP=1'],input='\n'.join(sql),text=True,check=True)
    sys.exit()

trial('Queue claim four' ,"""WITH claimable AS (SELECT id FROM campaign_targeting_execution_calculations
WHERE status='pending' AND (started_at IS NULL OR started_at<now()-interval '5 minutes')
ORDER BY created_at,id FOR UPDATE SKIP LOCKED LIMIT 4)
UPDATE pg_temp.campaign_targeting_execution_calculations c SET started_at=now()
FROM claimable WHERE c.id=claimable.id RETURNING c.*""")
trial('Lock committed members', 'SELECT * FROM campaign_targeting_execution_calculation_members WHERE calculation_id=1 ORDER BY selection_order FOR UPDATE')
for tag in [7,1000]:
    query = population('EligiblePopulation',tag)+count
    sql.append(query+';')
    trial('Capacity tag '+str(tag),query)
trial('Class A percentile capacity',slim+cte('PercentileBoundsCTE')+cte('ClassifiedCTE')+
      " SELECT (SELECT count(*) FROM tagged_population),count(*) FILTER(WHERE score_class='A') FROM classified")
trial('Class A configured capacity',slim+", bounds AS (SELECT 0.33 AS p33,0.66 AS p66)"+cte('ClassifiedCTE')+
      " SELECT (SELECT count(*) FROM tagged_population),count(*) FILTER(WHERE score_class='A') FROM classified")
current=wide+' SELECT id,uid,phone_number,tags,normalized_score'+rank
trial('Rank wide',current)
narrow=slim+', winners AS MATERIALIZED (SELECT id,normalized_score'+rank+""")
SELECT w.id,a.uid,a.phone_number,a.tags,w.normalized_score FROM winners w
JOIN audience_profiles a ON a.id=w.id ORDER BY w.normalized_score DESC NULLS LAST,w.id"""
trial('Rank narrow then join',narrow)
sql.append(f"""CREATE TEMP TABLE original AS SELECT row_number() OVER () AS pos,q.* FROM ({current}) q;
CREATE TEMP TABLE proposed AS SELECT row_number() OVER () AS pos,q.* FROM ({narrow}) q;
DO $$ BEGIN IF (SELECT count(*) FROM original)<>100000 OR EXISTS(
(SELECT * FROM original EXCEPT ALL SELECT * FROM proposed) UNION ALL
(SELECT * FROM proposed EXCEPT ALL SELECT * FROM original)) THEN RAISE EXCEPTION 'ranking mismatch'; END IF; END $$;
COPY (SELECT label,percentile_disc(0.5) WITHIN GROUP (ORDER BY ms) AS median_ms,
max(rows) AS result_rows,max(temp_blocks) AS peak_temp_blocks FROM timings GROUP BY label ORDER BY label) TO STDOUT WITH CSV HEADER;""")
subprocess.run(['psql','-Xq','-v','ON_ERROR_STOP=1'],input='\n'.join(sql),text=True,check=True)
