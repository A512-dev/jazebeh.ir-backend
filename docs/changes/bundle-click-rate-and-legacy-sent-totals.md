# Bundle click rate and legacy delivery totals

`ListBundles` and `GetBundle` now return `statistics.click_rate` as the sum of
campaign click counts divided by the sum of campaign delivery counts. Standard,
Smart, and Excel campaigns share this calculation. The result is a ratio, so
`0.02` means 2%; it is not an average of campaign rates and is not capped at 1.
Every response replaces a persisted `click_rate` key with the calculated value.
A zero delivery total produces an explicit JSON null, consistent with the
undefined campaign CTR for zero deliveries.

Delivery totals now accept numeric strings as well as numbers. Each campaign
prefers `aggregatedTotalSent`; when that field is missing, null, or blank, it
falls back to legacy `totalSent`. An explicit current value of zero takes
precedence over a legacy nonzero value. Neither field is summed twice.

Missing or unsupported counts still contribute zero. Campaigns with missing
delivery counts still contribute their clicks to the pooled numerator. Existing
fractional truncation and float64 decoding remain unchanged as requested. Invalid,
negative, or nonfinite numeric strings contribute zero.

Regression tests cover pooled rates across all three targeting methods, legacy
and numeric-string deliveries, zero-value precedence, missing deliveries,
zero-click/zero-delivery/empty bundles, replacement of stale rates, rates above
one, unrelated statistic preservation, JSON null serialization, and repository
failure propagation. Both Get and List use the same statistics injection helper.

Validation passed: the focused bundle regression tests with race detection,
`make ci-test-unit`, `go vet ./business_flow`, and `git diff --check`.

No database migration or configuration change is needed. The required Graphify
refresh remains blocked because the repo-local CLI is unavailable; its dependency
installation was previously blocked by the sandbox network proxy.
