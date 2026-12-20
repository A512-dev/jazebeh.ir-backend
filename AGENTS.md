# Repository instructions

## Project Structure & Module Organization

This repository is a Go backend for the Jazebeh campaign platform. `main.go` wires the application. HTTP handlers, routes, middleware, services, and schedulers live under `app/`; `business_flow/` contains use-case orchestration, `models/` domain entities, and `repository/` data access. Configuration lives in `config/`, ordered SQL migrations in `migrations/`, deployment assets in `docker/` and `scripts/`, and operational guides and generated OpenAPI files in `docs/`. Payment HTML templates are in `templates/`; `py-ai/` contains auxiliary Python tooling. Go tests generally sit beside their packages as `*_test.go` files.

## Build, Test & Development Commands

- `./scripts/configure-development-env.sh` and `./scripts/setup-development.sh` prepare the mock development environment; see `docs/DEVELOPMENT.md` for prerequisites.
- `go run .` starts the application with the appropriate environment loaded.
- `make build` builds `bin/yamata-no-orochi`.
- `make ci-test-unit` runs the maintained database-independent Go test subset with race detection; `go test ./business_flow/...` targets a package tree.
- `make fmt`, `make vet`, and `make lint` format Go code, run static checks, and invoke `golangci-lint` respectively.
- `make swag` regenerates Swagger output; review generated changes before committing. 

## Coding Style & Testing

Use `gofmt` formatting and standard Go naming: exported identifiers use PascalCase, unexported identifiers use camelCase, and package names are short and lowercase. Follow existing layer boundaries and pass `context.Context` through request and database operations. Name tests `TestBehavior` in `*_test.go`, and prefer table-driven cases where useful. Add focused tests for behavior changes, including failure paths; run integration tests only with appropriately isolated PostgreSQL and Redis instances. No repository-wide coverage threshold is documented.

Use the commands to generate the swagger and the docs.go edits, check them after using this to see if they are done correctly. try your best to not edit the swagger and docs.go files yourself.


## Layer Boundaries

Keep HTTP handlers focused on request parsing, invoking business-flow interfaces, and formatting responses. Do not import or expose domain or persistence models in handlers; pass purpose-built DTOs or business-flow result types across the boundary. Keep business decisions and orchestration in business flows, persistence in repositories, and wire dependencies at the composition root.

Business flows orchestrate use cases and must access persisted data only through interfaces and implementations in `repository/`. Do not put SQL, ORM queries, database handles, or persistence-specific filtering and decoding in `business_flow/`; add the needed operation to a repository interface and implement it in `repository/` instead. Keep database access out of services and handlers as well; wire repository dependencies at the application composition root.

## Commits & Pull Requests

Recent commits commonly use short, imperative subjects such as `Document campaign environment settings`; describe the change specifically. Pull requests should explain the problem and behavior change, identify relevant issues, list validation performed, and call out migrations, configuration changes, or deployment effects. Include screenshots when a visible interface changes.

## Security & Configuration

Use separate development databases and mock credentials; never commit `.env` files, provider secrets, customer data, or OTP outboxes. Follow `docs/DEVELOPMENT.md` and `docs/STAGING.md` for mock environments, and review `migrations/README.md` before schema changes.

## Agent Instructions

Follow the command-output instructions in `/Users/mac/.codex/RTK.md` when available.

## Use Graphify for codebase navigation

- Start architecture, dependency, and impact questions with the local Graphify graph. Use a focused query before broad source searches, then read the relevant source and tests to confirm behavior. Graphify labels inferred relationships, and the graph can lag behind working-tree edits.
- Run commands from the repository root. Use `graphify-out/venv/bin/graphify query "<question>"` to explore, `graphify-out/venv/bin/graphify explain "<symbol>"` for a known symbol, and `graphify-out/venv/bin/graphify path "<source>" "<target>"` to trace a connection. The report at `graphify-out/GRAPH_REPORT.md` summarizes the graph, and `graphify-out/graph.html` shows the community overview.
- On a fresh checkout, run `make graphify-setup` if the local CLI is missing, then `make graphify` if the graph is missing. If setup is blocked, continue with direct source inspection and report the blocker when relevant.
- Refresh a stale graph before relying on it. After editing indexed source, tests, migrations, or other indexed files, run `make graphify-update` before handing off. Use `make graphify` for changes to scan exclusions or parser settings and `make graphify-html` to regenerate a missing viewer from the existing graph. Documentation-only changes outside the indexed corpus need no refresh.
- Use the local code-only Make targets for this repository. Keep the graph, cache, virtual environment, and viewer assets under `graphify-out/`, which is Git-ignored. See the [Graphify setup guide](docs/graphify.md).

## Document changes and commits

- Write or update a related Markdown change note while changes are uncommitted.
- Commit only with explicit user permission. When authorized, use small batches and clear commit messages, and include a Markdown file describing each batch.
- For requested behavior or configuration changes, update every small affected source, configuration, test, and current documentation file needed to make the result consistent. Carry out the requested change instead of stopping at an explanation of the issue.
