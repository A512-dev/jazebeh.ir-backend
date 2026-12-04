# Repository instructions

## Use Graphify for codebase navigation

- Start architecture, dependency, and impact questions with the local Graphify graph. Use a focused query before broad source searches, then read the relevant source and tests to confirm behavior. Graphify labels inferred relationships, and the graph can lag behind working-tree edits.
- Run commands from the repository root. Use `graphify-out/venv/bin/graphify query "<question>"` to explore, `graphify-out/venv/bin/graphify explain "<symbol>"` for a known symbol, and `graphify-out/venv/bin/graphify path "<source>" "<target>"` to trace a connection. The report at `graphify-out/GRAPH_REPORT.md` summarizes the graph, and `graphify-out/graph.html` shows the community overview.
- On a fresh checkout, run `make graphify-setup` if the local CLI is missing, then `make graphify` if the graph is missing. If setup is blocked, continue with direct source inspection and report the blocker when relevant.
- Refresh a stale graph before relying on it. After editing indexed source, tests, migrations, or other indexed files, run `make graphify-update` before handing off. Use `make graphify` for changes to scan exclusions or parser settings and `make graphify-html` to regenerate a missing viewer from the existing graph. Documentation-only changes outside the indexed corpus need no refresh.
- Use the local code-only Make targets for this repository. Keep the graph, cache, virtual environment, and viewer assets under `graphify-out/`, which is Git-ignored. See the [Graphify setup guide](docs/graphify.md).

## Document changes and commits

- Write or update a related Markdown change note while changes are uncommitted.
- Commit only with explicit user permission. When authorized, use small batches and clear commit messages, and include a Markdown file describing each batch.
