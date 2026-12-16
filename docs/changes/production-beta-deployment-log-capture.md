# Production beta deployment log capture

`scripts/deploy-production-beta.sh` now captures filtered logs from
`yamata-campaign-scheduler-beta` and `yamata-app-beta` before stopping the
existing containers for deployment. If capture fails, the deployment stops
before taking either container down. Both containers must exist for this
capture to succeed. The capture uses the existing container-specific `awk` filters and writes through `tee`, so matching entries remain visible on the
terminal.

The capture retains the status-job retry deadline, missing active-tag stats, and
click-rate scan messages when they match the main filter.

When no entries pass a container's filter, its log file records that explicit
outcome rather than remaining empty. This distinguishes a quiet, healthy
container from an absent capture while retaining the existing safety filters.

Each run creates a unique directory under
`deployment-history/container-logs/`. Log and metadata filenames begin with a
human-readable local timestamp such as `2026-12-07_12-34-56+0330`. The metadata
records the capture time and each container's ID, image, start time, state,
health, and log filename; it does not include container environment variables.
The existing Git ignore covers `deployment-history/`, and the script's `umask`
restricts created files to the deployment user.

Run `scripts/capture-production-beta-container-logs.sh` directly to take an
additional snapshot. Set `YAMATA_DEPLOYMENT_LOG_ROOT` to override the default
output directory.

Validation: all 30 script-hardening tests pass. Focused fake-Docker tests cover
exact filtering, metadata, timestamped filenames, unique repeated captures,
non-empty quiet captures, failure propagation, and the pre-deployment call
order. Bash syntax and Git whitespace checks also pass.
