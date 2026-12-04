# Documentation consistency audit

- Updated the documentation index and operational runbooks to identify
  `0174_make_bundle_campaign_titles_unique.sql` as the current migration head.
- Removed unsupported `api.<domain>` deployment checks and DNS requirements;
  the checked-in Nginx template serves the API through the main domain.
- Replaced a machine-specific Nginx-template link with a repository-relative
  link.
- Documented the asynchronous Smart Targeting Execution calculation endpoints
  and the required ready/current calculation before finalization.
