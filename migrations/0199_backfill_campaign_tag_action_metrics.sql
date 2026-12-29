-- Populate historical campaign-tag ATR using current delivery eligibility.
-- Match the existing action refresh lock and eligibility rules.
BEGIN;

DO $backfill$
DECLARE
    target_bundle integer;
BEGIN
    FOR target_bundle IN
        SELECT DISTINCT bundle_id FROM bundle_action_files
        WHERE status = 'processed'
        ORDER BY bundle_id
    LOOP
        PERFORM id FROM bundles WHERE id = target_bundle FOR UPDATE;

        DELETE FROM campaign_tag_action_metrics WHERE bundle_id = target_bundle;

        WITH active_actions AS (
 SELECT DISTINCT uid FROM bundle_action_file_uids u JOIN bundle_action_files f ON f.id=u.bundle_action_file_id WHERE f.bundle_id=target_bundle AND f.status='processed'
), eligible AS (
 SELECT DISTINCT c.id campaign_id, a.id audience_id, a.uid, attr.assigned_tag_id tag_id, c.phase
 FROM bundle_audience_selection_members m
 JOIN bundle_audience_selections s ON s.id=m.selection_id AND s.bundle_id=m.bundle_id
 JOIN campaigns c ON c.id=s.campaign_id AND c.bundle_id=m.bundle_id
 JOIN audience_profiles a ON a.id=m.audience_id
 JOIN campaign_audience_tag_attributions attr ON attr.campaign_id=c.id AND attr.bundle_id=m.bundle_id AND attr.audience_id=a.id
 WHERE m.bundle_id=target_bundle
 AND LOWER(BTRIM(COALESCE(c.spec->>'audience_targeting_method', ''))) = 'smart_targeting'
 AND EXISTS (
   SELECT 1 FROM processed_campaigns p JOIN sent_sms x ON x.processed_campaign_id=p.id JOIN sms_status_results st ON st.processed_campaign_id=x.processed_campaign_id AND st.tracking_id=x.tracking_id WHERE p.is_current AND p.campaign_id=c.id AND p.bundle_audience_selection_id=s.id AND x.phone_number=a.phone_number AND st.total_parts>0 AND st.total_parts=st.total_delivered_parts
   UNION ALL SELECT 1 FROM processed_campaigns p JOIN sent_bale_messages x ON x.processed_campaign_id=p.id JOIN bale_status_results st ON st.processed_campaign_id=x.processed_campaign_id AND st.tracking_id=x.tracking_id WHERE p.is_current AND p.campaign_id=c.id AND p.bundle_audience_selection_id=s.id AND x.phone_number=a.phone_number AND st.total_parts>0 AND st.total_parts=st.total_delivered_parts
   UNION ALL SELECT 1 FROM processed_campaigns p JOIN sent_rubika_messages x ON x.processed_campaign_id=p.id JOIN rubika_status_results st ON st.processed_campaign_id=x.processed_campaign_id AND st.tracking_id=x.tracking_id WHERE p.is_current AND p.campaign_id=c.id AND p.bundle_audience_selection_id=s.id AND x.phone_number=a.phone_number AND st.total_parts>0 AND st.total_parts=st.total_delivered_parts
   UNION ALL SELECT 1 FROM processed_campaigns p JOIN sent_splus_messages x ON x.processed_campaign_id=p.id JOIN splus_status_results st ON st.processed_campaign_id=x.processed_campaign_id AND st.tracking_id=x.tracking_id WHERE p.is_current AND p.campaign_id=c.id AND p.bundle_audience_selection_id=s.id AND x.phone_number=a.phone_number AND st.total_parts>0 AND st.total_parts=st.total_delivered_parts
 )
), marked AS (SELECT e.*, EXISTS(SELECT 1 FROM active_actions ac WHERE ac.uid=e.uid) action FROM eligible e)
        INSERT INTO campaign_tag_action_metrics (
            bundle_id, campaign_id, tag_id, action_count,
            eligible_delivered_count, updated_at
        )
        SELECT target_bundle, campaign_id, tag_id,
               COUNT(*) FILTER (WHERE action), COUNT(*), CURRENT_TIMESTAMP
        FROM marked
        GROUP BY campaign_id, tag_id;
    END LOOP;
END;
$backfill$;

COMMIT;
