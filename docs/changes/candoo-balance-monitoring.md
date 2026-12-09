# Candoo balance monitoring

Campaign execution can now monitor Candoo account credit alongside PayamSMS. The Candoo client sends `POST /api/v3.0.1/balance` with `x-api-key`, interprets the plain response as Rials, retries transient failures, and warns active admin mobiles below the configured Toman threshold. Repeated warnings use exponential backoff and reset after recovery.

`CANDOO_BALANCE_MONITOR_ENABLED` defaults to `CANDOO_SMS_ENABLED`. Interval, threshold, and maximum alert delay are independently configurable with `CANDOO_BALANCE_MONITOR_INTERVAL`, `CANDOO_BALANCE_MONITOR_THRESHOLD_TOMANS`, and `CANDOO_BALANCE_MONITOR_MAX_ALERT_INTERVAL`.
