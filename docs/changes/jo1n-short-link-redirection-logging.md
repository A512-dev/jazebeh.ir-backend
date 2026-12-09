# jo1n.ir short-link routing and redirect logging

## Changes

- Register legacy `/tst{uid}` and `/s/tst{uid}` routes before generic UID routes so Fiber strips the `tst` prefix instead of including it in the database lookup.
- Allow `jo1n.ir` root and `/s/` short links with 1–64 URL-safe characters and an optional trailing slash through Nginx, preserving legacy links.
- Emit structured JSON logs with `component="short_link_redirect"`, explicit `warning` or `error` levels, stable event names, and request correlation for invalid/unknown UIDs, lookup failures, click enqueue failures, buffer drops, flush failures, and redirect response failures.
- Preserve redirects when click tracking is unavailable while logging the tracking failure as an error.

Logs intentionally exclude destination URLs, client IPs, user agents, phone numbers, and complete click payloads.

## Validation

- Route tests cover `jo1n.ir` root, `/s/`, legacy `tst`, one-character legacy UID, and trailing-slash forms.
- Log tests cover unknown-link warnings, lookup errors, and click enqueue errors without preventing redirects.
- Nginx location coverage checks accepted legacy paths and rejected malformed paths.

Deployment requires regenerating the active Nginx configuration from `docker/nginx/sites-available/yamata-beta.conf` and reloading Nginx, in addition to deploying the Go application.
