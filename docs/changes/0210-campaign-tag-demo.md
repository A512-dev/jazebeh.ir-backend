# 0210 Campaign tag report demo

Added a [repeatable development seed](../campaign-tag-performance.md#local-demo-data)
for one Smart Targeting test and two execution campaigns. It creates a separate
bundle, tag evaluation, saved selections, blocked synthetic audiences, delivery
records, clicks, action UIDs and both campaign and bundle summaries.

The seed now requires development mock mode and a local `_development`
database with the development migration tracker.

Verified the seed twice on a freshly migrated PostgreSQL instance and checked
the action rates after rerunning migration 0199. The sample contains 225 sends,
190 deliveries, 27 clicks and 12 actions.
