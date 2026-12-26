# 0192 Bundle action summaries and whole-bundle ATR

Bundle list and detail responses expose `statistics.action_summary`. The standalone `GET /api/v1/bundles/{id}/action-summary` endpoint returns the same metric fields directly under its response data.

## Response fields and frontend calculation

The summary includes:

- `bundle_id` and `has_active_action_files`.
- `action_count`: the existing eligible action count from the stored, tag-attributed action summary.
- `eligible_delivered_count` and `bundle_avg_atr`: the original tag-attributed denominator and rate.
- `bundle_delivered_audience_count`: the sum of published campaign delivery statistics across all targeting methods in the bundle, including smart, standard, and Excel targeting.
- `updated_at`: the stored action summary timestamp; it does not represent the update time of every campaign delivery statistic.

The frontend displays whole-bundle ATR using:

```text
action_count / bundle_delivered_audience_count × 100
```

Display no rate when the denominator is zero or required fields are unavailable. Do not use `bundle_avg_atr` for the whole-bundle display: it retains its original scope. Tag and campaign metric calculations are unchanged.

For bundle list and detail, a missing stored summary produces zero action counts, false for active files, and null ATR and summary update time. The delivery count is calculated independently and can be nonzero even without an action summary. The standalone action-summary endpoint retains its existing timestamp behavior for a missing summary.

## Delivery totals, refresh behavior, and query cost

The delivery count reuses campaign `aggregatedTotalSent`, falling back to legacy `totalSent` when the current field is missing, null, or blank. An explicit zero takes precedence over the fallback. Campaign statistics are updated through the existing delivery schedulers and publication flow.

This is a sum of per-campaign statistics. It does not deduplicate audience UIDs across campaigns. Smart and standard selection use bundle-level audience reservation; Excel targeting bypasses that selection constraint, so repeated sends can be counted more than once. Publication timing, legacy values, and platform-specific aggregation affect the total.

Action counts continue to refresh only when an action file finishes processing or deletion. Consequently, the action numerator and campaign delivery denominator can reflect different update times. The action-file eligibility rules, tag reports, campaign metrics, and original stored ATR calculation are unchanged.

Bundle list and detail reuse their existing campaign read, adding only one batched action-summary lookup per non-empty page. An empty page skips summary enrichment. The standalone action-summary endpoint reads campaign statistics in one query for its bundle. No delivery-history scan, per-bundle query loop, schema change, or data migration is required. All three reads retain customer ownership checks.

## Validation

Focused tests cover list/detail enrichment, missing summaries, empty pages, repository errors, access checks, and stored-statistic fallback behavior.

The opt-in PostgreSQL test `TestBundleMixedTargetingATRIntegration` uses temporary tables and real campaign/action repositories to exercise bundle list, detail, and action-summary business flows. Its fixture contains:

| Value | Count |
| --- | ---: |
| Smart campaign delivered | 100 |
| Standard campaign delivered | 900 |
| Stored action count | 10 |
| Whole-bundle delivery count | 1,000 |
| Frontend whole-bundle ATR | 1% |
| Original tag-attributed `bundle_avg_atr` | 10% |

Campaigns belonging to another bundle or customer are excluded. The fixture seeds published campaign statistics and the action summary; it does not execute delivery or action-file schedulers. Temporary tables and the transaction are rolled back, leaving development data untouched.

Run against a disposable PostgreSQL instance:

```bash
YAMATA_ACTION_TEST_POSTGRES_DSN='<disposable PostgreSQL DSN>' \
  go test ./business_flow -run '^TestBundleMixedTargetingATRIntegration$' -v
```
