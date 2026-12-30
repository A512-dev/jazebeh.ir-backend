-- Only in a fresh disposable database migrated through 0199.
\set ON_ERROR_STOP on
CREATE SCHEMA audience_trial;
SET search_path=audience_trial,public;
SET max_parallel_maintenance_workers=0;
SET maintenance_work_mem='192MB';
CREATE UNLOGGED TABLE audience_profiles AS
SELECT i AS id, 'u'||i AS uid, 'p'||i AS phone_number,
       ARRAY[(i%1000)::int,1000+(i%10)::int] AS tags,
       'green'::text AS color, ((i*104729)%1000003)::float8/1000003 AS normalized_score
FROM generate_series(1::bigint,20000000) i;
ALTER TABLE audience_profiles ADD PRIMARY KEY(id);
CREATE INDEX trial_tags ON audience_profiles USING gin(tags);
ANALYZE audience_profiles;
