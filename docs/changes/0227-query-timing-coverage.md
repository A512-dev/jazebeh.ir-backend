# 0227 Complete query timing coverage for optimized operations

Use the existing asynchronous querylog logger. Each call measures the database operation from immediately before the GORM call until it returns and records its returned error.

| Operation | Timing scope |
|---|---|
| SentSMS.UpdateProviderFieldsBatch | Each JSONB update batch, up to 1,000 input updates |
| SentSMS.UpdateProviderFieldsInOrder | Each sequential update in the duplicate-ID path |
| SentSMS.ByID, SentSMS.ByFilter, SentSMS.Count, SentSMS.ListByTrackingIDs | Each SMS lookup or count |
| Transaction.LatestCampaignReservationMetadataInOrder | Each fallback lookup |
| BundleAction.UpdateUploadCounts | Restored six-counter update |
| BundleAction.HasProcessedFiles | Boolean processed-file check |
| SmartTargetingAudience.ConfiguredScoreBounds | Configured grade threshold lookup |

Previously instrumented query labels cover campaign and bundle listings/counts/existence, batched selected tags and reservation metadata, the execution reservation snapshot and allocation fingerprint, audience counts and candidate selection, and bundle lock acquisition.

The logger writes successful operations taking at least 10 ms and unexpected errors. Each duration is in integer milliseconds. Fast successful statements may be absent from the output. Bound SMS payloads and transaction metadata are excluded from the SQL text field. Existing query, batching and transaction behavior remain intact.

## Validation

Race-enabled tests force a database failure for both SMS update paths, both reservation metadata paths, batched tag lookup, configured score thresholds and the processed-file check, and verify the emitted query labels and errors. PostgreSQL integration tests exercise the 100,000 SMS recipient batch and the restored action counters. The tag-performance fixture already uses the current calculation version in upstream commit 7fd5034e. The unmodified test passed on a freshly migrated database through 0203.
