# Platform campaign scheduler synchronization

SMS, Bale, Rubika, and Splus now use the same ordered batch-pipeline primitive.
Provider I/O can overlap up to an independently configured per-campaign window,
while row creation, tracking-ID allocation, checkpoints, send-result updates,
and status-job scheduling retain batch order. Non-SMS batch admission still
observes `CAMPAIGN_MESSAGE_SEND_DELAY`; provider batch sizes and send retry
policies are unchanged.

New settings accept values from `1` through `5`:

- `BALE_CAMPAIGN_BATCH_SEND_CONCURRENCY`
- `RUBIKA_CAMPAIGN_BATCH_SEND_CONCURRENCY`
- `SPLUS_CAMPAIGN_BATCH_SEND_CONCURRENCY`

They default to `1`, preserving sequential non-SMS submission until each
provider's capacity is reviewed. SMS retains its existing default of `5`.
Development, staging, beta Compose, and environment templates expose the new
settings without enabling additional non-SMS concurrency by default.

All platform status workers now use fair interleaved due-job selection and a
bounded pool of ten processed-campaign groups. Jobs for one processed campaign
remain ordered, later checks stop after an earlier check fails, and separate
campaigns can proceed concurrently. Existing provider-specific status schedules
and two-minute non-SMS job deadlines remain unchanged.

Bale, Rubika, and Splus persist provider-fetch retry state through a separate
bounded context when the provider context has expired. Missing IDs in otherwise
successful status responses are recorded as partial failures: known results are
saved, statistics publication follows the existing finality rules, and the job
stays retryable until the shared retry limit. Duplicate response IDs are ignored
after the first matched result.

When a configured Bale, Rubika, or Splus client has no delivery-status API, the
scheduler now records each final send response as an immediate status result in
the same transaction as an executed status job. These outcomes feed the normal
statistics and finality path instead of disappearing because no later status
check can be scheduled. Splus retains its existing send-row statistics fallback
for compatibility; its production client currently reports no status API.

No database migration is required. Validation completed with:

```sh
go test . ./app/scheduler ./config
go test -race ./app/scheduler ./config
make ci-test-unit
make vet
make build
```

`make lint` could not run because `golangci-lint` is not installed in the local
environment. `make ci-fmt-check`, `go vet`, and `git diff --check` completed
successfully.

Follow-up review moves the campaign heartbeat check before persisting each batch
and advancing its audience checkpoint, across all four schedulers. A failed
heartbeat therefore cannot itself checkpoint a batch that was never submitted.
This does not eliminate the separate crash window between committing a batch
and calling the provider, nor does it provide durable recovery if outcome or
status-job persistence fails after a provider call.
