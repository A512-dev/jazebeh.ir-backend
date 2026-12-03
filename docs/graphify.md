# Local Graphify setup

Graphify maps the backend’s Go packages, handlers, business flows, repositories, tests, and SQL migrations into a queryable graph. The Make targets use local, code-only extraction. They need no application `.env`, database connection, API key, or hosted Graphify account. See the [upstream CLI documentation](https://docs.graphify.com/) and [pinned Graphify release](https://pypi.org/project/graphifyy/0.9.103/).

## Install and build

Run these commands from the repository root. You’ll need GNU Make and Python 3.10 or newer with `venv` and pip.

```bash
make graphify-setup
make graphify
```

Setup installs Graphify 0.9.103 with the SQL parser using PyPI. The first HTML export downloads the pinned vis-network browser library from `unpkg.com`, checks its SHA-384 digest, and stores it beside the output. After those downloads, the graph can be rebuilt, queried, and opened offline. Keep the `assets/` folder next to the HTML when moving a copy.

| Path under `graphify-out/` | Purpose |
| --- | --- |
| `graph.html` | Interactive graph. Open it directly in your browser. |
| `GRAPH_REPORT.md` | Community summary, prominent symbols, and cross-community links. |
| `graph.json` | Full graph used by CLI queries. |
| `manifest.json`, `cache/`, and `.graphify_*` | File tracking, reusable extraction results, and build metadata. |
| `venv/`, `pip-cache/`, and `assets/` | Local CLI installation, package cache, and browser library. |

The entire `graphify-out/` directory is Git-ignored. `.graphifyignore` excludes local runtime data, credentials, binaries, generated Swagger artifacts, and PostgreSQL initialization dumps. The scan also respects Git ignore rules. Markdown and PDFs are outside the code-only build. The focus is source code and migrations that explain the application’s behavior.

## Work with the graph

```bash
make graphify-update                       # Refresh after code edits or a pull
make graphify-html                         # Recover the viewer from graph.json
make graphify GRAPHIFY_WORKERS=2            # Rebuild after changing ignore or parser settings
make graphify-html GRAPHIFY_NODE_LIMIT=15000  # Optional heavier symbol-level view
```

The default browser export aggregates graphs above 5,000 nodes into communities. This repository exceeds that threshold. Graphify names communities from their most-connected symbols using the local graph. Increase the limit above the current node count to render individual symbols. Large symbol views can take time to lay out. Run `make graphify-html` again to restore the community overview. See the [upstream rendering limits](https://github.com/Graphify-Labs/graphify#labeling-and-rendering-limits).

Run the repo-local CLI from the repository root to look up individual symbols in the full graph.

```bash
graphify-out/venv/bin/graphify query "bundle action file processing"
graphify-out/venv/bin/graphify explain NewBundleActionFileScheduler
```

The repository’s [agent instructions](../AGENTS.md) tell assistants to start codebase questions with those local commands, verify inferred relationships against source, and refresh the graph after indexed edits. The Make targets work without a separate assistant installation or Git hooks.

## Troubleshooting

- **`graph.json` exists and `graph.html` is missing.** The standalone `extract` command stops after writing the graph and analysis. `cluster-only --no-viz` also leaves only the graph and report. The old snapshot here had 10,530 nodes and a report marked `cluster-only`. Its files record no visualization settings. Use `make graphify-html` to export that snapshot, or `make graphify` to refresh the source scan and produce all three outputs.
- **Setup cannot find `venv` or pip.** Install your Python distribution’s venv support, or select another interpreter with `make graphify-setup GRAPHIFY_PYTHON=python3.13`.
- **The offline export reports a download failure.** Restore access to `unpkg.com` for the one-time asset download and rerun `make graphify-html`. Subsequent exports reuse the verified asset.
- **The exporter reports a stale analysis sidecar after an update.** Graphify reconstructs the viewer’s communities from the newer `graph.json`. A full `make graphify` refreshes the sidecar as well.
- **The graph contains stale paths or misses newly eligible files.** Verify `.graphifyignore` and Git ignore rules, then run `make graphify` for a full rescan.
