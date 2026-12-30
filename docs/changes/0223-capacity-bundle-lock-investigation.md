# 0223 Investigate capacity calculation bundle lock

The exact capacity worker acquires a shared bundle row lock before filtering
profiles. It retains the lock through allocation fingerprint, deduction,
result persistence and transaction commit. Finalization, selection and other
bundle-changing use cases take an exclusive lock on the same row. Readers for
other bundles can proceed independently. Multiple shared locks are compatible.

On 20M synthetic profiles the common-tag population count took 2.28 seconds,
and the percentile branch took 3.57 seconds. These statement medians exclude
the other queries and commit. They indicate the time scale of a possible
same-bundle writer wait.

In an isolated two-connection test, a shared lock on bundle 1 was held
for 2.28 seconds to model the common-tag count. An exclusive lock on
bundle 2 took 3.8 ms including process startup. A subsequent exclusive
lock on bundle 1 took 2,279.2 ms. This simulates the lock hold duration
and confirms the conflict scope.

The existing query logger distinguishes CampaignExecution.LockBundleForShare,
CampaignExecution.LockBundleForUpdate and SmartTargetingAudience.CalculateCapacity.
A timing improvement needs both wait duration and hold duration measured under
representative parallel workers. A shorter optimistic transaction would have
to detect changes in profile eligibility, tags, colors, blocks, exclusions,
previous-use data, active and committed reservations, calculation lease
and approved demand. The current allocation fingerprint alone is insufficient
to detect every such change. Keep the existing shared lock until equivalent
revalidation can be proven.

This is an investigation and documents the present boundary. No lock or
availability semantics were modified.

## Candidate optimization approaches

Start with EXPLAIN (ANALYZE, BUFFERS) for rare and common tags, fixed thresholds and percentile thresholds, using realistic eligibility and exclusion distributions. Separate the GIN tag scan, heap fetches, anti-joins and percentile sort costs. Compare existing GIN and exclusion indexes, possible partial indexes for stable contact eligibility, and SQL changes that avoid repeated filtering. Benchmark returned counts and eligible membership against the current query, including exclusions and concurrent reservation changes. The measured 83 ms rare-tag and 2,278 ms common-tag cases show that selectivity matters even with the tag index.

If the count remains expensive, investigate a versioned population snapshot. The optimistic method would calculate outside the bundle lock, then acquire the lock, verify that every eligibility and allocation input still has the same version, and retry if any input changed. That requires an explicit correctness design covering every writer, including profile and tag updates, blocked audience changes, reservations and approved demand. A check of the existing allocation fingerprint alone is insufficient. The current lock remains necessary until such a design is demonstrated.

Measure elapsed lock wait and hold time using concurrent same-bundle and different-bundle workers, including finalization and cancellation. The prior 2,279 ms same-bundle wait is a contention simulation. Any time saved by these proposed changes is currently unmeasured.
