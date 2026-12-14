# Remove the campaign test-send timeout override

- Removed the route-specific `/test-send` Nginx locations from the beta and
  staging templates. The endpoint now uses the generic `/api/` proxy location
  and its default proxy timeout settings.
- Removed the edge-config assertion that parsed Nginx text to confirm the
  generic `/api/` defaults for `/test-send`; the route behavior remains
  documented and follows the shared catch-all configuration.
- Updated current campaign review deployment documentation to describe the
  generic proxy behavior and removed guidance to coordinate a 300-second
  route budget with `CAMPAIGN_REVIEW_TEST_TIMEOUT`.
- Added repository guidance to carry requested behavior and configuration
  changes through all affected small files.
