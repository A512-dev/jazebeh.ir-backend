# 0198 Transaction invoice link TODO

Added an unchecked task under transaction invoice refactoring in `TODO.md` to
review bidirectional receipt, transaction, and invoice lookup dependencies,
their repeated query cost, and the risk of circular calls or inconsistent
links. The task includes evaluating persisted identifiers and measuring query
performance. This is a documentation-only change.
