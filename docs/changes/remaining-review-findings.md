# Campaign, wallet and invoice review follow-up

## Corrections

- New wallet snapshots receive their creation time when written. A campaign
  transaction that starts before a recharge and then waits for the wallet lock
  can now publish the later balance. Imported timestamps are preserved.
- Reserved audience delivery checks the global denylist when the scheduler
  loads phone numbers. History retains every allocated ID. Skipped recipients
  follow the existing shortfall path.
- An absent display-only base price leaves the customer campaign price unset.
  Database errors still propagate and new charges still require configured prices.
- Reconciliation checks that the frozen unit price multiplied by the approved
  audience equals the debit. A mismatch goes to manual review. For example,
  a debit of 5,000 for ten recipients with a recorded price of 100 would
  otherwise credit only 200 for two missing deliveries.

## Remaining issues

| Area | How to observe it | Impact and follow-up |
| --- | --- | --- |
| Historical refunds | Compare completed undelivered refunds with the original approval debit, approved audience and recorded sent count. | A previous base-price-only refund can be too small. The completed-transaction guard prevents a second credit. Review affected ledger entries individually before posting adjustments. |
| Admin campaign prices | Open an older campaign without frozen pricing in admin detail. | The base price appears as zero and missing factors can appear as -1. Agree on nullable fields with API clients before replacing the existing sentinel values. |
| Smart Targeting freshness | Change a profile’s tags, score or color after a Test preview, keeping the targeting inputs and allocations unchanged. | The preview can remain current and retain its original membership. Decide which profile changes should invalidate previews. Global blocks and Bundle exclusions are checked separately at reservation. |
| Dispatch timing | Block a recipient after the scheduler has loaded its delivery batch. | A batch already prepared can still contain that recipient. A stricter cutoff would require a check at provider submission and a policy for in-flight sends. |
| Bot ready-list queries | List many ready campaigns and inspect the frozen-price lookups in the query log. | The bot reads pricing per campaign. Batch these reads using the existing finalization lookup if queue latency warrants it. |
| Invoice numbering at the BIGINT limit | Assign the maximum manual number, then request automatic numbers. | Allocation searches for gaps under the global lock. This can slow large invoice tables and issue lower unused numbers. Changing that behavior requires a numbering policy for exhausted sequences. |

For older databases with uncertain migration history, follow the
[0187 recovery instructions](../../migrations/README.md#0187-recovery-and-migration-0197)
before attempting a conversion. The sequence position alone cannot identify
a prior renumbering.
