#!/usr/bin/env bash

# Save filtered post-deployment logs and non-secret metadata for both beta backends.

set -Eeuo pipefail
set +x
umask 077

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="$(dirname "$SCRIPT_DIR")"
LOG_ROOT="${YAMATA_DEPLOYMENT_LOG_ROOT:-$PROJECT_ROOT/deployment-history/container-logs}"
readonly SCRIPT_DIR PROJECT_ROOT LOG_ROOT

log() {
	printf '[deployment-logs] %s\n' "$*"
}

die() {
	printf '[deployment-logs] ERROR: %s\n' "$*" >&2
	exit 1
}

if docker info >/dev/null 2>&1; then
	DOCKER=(docker)
elif command -v sudo >/dev/null 2>&1 && sudo -n docker info >/dev/null 2>&1; then
	DOCKER=(sudo docker)
else
	die "Docker is unavailable or requires an interactive sudo login"
fi
readonly DOCKER

TIMESTAMP="$(date '+%Y-%m-%d_%H-%M-%S%z')"
CAPTURED_AT="$(date '+%Y-%m-%dT%H:%M:%S%z')"
mkdir -p "$LOG_ROOT"
DEPLOYMENT_DIR="$(mktemp -d "$LOG_ROOT/${TIMESTAMP}_XXXXXX")"
METADATA_FILE="$DEPLOYMENT_DIR/${TIMESTAMP}_deployment.txt"
readonly TIMESTAMP CAPTURED_AT DEPLOYMENT_DIR METADATA_FILE

{
	printf 'captured_at=%s\n' "$CAPTURED_AT"
	printf 'project_root=%s\n' "$PROJECT_ROOT"
} >"$METADATA_FILE"

capture_container_logs() {
	local container="$1"
	local log_file="$DEPLOYMENT_DIR/${TIMESTAMP}_${container}.log"
	local details container_id image started_at state health

	details="$("${DOCKER[@]}" inspect -f \
		'{{.Id}}|{{.Config.Image}}|{{.State.StartedAt}}|{{.State.Status}}|{{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}}' \
		"$container")"
	IFS='|' read -r container_id image started_at state health <<<"$details"
	{
		printf '\ncontainer=%s\n' "$container"
		printf 'id=%s\n' "$container_id"
		printf 'image=%s\n' "$image"
		printf 'started_at=%s\n' "$started_at"
		printf 'state=%s\n' "$state"
		printf 'health=%s\n' "$health"
		printf 'log_file=%s\n' "$(basename "$log_file")"
	} >>"$METADATA_FILE"

	log "Capturing $container in $log_file"
	case "$container" in
	yamata-campaign-scheduler-beta)
		"${DOCKER[@]}" logs "$container" 2>&1 |
			awk 'tolower($0) ~ /(error|warn|fail|context)/ &&
			     index($0, "003cunavailable") == 0 &&
			     index($0, "context deadline exceeded; persist failed status-job retry state: context deadline exceeded") == 0 {
			       print
			       fflush()
			     }' | tee "$log_file"
		;;
	yamata-app-beta)
		"${DOCKER[@]}" logs "$container" 2>&1 |
			awk 'tolower($0) ~ /(error|warn|fail|context)/ &&
			     index($0, "003cunavailable") == 0 &&
			     index($0, "no src_layer_all_stats row matches active tag") == 0 &&
			     index($0, "at least one tag must be selected for Smart Targeting") == 0 &&
			     index($0, "PayamSMS response for campaign test send") == 0 &&
			     index($0, "Candoo response for campaign test send") == 0 &&
			     index($0, "click rate scheduler: scanned 5000 id positions through") == 0 {
			       print
			       fflush()
			     }' | tee "$log_file"
		;;
	*)
		die "Unsupported container: $container"
		;;
	esac

	# A healthy deployment can have no messages that pass the intentionally
	# narrow safety filter above. Record that fact instead of leaving a
	# misleading zero-byte capture file behind.
	if [[ ! -s "$log_file" ]]; then
		printf '[deployment-logs] No container log entries matched the capture filter.\n' |
			tee -a "$log_file"
	fi
}

capture_container_logs yamata-campaign-scheduler-beta
capture_container_logs yamata-app-beta
log "Saved deployment logs and metadata in $DEPLOYMENT_DIR"
