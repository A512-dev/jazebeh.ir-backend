# 0206 Campaign tag performance API

The customer and admin campaign tag performance endpoints return saved Smart
Targeting tags with campaign-specific CTR and ATR. Report metadata uses saved
selection snapshots where available. Nullable measurements distinguish
unavailable results from measured zero.

The action refresh publishes campaign-tag ATR for Smart Targeting campaigns.
The existing CTR scheduler provides campaign-tag CTR for test and execution
campaigns. CTR and ATR have independent refresh times.

The composition root constructs the campaign tag performance repository and
injects its interface into the Smart Targeting flow constructor.

Customer reports can call
`GET /api/v1/campaigns/{uuid}/smart-targeting/tag-performance`. Admin reports
can call `GET /api/v1/admin/campaigns/{id}/smart-targeting/tag-performance`.
Use `campaign_ctr`, `click_count`, `delivered_count`, `campaign_atr`,
`action_count`, and `eligible_delivered_count` for the campaign metrics.
Rates are ratios and timestamps indicate when each metric was calculated.
Pagination uses the existing `limit` field in the response. The endpoint
accepts `page_size` or its `limit` alias, search, capacity, persona fit,
campaign CTR and ATR filters, and allowlisted sort fields.
