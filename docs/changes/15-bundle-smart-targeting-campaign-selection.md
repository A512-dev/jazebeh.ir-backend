# 15 Bundle smart-targeting campaign selection

The bundle-scoped smart-targeting tag endpoint
(`GET /api/v1/bundles/{id}/smart-targeting/tags`) now accepts campaign context
so clients can show selection state, filter to saved tags, and read scheduler
attribution counts without switching to the campaign-scoped endpoint.

## Behavior

- `selected_campaign_uuid` supplies campaign context. The campaign must be
  owned by the requesting customer and must belong to the requested bundle.
- `used_in_campaign=true` returns only tags saved in that campaign selection.
  Supplying `used_in_campaign=true` without `selected_campaign_uuid` is
  rejected with `MISSING_SELECTED_CAMPAIGN_UUID` before any selection query
  runs. A non-boolean value is rejected with `INVALID_USED_IN_CAMPAIGN`.
- A campaign that belongs to a different bundle is rejected with
  `CAMPAIGN_BUNDLE_MISMATCH` (HTTP 400).
- Tag rows gain `used_in_campaign` and `attributed_audience_count`. Selection
  state still comes from `campaign_selected_tags`; attribution counts come from
  `campaign_audience_tag_attributions` for the same campaign, bundle, and tag
  across Test and Execution records. A selected tag may therefore have a zero
  attribution count.
- Without campaign context the endpoint keeps its previous behavior: no
  selection state, an empty selection summary, zero attribution counts, and
  unchanged bundle sorting defaults.

## Work log

1. Read model, DTO, error sentinels, repository query support, and call sites.
2. Business flow: early `MISSING_SELECTED_CAMPAIGN_UUID` rejection, campaign
   ownership and bundle membership checks before any tag or selection query,
   `used_in_campaign` forwarding to the repository filter, a shared
   selection-response helper for both tag routes, and preserved bundle sorting
   defaults. Added flow tests for required context, trimming, cross-customer
   and cross-bundle rejection, selection summary population, the no-context
   path, and campaign-route execution ordering.
3. HTTP handler: parse and validate `used_in_campaign` (`INVALID_USED_IN_CAMPAIGN`
   for non-boolean values), forward `selected_campaign_uuid`, map
   `ErrSelectedCampaignUUIDRequired` to `MISSING_SELECTED_CAMPAIGN_UUID` and
   `ErrCampaignBundleMismatch` to `CAMPAIGN_BUNDLE_MISMATCH` (both HTTP 400),
   and document the new query parameters in the Swagger annotations. Added
   handler tests for query forwarding, defaults, rejected input, flow error
   mapping, and missing authentication.
4. Repository SQL shape: dry-run tests pin the campaign-scoped projection
   (`selected`, `used_in_campaign`, `attributed_audience_count`), the
   pre-pagination `EXISTS` filter and its bind order for both the count query
   and the paginated page query, the no-filter path, and the absence of a
   phase predicate on the attribution count.
