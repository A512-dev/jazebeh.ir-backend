# Campaign title validation

Create and update check for an existing exact title in the target bundle before expensive processing. The database unique index remains authoritative for concurrent requests; both paths report the same conflict response.

The campaign repository owns the title lookup, including transaction-aware database access.
