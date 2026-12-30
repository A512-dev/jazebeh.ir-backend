# 0222 Keep exact execution allocation counts

The allocation fingerprint uses actual committed member counts. A stored
requested count would hide a missing or incomplete member set, or include
a committed calculation that has no members. Such a change would alter
the validation of current capacity and reservations. Maintaining a verified
counter would require additional write and concurrency rules, so it remains
an investigation.

The safe query change retains the inner join and grouping and uses COUNT(*)
in place of COUNT(member.id). The member ID is a non-null primary key.
COUNT(*) permits an index-only plan when the visibility map and planner
allow one, without requiring the ID column from the member heap.

A lateral count per committed header was also considered. In a sparse test
with 100 potential calculations in the bundle and 100,000 members belonging
to one, the lateral form took 370 ms versus 19 ms for the grouped join.
The grouped join remains. The regression checks an inaccurate requested count,
an empty committed calculation, excluded campaign, other bundle, uncommitted
calculation and active legacy reservations. No migration is required.

## Measured query timing

Paired synthetic PostgreSQL medians from [0224](0224-query-equivalence-and-savings.md), in milliseconds. See that report for workload and plan limitations.

| Operation | Rows | Before | After | Saved |
|---|---:|---:|---:|---:|
| Fingerprint | 1,000 | 0.202 | 0.197 | 0.005 |
| Fingerprint | 10,000 | 1.609 | 1.544 | 0.065 |
| Fingerprint | 100,000 | 16.185 | 15.485 | 0.700 |
