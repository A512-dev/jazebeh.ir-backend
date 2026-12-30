# 0218 Reuse committed execution reservation during dispatch

Before, the scheduler locked and loaded all reserved members, persisted the
permanent selection and attributions, then invoked Materialize. Materialize
locked and loaded the same snapshot again and returned immediately for a
modern committed calculation.

```sql
SELECT * FROM campaign_targeting_execution_calculation_members
WHERE calculation_id=$1 ORDER BY selection_order ASC FOR UPDATE;
```

The scheduler already holds those locks inside its transaction. The new
path skips the second call when the validated snapshot has a zero header ID,
the existing marker for a modern committed calculation. Copied legacy
reservations have a real header ID and continue through Materialize,
including its state transitions and affected-row checks. The first snapshot
validation and existing-selection retry checks remain in place.

A 100,000-member calculation avoids retrieving and decoding 100,000 members
again. The earlier isolated lock-and-read trial measured 23.864 ms on
100,000 members excluding network and Go allocation. No end-to-end scheduler
speedup is claimed. Scheduler and business-flow regression suites cover
the existing flows. No migration is needed.
