# Normalize outbound proxy configuration

## Behavior

- Treat unset, empty, whitespace-only, and case-insensitive `null` proxy values as no explicit proxy. This applies to `IR_HTTPS_PROXY`, `SMART_TAG_EVALUATION_OPENAI_HTTP_PROXY`, `HTTP_PROXY`, `HTTPS_PROXY`, and the lowercase standard forms.
- Trim configured proxy URLs and require an absolute `http`, `https`, or `socks5` URL with a host. Reject invalid non-empty values during configuration or client initialization rather than failing later during a provider request.
- Keep standard `HTTP_PROXY`/`HTTPS_PROXY` and `NO_PROXY` behavior on Go default transports when no explicit proxy is configured. An explicit IR or OpenAI proxy overrides the standard proxy function only on its own transport.
- Apply `IR_HTTPS_PROXY` to live SMS, Candoo, Bale, Rubika, and Splus campaign scheduler clients in addition to the existing OTP, test-send, and balance-monitor paths. Mock campaign sends retain their mock clients and egress guard.
- Pass standard proxy variables through beta Compose instead of forcing `HTTPS_PROXY` empty. Internal app, PostgreSQL, and Redis hosts have a default `NO_PROXY` bypass; the isolated scheduler deployment retains its explicit bypass list.
- Redact proxy credentials in parser errors and retain the existing test-send log redaction.

## Usage map

### Explicit proxies

- `IR_HTTPS_PROXY` is declared in `env.template`, passed by `docker-compose.beta.yml`, loaded and validated in `config/production.go`, and represented by `ProductionConfig.IRHTTPSProxy`.
- `main.go` passes the IR proxy to OTP SMS through `services.ExternalFactory.OTPSMS`, to Payam/Candoo balance monitors, and to each live campaign scheduler through `ConfigureHTTPSProxy`.
- `business_flow/campaign_flow.go` stores the IR proxy and `business_flow/campaign_test_send.go` uses it for PayamSMS, Candoo, Bale, Rubika, and Splus test sends and redacted diagnostics.
- `app/services/payam_sms_service.go` configures the OTP PayamSMS transport.
- `app/scheduler/http_client.go`, `client_factory.go`, `candoo_sms_client.go`, and `candoo_balance_client.go` configure provider and balance transports. `app/scheduler/campaign_proxy.go` installs those clients before campaign schedulers start.
- `SMART_TAG_EVALUATION_OPENAI_HTTP_PROXY` is declared in `env.template`, passed by `docker-compose.beta.yml`, loaded as an optional pointer in `config/production.go`, propagated by `business_flow/bundle_tag_evaluation_flow.go`, and consumed by `app/services/smart_tag_openai_client.go`.
- There is no `IR_HTTP_PROXY` variable in the codebase; the implemented IR setting is `IR_HTTPS_PROXY`.

### Standard environment proxies

- `config/production.go` normalizes and validates `HTTP_PROXY`, `HTTPS_PROXY`, `http_proxy`, and `https_proxy` before the application builds clients.
- Go's default transport honors these variables and `NO_PROXY`/`no_proxy`. Default-transport call sites include the scheduler's `newHTTPClient`, provider clients, `app/scheduler/bot_client.go`, `app/services/sms_service.go`, `app/services/payam_sms_service.go`, `app/services/oxapay_client.go`, payment and ticket HTTP calls in `business_flow`, and the Sentry transport wired in `main.go`.
- `app/scheduler/external_short_link_client.go` and the OpenAI client clone the default transport, so they inherit standard proxy behavior unless an explicit OpenAI proxy replaces it.
- `docker-compose.beta.yml` passes uppercase and lowercase HTTP/HTTPS proxy values and both NO_PROXY forms. `scripts/deploy-campaign-scheduler-beta.sh` inherits these values and overrides NO_PROXY for the isolated worker.
- `scripts/deploy-beta.sh` only detects and reports whether standard proxies are configured; it does not route traffic. `scripts/verify-build-proxy.sh` checks that proxy values are not persisted in image configuration.

## Validation

Focused tests cover empty and `null` values, trimming, malformed URLs, credential redaction, explicit transport selection, campaign scheduler configuration, standard environment normalization, and Compose pass-through. They also issue real local HTTP requests through a test proxy and directly with a `null` explicit proxy.

The change is verified with focused package tests, `go test .`, `make ci-test-unit`, `make vet`, `make ci-fmt-check`, `make build`, and Compose model validation with environment-file resolution disabled (the local machine does not have the deployment-only `/etc/yamata/secrets/pgadmin.env`). `make lint` requires `golangci-lint`, which is not installed locally.
