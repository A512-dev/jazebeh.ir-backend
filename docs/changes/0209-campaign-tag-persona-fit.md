# 0209 Campaign tag persona fit

The campaign report previously read only the selection-time persona fit
snapshot. A selection made before bundle evaluation could therefore return
null despite a later completed evaluation. Join current bundle scores by
bundle and tag, and use the current score with the saved snapshot as fallback.
Display, filtering and sorting use the same expression. Historical selected
tags remain visible even without a current score.

PostgreSQL regression tests cover a missing snapshot with a current score,
a changed current score, historical fallback and bundle isolation.
