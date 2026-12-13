# Handler server error logging

## Changes

- Added a shared JSON error-response helper that logs every 5xx response with the HTTP method, path, status, request ID, error code, message, and underlying error when supplied.
- Routed all 26 existing handler `ErrorResponse` implementations through the shared helper without changing their response contracts.
- Routed ACL request-creation and crypto-payment 5xx responses through the helper, including their underlying errors. Crypto payments disabled now logs its 503 response.
- Logged error-response serialization failures for every status while leaving routine client errors such as validation failures out of server-error logs.
- Added focused tests for 5xx metadata and cause logging, 4xx log suppression, and response-write failure logging.

## Validation

- `go test app/handlers/handlers.go app/handlers/handlers_test.go` passed.
- `go test ./app/handlers/...` passed in a clean `HEAD` archive with only these handler changes applied.
- The workspace-wide handler test remains blocked by unrelated, pre-existing edits in `config`, `app/services`, and `app/scheduler` that currently do not compile.
