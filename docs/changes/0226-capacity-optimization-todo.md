# 0226 Track audience capacity and bundle lock optimization

Record two high-priority tasks in TODO.md. The first covers query optimization with representative 20M+ profile data and exact eligibility comparisons. The second covers reducing shared bundle lock duration, including locked revalidation of every eligibility and allocation input and concurrency tests. The measured common-tag count was 2.278 seconds and simulated same-bundle writer wait was 2.279 seconds. See [0223](0223-capacity-bundle-lock-investigation.md) for the benchmark, investigation and correctness requirements.
