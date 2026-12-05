# Graphify local workflow changes

- Added Make targets for installing the pinned Graphify CLI, rebuilding the code graph, refreshing it after edits, and exporting its browser view.
- Added repository-specific input exclusions and ignored the output directory in Git. The installation, browser asset, and generated artifacts live under `graphify-out/`.
- The viewer defaults to a community overview for large graphs and reuses a locally cached, integrity-checked vis-network library for offline browsing.
- Documented why the HTML localization script caches vis-network beside the viewer.
- Linked the setup and troubleshooting guide from the repository README.
- Added root `AGENTS.md` instructions for Graphify-first codebase navigation, source verification, and graph refreshes after indexed changes.

Verified a full rebuild, an incremental code update, CLI symbol lookup, and both HTML export modes. The default export uses the local browser asset and contains 684 communities backed by 8,991 graph nodes.
