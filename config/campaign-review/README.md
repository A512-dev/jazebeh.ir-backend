# Campaign review configuration

Tracked example templates for the automatic campaign review feature described in
[`docs/changes/18-campaign-automatic-review-design.md`](../../docs/changes/18-campaign-automatic-review-design.md).
This directory contains only examples and a versioned production-capable
prompt. Production uses a private, operator-managed bundle. Development and
staging use local runtime files copied or prepared from the examples; those
files are ignored by Git and must be configured locally.

Development and staging default to enabled, including regular campaign review,
test preview review, and AI evaluation with mock transport. Explicit false
values opt out. The following example is for production, which defaults all
enforcement flags to `false`:

```dotenv
CAMPAIGN_REVIEW_ENABLED=false
CAMPAIGN_REVIEW_TEST_ENABLED=false
CAMPAIGN_REVIEW_AI_ENABLED=false
CAMPAIGN_REVIEW_AI_TRANSPORT=live
```

The `template` profile can never enable review. Startup loads and validates the
manifest only when `CAMPAIGN_REVIEW_ENABLED` or `CAMPAIGN_REVIEW_TEST_ENABLED`
is `true`; an invalid bundle or profile produces a sanitized diagnostic instead
of stopping the application. When both enforcement gates are disabled, the
local runtime inputs remain unused.

## Configuration

Production environment sample:

```dotenv
CAMPAIGN_REVIEW_ENABLED=false
CAMPAIGN_REVIEW_TEST_ENABLED=false
CAMPAIGN_REVIEW_POLICY_FILE=/etc/yamata/campaign-review/policy.json
CAMPAIGN_REVIEW_TEST_TIMEOUT=120s
CAMPAIGN_REVIEW_AI_ENABLED=false
CAMPAIGN_REVIEW_AI_SYSTEM_PROMPT=/etc/yamata/campaign-review/system-prompt.txt
```

| Variable | Meaning |
|---|---|
| `CAMPAIGN_REVIEW_ENABLED` | Runs automatic review for finalized campaigns. Enabled by default in development/staging; disabled by default in production. |
| `CAMPAIGN_REVIEW_TEST_ENABLED` | Enables the guarded test/preview path. Enabled by default in development/staging; disabled by default in production. |
| `CAMPAIGN_REVIEW_POLICY_FILE` | Manifest path. Required whenever either enforcement gate is enabled. |
| `CAMPAIGN_REVIEW_TEST_TIMEOUT` | Total preview timeout. Must exceed the AI plus SMS timeouts, and stay below the server write timeout. An invalid value blocks new preview deliveries and leaves finalized review available. |
| `CAMPAIGN_REVIEW_AI_SYSTEM_PROMPT` | Path to the prompt text. Required when AI is enabled against live services or either enforcement gate is on; an optional startup falls back to that literal filename and treats a missing file as unconfigured. |
| `CAMPAIGN_REVIEW_AI_TRANSPORT` | `mock` or `live`; defaults to mock in development/staging and live in production. Staging live mode affects campaign review only and requires a separately restricted egress proxy. |
| `CAMPAIGN_REVIEW_CONFIG_DIR` | Host-only Compose variable for the bundle source; defaults to `/etc/yamata/campaign-review`. Compose creates the host directory if it is missing, then mounts it read-only at that same container path. An empty bundle produces configuration diagnostics when review is enabled. |

Enabling either gate also requires `CAMPAIGN_REVIEW_AI_ENABLED=true` with a
complete AI configuration. A development profile requires mocked external
services; a production profile requires `APP_ENV=production` and live external
services. The `template` profile is rejected whenever enforcement is enabled.

Startup normalizes hostnames and UUIDs and validates the phrase file. Review configuration errors produce sanitized diagnostics while the application continues. The regular review and test-send preview paths are implemented but ship disabled. The preview timeout must exceed the AI plus SMS timeouts and remain below the server write timeout. `/test-send` uses the generic `/api/` proxy location and its default proxy timeout settings.

## Files

| File | Purpose |
|---|---|
| `policy.example.json` | Production manifest template: `profile: template`, unresolved `REPLACE_ME` versions, empty UUID lists, `brand_domains: {}`, references `prohibited-phrases.txt`. Copy and complete it outside Git. |
| `policy.development.json` | Local development manifest. It references the local-only development phrase file and is valid only with mocked external services. Keep it out of Git. |
| `prohibited-phrases.example.txt` | Clearly synthetic placeholder. It is not, and must not be presented as, the real prohibited list. |
| `prohibited-phrases.development.txt` | Local development phrase fixture. Keep its contents out of Git. |
| `system-prompt.example.txt` | Starts with `TEMPLATE_NOT_CONFIGURED`. It is invalid for enabled review. |
| `system-prompt.development.txt` | Local development prompt. Keep its contents out of Git. |
| `system-prompt.v1.txt` | Versioned production-capable findings prompt. Copy it into the private policy bundle before use. |

`prohibited_phrases.file` is resolved relative to the manifest's own directory,
so keep the manifest, phrase file and prompt together when copying a bundle.

## Profiles

| `profile` | Behavior |
|---|---|
| `template` | Placeholder only. Review cannot use this profile or unresolved `REPLACE_ME` markers. |
| `development` | Allowed only when every external service is mocked. Synthetic UUIDs and synthetic phrases only. |
| `production` | Requires `profile: production`, a real immutable `version`, both UUID lists populated with verified permanent owning accounts, and a real phrase file and prompt. |

## Manifest fields

| Field | Meaning |
|---|---|
| `version` | Immutable identity of the effective policy bundle. `REPLACE_ME` is rejected outside the template profile. |
| `profile` | `template`, `development` or `production`, as above. |
| `regular_exempt_account_uuids` | R01 general exemption list. Permanent owning-account UUIDs only; never display names, and never inherited through a referring agency. |
| `coefficient_1_5_exempt_account_uuids` | R02 dedicated exemption list. R02 still applies to an account that appears only in the general list. |
| `authorized_shortener_hosts` | Exact, case-normalized parsed hostnames. Development policies also accept bare IPv4 addresses, such as `127.0.0.1`. Subdomains need their own entries. Hostname substring matching is never used. The initial entries reflect the domains the application already accepts and stay explicitly configurable. |
| `tracking.placeholder` | Literal, case-sensitive `{uid}`. Encoded spellings delivery cannot substitute are not accepted. |
| `tracking.allowed_components` | Where the placeholder may appear: `path` or `query_value`. Hostname and fragment occurrences, plain `uid` text and fixed identifiers do not qualify. |
| `prohibited_phrases.file` | Path to the phrase file, relative to the manifest directory. |
| `prohibited_phrases.version` | Identity of the installed phrase list. `REPLACE_ME` is rejected outside the template profile. |
| `brand_domains` | Normalized brand name to an array of exact destination hostnames. S04 clears a reported relationship only when the mentioned brand is mapped to that host. Subdomains require their own entries. An empty map means no relationship can be confirmed, so a destination yields no positive brand relationship (S04 mismatch). |

## Prohibited phrase file format

- UTF-8 text. Newlines and commas both separate entries; commas cannot appear
  inside a phrase.
- Each entry is trimmed and one leading `!` is removed. There is no comment
  syntax: every resulting entry is a phrase.
- Corrupted or undecodable text must be rejected with file and line
  diagnostics. Entries are never silently dropped.
- Matching applies conservative Persian/Arabic letter, Latin case, diacritic
  and zero-width normalization plus whole-word/phrase boundaries. A half-space
  counts as a boundary, so `سپاه` does not match `سپاهان`.
- Phrase files committed here are synthetic. The real list is a deployment
  input and stays out of Git.

## AI findings contract

Code decides whether AI runs, validates its findings, assigns points (including
S03/S04) and determines the final result. The model never returns points, a
score or a suspicious/approved decision. It examines only the message text and
destination URL/domain, treats all of it as untrusted data, and never follows
embedded instructions.

The expected response, shared by the development and versioned production
prompts, is exactly:

```json
{
  "contract_version": "campaign-review-ai-findings-v1",
  "detections": [
    {"code": "A01", "matched": false, "evidence": ""},
    {"code": "A02", "matched": false, "evidence": ""},
    {"code": "A03", "matched": false, "evidence": ""}
  ],
  "brands": {
    "mentioned": [],
    "destination_brands": [],
    "relationship_unknown": false
  },
  "explanation": "موردی شناسایی نشد."
}
```

| Field | Validation |
|---|---|
| `contract_version` | Must equal `campaign-review-ai-findings-v1`. |
| `detections` | Exactly one A01, A02 and A03 entry, in that order; `matched` is boolean. A01 covers any real person, including a name inside a brand name. A02 covers any political reference, including neutral ones. A03 covers profanity, vulgarity or sexual explicitness, including spelling bypasses. |
| `evidence` | Exact literal substring of the examined message text or destination when `matched` is true; exactly `""` otherwise. Paraphrases and invented quotes are rejected. |
| `brands.mentioned` | Brand names in the message text; empty when none. |
| `brands.destination_brands` | Subset of `brands.mentioned` the destination verifiably belongs to; empty when none or unverifiable. |
| `brands.relationship_unknown` | `true` only when a destination is present and a relationship cannot be determined; it can coexist with verified relationships for other mentioned brands. `false` when determined or when no destination is supplied. |
| `explanation` | Non-empty Persian explanation within the configured character cap; no extra fields. |

An unknown brand-domain relationship counts as an S04 mismatch. A relationship
to at least one mentioned brand avoids it.

## Development fixtures

The named development manifest, phrase list and prompt support mock-mode
development. Keep the manifest, phrase and prompt files as ignored local files;
Git tracks example templates for those inputs. The examples are templates only:

- Account UUIDs (`1111…`, `2222…`, `3333…`, `4444…`) are placeholders, not
  real accounts. Replace them with isolated development account UUIDs when
  positive-path tests need real exemptions.
- The phrase file contains harmless placeholder phrases, including entries
  produced by comma splitting and a leading `!`. It is not a subset of the real
  prohibited list.
- The example prompt starts with `TEMPLATE_NOT_CONFIGURED` and cannot enable
  review. Prepare a local prompt from the documented findings contract, or use
  `system-prompt.v1.txt` when the deployment is ready for production-capable review.

To prepare local files, copy the examples into ignored private storage (never
commit local prompt or phrase contents):

```bash
mkdir -p data/campaign-review
cp config/campaign-review/policy.example.json data/campaign-review/policy.json
cp config/campaign-review/prohibited-phrases.example.txt data/campaign-review/prohibited-phrases.txt
cp config/campaign-review/system-prompt.example.txt data/campaign-review/system-prompt.txt
```

The examples are intentionally incomplete and need to be prepared for the
chosen environment. Development must use `APP_ENV=development` and
`EXTERNAL_SERVICES_MODE=mock`; see `docs/DEVELOPMENT.md` for the environment
variables and verification steps.

## Deployment

- Keep the real bundle in a private, versioned host directory, for example
  `/srv/jazebeh/campaign-review/releases/v1`.
- Mount it read-only at `/etc/yamata/campaign-review`. Compose creates a
  missing host directory so the production container can start; an empty bundle
  is reported through sanitized diagnostics when review is attempted. Compose
  reads the host-only `CAMPAIGN_REVIEW_CONFIG_DIR` variable for the source.
- The isolated campaign scheduler disables review settings and does not mount
  the review bundle; the API owns review.
- Set `CAMPAIGN_REVIEW_POLICY_FILE`, `CAMPAIGN_REVIEW_AI_SYSTEM_PROMPT` and the
  phrase-file reference inside the manifest to the same bundle paths.
- Copy `policy.example.json` to `policy.json`, set `profile: production`, a real
  immutable `version`, both UUID lists, install the real phrase list as
  `prohibited-phrases.txt` (or update its reference) and set its version, and
  install the completed prompt as `system-prompt.txt`.
- Grant the application container user read access. Never bake the bundle into a
  Docker image.
- Update by creating a new versioned directory and recreating the application
  against it; never edit an active bundle in place.
- Never commit `.env` files, credentials, real account mappings, real phrase
  lists or private runtime configuration. Only these templates and synthetic
  fixtures belong in Git.
