# Campaign monitor platform query

The delivery-rate and click-integrity monitors now read the platform from the processed campaign snapshot. The campaigns table has no platform column. Platform values are normalized, and missing or blank legacy values default to SMS, consistent with existing campaign handling. Unsupported platforms remain excluded.

The monitors examine one lookback day per run; failed or deferred historical windows are not automatically replayed and require manual follow-up.
