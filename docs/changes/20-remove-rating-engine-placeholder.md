# Remove campaign rating engine placeholder

Moved the rating interface beside the deterministic engine and removed the obsolete placeholder. A missing engine now falls back to the deterministic engine with no policy, keeping the review incomplete and preventing automatic approval. Removed placeholder-specific tests and added coverage for the fallback.
