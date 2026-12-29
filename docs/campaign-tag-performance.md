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
refreshes when action-file processing or deletion completes. Historical ATR
can be newer than older campaign or bundle aggregate snapshots because the
backfill uses the current delivery state. Verify scheduler health and pending
or failed CTR reports before relying on historical CTR results.

## Local demo data

Use an active customer in a local `_development` database initialized by
`scripts/setup-development.sh` with migrations through 0199. Both the seed
and simulator check the development migration tracker and require explicit
development mock mode. The seed uses psql 15 or newer.
Run from the repository root with your usual PostgreSQL connection options.
Replace 6 with the customer who will view the report.

```bash
APP_ENV=development EXTERNAL_SERVICES_MODE=mock \
  psql -X -h 127.0.0.1 -U yamata_development -d yamata_development \
  -v customer_id=6 -f scripts/seed-campaign-tag-demo.sql
```

The script creates a separate **Demo | Trail Store** bundle per customer in
one transaction. It prints the bundle ID, campaign IDs and UUIDs. Running it
again lists the same campaigns and preserves any edits to the demo. Use the
UUID in the customer route or the numeric ID in the admin route.

| Campaign | Sent | Delivered | Clicks | Actions | Hiking CTR | Hiking ATR |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Trail essentials | 75 | 60 | 6 | 3 | 20% | 10% |
| Weekend offer | 75 | 65 | 11 | 4 | 12% | 4% |
| Final reminder | 75 | 65 | 10 | 5 | 5% | 0% |

Camping gets its persona fit of 84 from the completed bundle evaluation.
Running has measured zero rates in the test campaign. Cycling is selected
without recipients and has null rates. Synthetic audience profiles have
non-dialable identifiers and are blocked from future selection. The processed
action file is represented by database metadata and UID rows only. There is
no downloadable workbook.

## Simulate a saved campaign

Save at least one tag on a Smart Targeting test or execution campaign. A draft
is enough. From the repository root, replace 25 with its numeric ID or UUID.
Use a dedicated development shell. Set both variables in that shell before
running the simulator. The preview checks the environment and shows the
source, bundle, platform, tag count and send count without writing.

```bash
export APP_ENV=development EXTERNAL_SERVICES_MODE=mock
./scripts/simulate-campaign.sh --development-env --campaign 25 --dry-run
```

Choose one of the following commands. **Every run without `--dry-run` creates
a new executed copy in the same bundle.** The first uses varied rates per tag.
The second generates 900 deliveries, 108 unique clickers and 27 actions.

```bash
./scripts/simulate-campaign.sh --development-env --campaign 25

./scripts/simulate-campaign.sh --development-env --campaign 25 \
  --sends 1000 --delivery 90 --ctr 12 --atr 3
```

The command prints the copy's ID and report URL. Open the **Demo** campaign
in the bundle or use the printed customer API path with your usual token.
The original campaign, its selection and its delivery records stay intact.
The copy counts toward bundle totals. The normal bundle refresh recalculates
ATR for all campaigns, which can change previously unavailable or stale rates.

| Flag | Meaning | Default |
| --- | --- | --- |
| `--sends` | Total sends across all tags, 1 to 1,000,000 | Saved audience size, then test sample size per tag, then 100 per tag |
| `--delivery` | Percent of sends delivered | 83–97% per tag |
| `--ctr` | Percent of delivered recipients who click | 5–20% per tag |
| `--atr` | Percent of delivered recipients who act | 1–5% per tag |

Set any combination of rates from 0 to 100. Sends are split evenly in saved
tag order. Counts round to whole people across the campaign, so small tags
can differ from the requested rates. A tag without deliveries has null rates.
The campaign list's separate click rate uses sends as its denominator.

The script requires Go and a local PostgreSQL database ending in
`_development` with the `yamata_development_migrations` tracker created by
`scripts/setup-development.sh`. Use a Unix socket or loopback address.
Missing environment settings, live mode, staging and `_test` databases
are refused even for previews.
`--development-env` explicitly loads the database settings from
`.env.development`. Omit it to use PostgreSQL connection variables including
`PGHOST`, `PGDATABASE`, `PGPORT` and `PGUSER`.

The simulator writes blocked synthetic recipients, completed delivery jobs,
clicks and processed action metadata in one transaction. It creates no real
messages, provider requests, payments or downloadable workbook. No running
API or worker is needed. Use a small send count for quick tests, especially
when the bundle already contains many recipients.
