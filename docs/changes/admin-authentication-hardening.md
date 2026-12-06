# Admin authentication hardening

## Changes

- Admin bearer authentication now accepts only JWTs with `token_type=access`; admin refresh tokens can no longer authorize protected routes.
- Admin tokens must also match the configured JWT issuer and audience, preventing use in an environment with a shared signing key but a different token domain.
- Unknown and inactive admin logins perform bcrypt password verification before returning the same generic authentication error, reducing username/account-status timing differences.
- CAPTCHA challenges are consumed atomically on the first verification attempt, preventing concurrent replay. A JSON `user_angle` of zero is now distinguishable from a missing angle.
- Admin OTP creation uses an atomic Redis script so concurrent password verification reuses one challenge and sends one SMS. Challenge deletion and consumption remove the admin index only when it still references that challenge.
- The Redis Lua snippets are instantiated as `redis.Script` values, so challenge creation, deletion, and consumption execute atomically at runtime.
- Redis TTL read failures are propagated instead of being treated as expired OTP state, and failed challenge creation attempts conditional cleanup.
- Added database-independent admin login/OTP tests using `miniredis`, covering successful login, challenge reuse, expiry, five failed attempts, SMS failure cleanup, invalid credentials, rate limiting, deactivation, concurrent OTP use, concurrent challenge creation, and stale-index cleanup. Added HTTP validation, CAPTCHA concurrency, and admin token-type regressions.

## Compatibility and operations

The login and OTP endpoint JSON formats and successful response shapes remain unchanged. No migration or configuration change is required. `miniredis` is a test dependency and is not used by the production application.

## Validation

- `go test -race ./business_flow ./app/handlers ./app/services ./app/middleware`
- `make ci-test-unit`
- `make vet`
- `make build`
