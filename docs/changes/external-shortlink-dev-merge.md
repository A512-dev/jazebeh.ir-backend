# External short-link conflict resolution

The service persists clicks in PostgreSQL before redirecting and preserves automated-client suppression. Page reads lock the legacy and partitioned click tables before merging their ordered results. Migration 0188 creates the dead-letter table after the existing dev migrations.

PostgreSQL has a four-CPU quota. The disk guard alerts and stops redirects at 90% usage. During a traffic-free upgrade, deployment checks the legacy SQLite queue before replacing the service so clicks from a previous outage can finish replaying.
