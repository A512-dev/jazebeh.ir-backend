# Invoice detach audit support

The admin audit helper now returns serialization and persistence errors so callers can report failures while preserving best-effort behavior. Existing callers may continue to ignore the result. A focused test covers context fields and persistence errors.

Migration 0177 adds `admin_detach_invoice_from_transaction` to the PostgreSQL audit action enum; its down migration is a no-op. Apply this migration before deploying the invoice detach API. The migration manifests and schema guide include the new migration.
