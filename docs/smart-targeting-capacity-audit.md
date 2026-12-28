# Verify exact capacity for calculation 6862

Run [the read-only SQL](smart-targeting-capacity-audit.sql) on a database containing campaign 7272. The first result identifies the generation and the saved tag IDs. The second recomputes the bundle deduction. The third scans the selected-tag union and accounts for every raw profile once. It is tailored to the saved A/B grade selection. A duplicate global threshold configuration or a missing allocation amount warrants investigation before interpreting totals.

Compare the third result’s raw and eligible_ab to the completed API response. Subtract the second result’s deduction from eligible_ab and clamp at zero to check usable capacity. These queries share an audit-time snapshot. A historical replay requires the worker-time data and deployed counting rules.

For A/B, both the capacity worker and Test sampling compare the stored profile score directly to p33 with a strict greater-than test. The third result includes the score range of surviving candidates and how many scored candidates fall in [0, 1]. Compare those values with the reported threshold source and bounds.
