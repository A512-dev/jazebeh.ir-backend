# Campaign tag performance API

Customer reports use GET /api/v1/campaigns/{uuid}/smart-targeting/tag-performance.
Admin reports use GET /api/v1/admin/campaigns/{id}/smart-targeting/tag-performance.
Use the normal bearer token for each route. The customer must own the campaign,
and admins require campaign read permission. Both routes require Smart Targeting
mode and support test and execution campaigns.

## Requests

| Parameter | Meaning |
| --- | --- |
| page | One-based page, default 1 |
| page_size | 1–100, default 20 (limit is an alias) |
| search | Case-insensitive tag title or name, up to 200 characters |
| capacity | Tag capacity strictly greater than this value |
| min_bundle_persona_fit_score | Minimum fit score, 0–100 |
| min_campaign_ctr | Minimum CTR ratio, 0–1 |
| min_campaign_atr | Minimum ATR ratio, 0–1 |
| sort_by | See supported fields below, default tag_id |
| sort_direction | asc or desc, default asc |

Supported sort fields are tag_id, tag_capacity, bundle_persona_fit_score,
selected_count, sent_count, delivered_count, click_count, campaign_ctr,
action_count, eligible_delivered_count and campaign_atr. Nulls sort last.
Use pagination.limit in the response for the page size.

## Frontend integration

The shared customer and admin campaign report table should fetch the new
campaign route using the campaign UUID or admin campaign ID. It can replace
the existing bundle tag report call and its selected_campaign_uuid and
used_in_campaign parameters. Preserve bundle tag API calls in selection and
recommendation screens.

| Report column | Response item field |
| --- | --- |
| Tag | tag_display_title |
| Capacity | tag_capacity |
| Persona fit | bundle_persona_fit_score |
| Assigned | attributed_audience_count |
| Sent | sent_count |
| Delivered | delivered_count |
| Clicks | click_count |
| CTR | campaign_ctr |
| Actions | action_count |
| Eligible deliveries | eligible_delivered_count |
| ATR | campaign_atr |

CTR is unique attributed clickers divided by delivered recipients. ATR is
eligible action recipients divided by eligible delivered recipients. Both
rates are decimal ratios. Multiply by 100 for display. Display null as an
unavailable measurement, and numeric zero as measured zero. Use ctr_updated_at
and atr_updated_at for the independent calculation timestamps.

The response includes items, pagination, effective_sort_by,
effective_sort_direction, selected_tag_ids and summary. Selection summaries
cover all saved tags, regardless of report filtering or pagination. Historical
metadata uses the saved title and capacity where available. Persona fit uses the current bundle evaluation score, falling back to the saved selection score when the current score is unavailable.

Use min_campaign_ctr and min_campaign_atr in place of bundle-level rate
filters, and campaign_ctr and campaign_atr for rate sorting. Merge the former
test and overall columns into one group per metric in both English and Persian.

## Deployment and verification

1. Apply migrations 0198 and 0199 before deploying the updated worker and API.
   The historical backfill runs inside migration 0199 using current delivery
   statuses and can take time for large bundles.
2. Verify two campaigns in one bundle that share a tag return individual
   rates and counts. Check null versus zero and test versus execution campaigns.
3. Confirm the existing bundle report still returns aggregate rates.
4. Switch the frontend report calls to the new endpoints.

CTR continues to refresh through the existing performance scheduler. ATR
refreshes when action-file processing or deletion completes. Eligible recipients
are grouped once by campaign, tag and phase, and the four ATR reports sum
those counts inside the same refresh transaction. Historical ATR
can be newer than older campaign or bundle aggregate snapshots because the
backfill uses the current delivery state. Verify scheduler health and pending
or failed CTR reports before relying on historical CTR results.
