# 23. Keep campaign review runtime files local

## Change

- Removed the development policy, prompt and prohibited phrase files from tracked
  history and kept their working copies ignored locally.
- Kept the tracked example prompt and phrase templates as the starting point
  for developers to prepare their own runtime configuration.
- Updated campaign review and development documentation to describe local
  runtime files under ignored `data/` storage.
- Rewrote local Git refs only. No remote was pushed or modified.

## Validation

- Confirm the two development runtime paths are not tracked by Git.
- Confirm the example templates remain tracked.
- Confirm local development copies remain ignored and present.
