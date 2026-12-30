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
