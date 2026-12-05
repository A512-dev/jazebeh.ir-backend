# Click buffer graceful shutdown

Closing the local click buffer now rejects new events before stopping its worker and retries failed final flushes until the 30-second shutdown deadline. Retries retain event UUIDs so ambiguous commits remain idempotent. Repeated stop calls share one shutdown operation. Events still buffered at the deadline are logged and counted as unflushed; the in-memory buffer cannot survive process termination.
