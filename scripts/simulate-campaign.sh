#!/usr/bin/env bash
# Run from any directory. Only the simulator build includes the fixture writer.
set -euo pipefail
cd "$(dirname "$0")/.."
exec go run -tags campaign_demo ./scripts/simulate-campaign "$@"
