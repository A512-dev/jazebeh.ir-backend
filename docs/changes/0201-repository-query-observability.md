# 0201 Repository query observability

Record timings for tag discovery stages, click imports and lock waits, receipt reads, campaign monitoring, refund reconciliation, and bundle action operations. Register the existing logger before scheduler startup and unregister it before closing to protect concurrent logging. The existing logging threshold and configuration remain unchanged.

Focused repository failure-path tests exercise the new operation labels.
