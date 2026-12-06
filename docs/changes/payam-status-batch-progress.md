# Payam status batch progress

Payam status jobs fetch at most 50 tracking IDs at a time. Each successful
batch commits its status rows and the remaining tracking IDs in one database
transaction. Existing large jobs therefore resume at the next batch after a
failure or deadline; successful progress resets the consecutive failure count.
Responses must contain each requested ID exactly once before a batch advances.
An empty cursor means statistics publication is pending; the job is completed
only after publication succeeds. A retry can repeat a statistics update if the
previous response was lost. The campaign API merges statistics by key.
Retryable earlier jobs block later checks for the same processed campaign;
terminally failed jobs remain recorded as failures for finality checks.

The cursor update uses a separate bounded persistence context so a successful
provider response can be saved even if the request deadline has just expired.
If the transaction fails, the cursor does not advance and the batch can be
retried. Publication uses a separate bounded context and remains retryable on
failure. For zero-delivery publication, finality considers the publishing job
as complete only for the check and still requires all other jobs to succeed.
No schema migration is required.

SMS status checks have a one-minute per-job processing deadline for Payam and
Candoo; token acquisition and bounded persistence/publication have separate
budgets. The per-process worker handles jobs for the same processed campaign
sequentially and different campaigns concurrently. Production uses one scheduler
instance. Delivery statistics are provisional, and a few missing or failed
jobs are accepted operationally; the 96-hour refund delay does not make them
guaranteed final. Payam's last check is scheduled at 88 hours and Candoo's at
18 hours after the corresponding send batch. `aggregatedTotalSent` counts an SMS
only if its total parts are positive and all parts are delivered. Existing
stored statistics change when recomputed, not retroactively at deployment.

For Payam jobs, `campaign_status_jobs.tracking_ids` is the remaining work,
not an immutable record of all originally scheduled IDs. The provider-status
export also reads status results associated with each job. Status results are
upserted per campaign and tracking ID, so a later job can replace their job
association; use the default inclusion of sent SMS rows for a complete report.
