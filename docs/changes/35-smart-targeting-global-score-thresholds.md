# Smart targeting global score thresholds

Restricted smart targeting grades use the absolute `p33` and `p66` score thresholds from the `src_layer_all_stats` row whose three category levels are `all`. C includes scores at or below p33, B includes scores above p33 through p66, and A includes scores above p66.

When that row is missing, either threshold is null or non-finite, or p33 is greater than p66, the existing eligible-audience 33rd and 66th percentile queries provide the thresholds. Duplicate global rows produce an error. Selecting all grades continues to include unscored profiles and bypass threshold lookup.

The original percentile-only query setup is preserved in comments immediately above each configured-threshold path, with instructions for restoring it. The original percentile SQL remains active for the fallback.
