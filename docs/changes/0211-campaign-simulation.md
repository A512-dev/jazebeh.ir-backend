# 0211 Simulate an existing Smart Targeting campaign

Added a [local simulator](../campaign-tag-performance.md#simulate-a-saved-campaign)
for campaigns with saved tags. Each run creates a separate executed copy in
the original bundle. It preserves tag order and persona fit snapshots, simulates
sends, delivery results, clicks and actions, and refreshes the campaign and
bundle reports. The writer is compiled only with the `campaign_demo` build tag.
The simulator and synthetic seed require `APP_ENV=development` and
`EXTERNAL_SERVICES_MODE=mock` in the process environment. Both check for
a local `_development` database with the development migration tracker.
The simulator checks these conditions on previews too.

Run `go test -tags campaign_demo ./scripts/simulate-campaign ./repository -run 'TestPercentage|TestDevelopmentDB|TestCampaignSimulation'`.
For the database test, set `YAMATA_SIMULATION_TEST_POSTGRES_DSN` to an isolated
local development database with the development migration tracker and the
campaign tag demo seed applied. Run it in development mock mode.
It verifies the source campaign stays unchanged and checks persona fit, rates,
measured zeros and unavailable rates through the report repository. Each
case rolls back its changes.
