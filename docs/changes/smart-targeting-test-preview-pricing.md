# Smart Targeting Test preview pricing

Test-phase Smart Targeting finalization and both cost APIs use the current
sampling preview's effective audience count without requiring a separate exact
capacity calculation. Finalization still validates and reserves the immutable
sample under the Bundle lock. Exact-capacity requirements for other Smart
Targeting phases and other targeting methods are unchanged.
