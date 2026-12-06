#!/usr/bin/env bash
# Populate MIGRATION_FILES with every numbered up migration in canonical order.
load_migration_manifest() {
	local root="$1" line name path seen=$'\n'
	[[ -f "$root/migrations/run_all_up.sql" ]] || {
		printf 'Missing migration manifest: %s\n' "$root/migrations/run_all_up.sql" >&2
		return 1
	}
	MIGRATION_FILES=()
	while IFS= read -r line || [[ -n "$line" ]]; do
		[[ "$line" =~ ^[[:space:]]*\\(i|ir)([[:space:]]|$) ]] || continue
		if [[ ! "$line" =~ ^[[:space:]]*\\i[[:space:]]+migrations/([0-9]{4}_[A-Za-z0-9_]+\.sql)[[:space:]]*$ ]]; then
			printf 'Invalid migration include in manifest: %s\n' "$line" >&2
			return 1
		fi
		name="${BASH_REMATCH[1]}"
		[[ "$name" != *_down.sql && -f "$root/migrations/$name" ]] || {
			printf 'Invalid or missing migration: %s\n' "$name" >&2
			return 1
		}
		[[ "$seen" != *$'\n'"$name"$'\n'* ]] || {
			printf 'Duplicate migration in manifest: %s\n' "$name" >&2
			return 1
		}
		seen+="$name"$'\n'
		MIGRATION_FILES+=("$name")
	done <"$root/migrations/run_all_up.sql"
	[[ ${#MIGRATION_FILES[@]} -gt 0 ]] || {
		echo 'Migration manifest contains no includes' >&2
		return 1
	}

	for path in "$root"/migrations/[0-9][0-9][0-9][0-9]_*.sql; do
		[[ -f "$path" ]] || continue
		name="${path##*/}"
		[[ "$name" == *_down.sql ]] && continue
		[[ "$seen" == *$'\n'"$name"$'\n'* ]] || {
			printf 'Migration missing from run_all_up.sql: %s\n' "$name" >&2
			return 1
		}
	done
}
