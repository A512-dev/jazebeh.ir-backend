# Smart Targeting sampling reports a current calculation

- `StartSmartTargetingTestSampling` reused an unchanged, already-calculated
  sample and returned it with `isCurrent: false`, so a client polling the
  submission response treated a valid preview as stale.
- The flow now tracks whether the returned calculation was verified current and
  passes that flag into the response DTO. Newly created and reused in-flight
  calculations keep their previous flags.

Validation: `go build ./...` and `go test ./business_flow/...` pass; no unit test
covers this transactional path because it requires a live PostgreSQL database.
