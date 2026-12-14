# Admin campaign details and reports

The admin campaign modal can use the following endpoints with an active admin
account holding `campaign:read`. IDs in these paths are numeric campaign IDs.
The existing customer endpoints still require customer authentication and keep
their ownership checks; an admin token should use the admin paths instead.

| Method and path under `/api/v1` | Response |
| --- | --- |
| `GET /admin/campaigns/{id}` | Admin campaign detail, including targeting, channel, pricing, statistics, review summary and customer/agency names |
| `GET /admin/campaigns/{id}/bundle` | Same envelope and `data.item` as `GET /bundles/{bundle_id}` |
| `GET /admin/campaigns/{id}/action-metrics` | Same `data` as the customer action-metrics endpoint |
| `GET /admin/campaigns/{id}/smart-targeting/tags` | Same `data`, filters and pagination as the customer bundle tags endpoint |
| `GET /admin/campaigns/{id}/export` | XLSX attachment with `Content-Disposition` filename |
| `GET /admin/campaigns/{id}/click-report` | CSV attachment with `Content-Disposition` filename |
| `GET /admin/campaigns/{id}/review` | Existing review details (`campaign:read`) |
| `GET /admin/media/{media_uuid}/preview` | Existing attachment preview (`media:read`) |

The tags endpoint accepts `selected_campaign_uuid`, `used_in_campaign`, `page`,
`page_size`, `search`, `capacity`, `sort_by`, and `sort_direction`. If supplied,
`selected_campaign_uuid` must match the campaign in the path. A campaign without
a bundle returns 404 from the bundle and tags endpoints. Missing report files
retain the corresponding customer endpoint's behavior.

For example, action metrics return the normal API envelope:

```json
{"success":true,"message":"Campaign action metrics retrieved","data":{"campaign_id":42,"action_count":10,"eligible_delivered_count":100,"campaign_atr":0.1}}
```

The detail response retains `statistics.aggregatedTotalRecords` and
`statistics.aggregatedTotalSent` when available. `total_sent` is the aggregate
record count and `total_delivered` is `aggregatedTotalSent`; either is omitted
when unavailable or invalid. Delivered cost may be calculated as budget times
`aggregatedTotalSent / aggregatedTotalRecords` when both counts exist and the
denominator is nonzero. The repository excludes the potentially large
`statistics.trackingResults` array from campaign reads.

The rejected-send fix and restart flow remains customer-only; this change adds
no admin mutation for it. Actual production access depends on deployed roles and
should be verified with an admin token and a customer-owned campaign.

The admin handler receives a narrow campaign read context from the business flow;
domain models remain behind the flow boundary.
The admin handler exposes the resource adapter through its interface, keeping route registration declarative and avoiding runtime type assertions.
