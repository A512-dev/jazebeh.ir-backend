# Multimedia default fallbacks

## Changes

- Customer download and preview, admin download and preview, and bot download now return the existing 512×512 white JPEG (`preview.jpg`, `image/jpeg`) when the requested multimedia UUID has no database record.
- The same endpoints continue to return that fallback when the database record exists but its stored file is missing.
- Invalid UUIDs, customer ownership violations, repository failures, and invalid storage paths retain their existing error behavior.
- Campaign target-audience Excel downloads and ticket attachment downloads retain their format-specific not-found behavior.

## Validation

- Table-driven coverage exercises all five multimedia retrieval methods for both missing asset records and missing stored files, and verifies that each response is a valid 512×512 JPEG.
