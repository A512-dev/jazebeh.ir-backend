# Campaign monitor deployment and documentation synchronization

## Change

- Make the API the sole owner of campaign delivery-rate and click-integrity monitoring in production and staging.
- Explicitly disable both monitors in isolated campaign workers, enforce the split in production deployment, and verify it in the production checker.
- Document monitor schedules, lookback-day selection, threshold, retry and timeout settings in operational guides.
- Update current schema-head references to migration `0183`, refresh migration counts, and describe global blocked-audience eligibility in Smart Targeting documentation.

## Validation

- Python script and staging configuration tests.
- Bash syntax validation for changed deployment scripts.
- Repository unit tests and whitespace validation.
