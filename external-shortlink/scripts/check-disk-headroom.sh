#!/usr/bin/env bash
# Alert and stop redirects when the PostgreSQL filesystem reaches 90% usage.
set -Eeuo pipefail

readonly DATA_PATH='/var/lib/docker'
readonly FAIL_CLOSED_PERCENT=90

used_percent="$(df -P "$DATA_PATH" | awk 'NR == 2 { gsub(/%/, "", $5); print $5 }')"
[[ "$used_percent" =~ ^[0-9]+$ ]] || {
    logger -p daemon.err -t external-shortlink-disk-guard "could not determine filesystem usage for $DATA_PATH"
    exit 1
}

if (( used_percent >= FAIL_CLOSED_PERCENT )); then
    logger -p daemon.crit -t external-shortlink-disk-guard "disk usage=${used_percent}% threshold=${FAIL_CLOSED_PERCENT}%; stopping redirects before PostgreSQL exhausts disk"
    systemctl stop external-shortlink.service
    exit 1
fi
