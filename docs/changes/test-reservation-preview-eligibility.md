# Test reservation eligibility

Test finalization keeps the saved preview’s tag, score, color and contact-data
decisions. It locks and counts the selected profiles, then checks the global
denylist, Bundle exclusions, materialized audiences, active reservations and
committed Execution calculations. A conflict rejects the entire new
reservation before the budget freeze. The customer can then request a fresh
preview. The original eligibility SQL and its call remain commented out in the
repository. A profile can lose its tag, change color or score, or lose its
phone number before finalization. Delivery skips missing phone numbers.

Retries currently compare reservation counts only. Approval and dispatch
check audience IDs but can accept rows with a mismatched Bundle ID.

The tag performance integration fixture now uses the worker’s current
calculation version so the test exercises recomputation and the tag-table read.
