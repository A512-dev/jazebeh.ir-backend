# Splus phone number normalization

Splus rejects E.164 recipients such as `+989211852811` with result code 700 (`Invalid Phone Number`). The HTTP client now trims surrounding whitespace and removes the leading `+` before marshaling `phone_number`, producing the provider's documented `989211852811` format. Normalization applies to campaign test sends and scheduled sends without changing the recipient returned by the campaign test API or mutating the caller's request.

Added an HTTP-level regression test that verifies the outgoing Splus JSON, authorization header, message text, and response decoding.

Validation: `go test ./app/scheduler ./business_flow/...`, `make ci-test-unit`, `go vet ./app/scheduler ./business_flow/...`, and `go build ./...` pass.
