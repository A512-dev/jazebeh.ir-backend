# 26. Smart Targeting persona-fit secondary sorting

Smart Targeting tag lists now use bundle persona-fit score descending as the default whenever the bundle has evaluation scores, including Execution campaigns. Explicit sort choices remain the primary ordering; persona-fit score descending breaks ties and ranks rows whose primary metric is null, with tag ID ascending as the final deterministic tie-breaker. Bundles without evaluation scores retain the active-tag ID ordering fallback.
