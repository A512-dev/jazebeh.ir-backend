# 35 Customer line number storage

Migration 0188 adds customer-to-line assignments and backfills existing pairs. Repository methods list assigned active lines and look up a customer's line. The migration manifests and guide include the migration.

The current ID cutoff does not coordinate concurrent inserts, and the individual lookup uses two queries; these remain limitations of the implementation.
