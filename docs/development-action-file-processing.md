# Development action-file processing

An action-file upload stores the workbook and queues it as `pending`. The worker parses its UIDs, checks them against fully delivered and tag-attributed audiences, and recalculates campaign and bundle action rates (ATR). Until processing finishes, the eligible row count can show zero even though the upload was accepted.

## Why the upload stalled

- The development environment template omitted `BUNDLE_ACTION_FILE_SCHEDULER_ENABLED`. The setting defaults to `false`, so the API could accept uploads while leaving them queued indefinitely. The development template now sets it to `true`.
- When the worker claimed the upload, it kept the original Go `started_at` timestamp, including its nanoseconds. PostgreSQL stored the same timestamp at microsecond precision. The worker compared the two values exactly and returned `bundle action file lease lost` before parsing the workbook. `ClaimPending` now truncates the timestamp before writing it and returning it to the worker. Both sides use the same value, so the exact comparison still prevents a stale worker from publishing results.

## Existing development environments

Add `BUNDLE_ACTION_FILE_SCHEDULER_ENABLED=true` to `.env.development` and restart the **Yamata development** VS Code launch. If you use `make run-dev`, set the flag in `.env`. The worker checks the queue at startup and then once a minute by default. A file left in `processing` can be reclaimed when its lease expires, after 35 minutes by default.

The fixed worker reprocessed the original development workbook. All 10 rows qualified, and campaign 12 and bundle 1 each recorded 10 actions out of 10 eligible deliveries (100% ATR).
