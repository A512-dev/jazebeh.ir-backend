# 07 — Transaction invoice schema and router verification

## Goals and changes

- Describe invoice request items accurately in Swagger. Documentation-specific request shapes now expose arrays of typed line items, while runtime request parsing retains presence-aware optional fields.
- Test invoice authorization through the assembled application router. The test invokes `SetupRoutes` and checks missing and invalid credentials, a denied support admin, and an authorized finance admin using stubbed dependencies.

## Verification

- Regenerated the Swagger files and added a test that verifies item references and property types.
- Passed the focused Swagger-schema and full-router authorization tests. Token validation and admin records are test doubles; no database or network service is required.
