# Smart Targeting minimum metric filters

Added optional minimum filters to the bundle Smart Targeting tag-list endpoint:

- `min_bundle_persona_fit_score` (0–100)
- `min_test_phase_avg_ctr` (0–1 ratio)
- `min_overall_avg_ctr` (0–1 ratio)

Thresholds are inclusive. Filters run in the repository query before the total
count and pagination, so response totals describe the filtered result. CTR
filters exclude rows whose CTR is unavailable. A persona-fit minimum requires a
current bundle evaluation, matching the existing persona-fit sort behavior.

Clients using automatic selection should include the displayed table's `capacity`, minimum metric values, `used_in_campaign`, search and sort parameters in the POST body. Omitted thresholds leave the corresponding metric unrestricted.
