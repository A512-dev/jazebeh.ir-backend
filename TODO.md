Run gentime.py which generates something like this:
025-12-19 09:01:28
2025-12-19 14:21:51
2025-12-19 15:50:00
2025-12-19 17:27:59
2025-12-19 18:56:50
....
Then run git diff --cached for recommending git commit message per file separately in logiccal order.
Output each commit message in following format so that i can easily copy paste:
git commit --date="<date from output of that file>" <file_path> --m "<commit message>"

-------------

Jwt ttls must be read from config.
Exclude sensitive files from react docker app.
Test deploy-beta.
Upon 401 on protected apis, redirect to login page (remove local storage access tokens too).
Makefile
Not all env vars are used in main app.
SEO: robots.txt, favicon, etc
Tate limit is inconsistent in docker/nginx, scripts/ and fiber code.
    Also other configs of nginx like nopush.
Optimize docker/nginx configs.
Install Git, Docker (add user to docker group), cron, acme.sh

# Option 1: Temporary fix
sudo sysctl vm.overcommit_memory=1

# Option 2: Permanent fix (add to /etc/sysctl.conf)
echo "vm.overcommit_memory = 1" | sudo tee -a /etc/sysctl.conf
sudo sysctl -p

10-listen-on-ipv6-by-default.sh: info: can not modify /etc/nginx/conf.d/default.conf (read-only file system?

------------

provider.GetDeposits might return duplicate messages
auto verify of crypto payments
env vars in docker .env
check user deposited enough coins
what happens in case of multiple deposit
test oxapay api calls
// Not using polling for now; Oxapay supports callbacks and history endpoints
func (c *OxapayClient) GetDeposits(ctx context.Context, providerRequestID string) ([]DepositInfo, error) {
	return nil, errors.New("oxapay: GetDeposits not implemented; use webhook or history endpoint mapping")
}

func (c *OxapayClient) VerifyTx(ctx context.Context, txHash string) (*DepositInfo, error) {
	return nil, errors.New("oxapay: VerifyTx not implemented; use webhook or history endpoint mapping")
}

quote by TMN, callback from oxapay
double spend problem at f.creditOnConfirmed


segment and subsegment to level 1 level 2 level 3 inside (double check callers)
  GetCampaignResponse
  AdminGetCampaignResponse
  BotGetCampaignResponse
proper error handling in campaign_handler.go


Webhook integration, lock on sequential uids, default schema for campaigns features, What if available audience is less than user selected num audience? What if sent less than available audience?
QA sheets (local, drive), setup Alireza system for front end development
summary API called twice, 401 loop on api (fetch phone numbers), display click rate to user, fix Alireza apis,
Fix generated excel missing sheet


fix jaz sms reporting
refactor front end

https://app.oxapay.com/merchant-service
https://docs.oxapay.com/webhook
- Admin permission hardening (open items)
  - Add MFA to admin login flow (TOTP/SMS/Email OTP) after captcha/password; store per-admin MFA secret/status; enforce on login.
  - Add step-up MFA for high-risk actions (payment:*, platform-base-price:create, acl:approve, audit exports) requiring fresh MFA within N minutes.
  - Shorten admin access-token TTL; rotate refresh-token secrets regularly and revoke on ACL change or password change.
  - Require dual approval for superadmin grants or restrict acl:approve for superadmin role changes to designated approvers.
  - Provide UI/CRUD to assign roles/overrides plus read-only audit trail of ACL changes (API exists; UI missing).
  - Implement step-up guard details: define HighRiskPermissions set (payment:*, platform-base-price:create, acl:approve, audit export); extend AdminAuthorize to enforce recent-MFA flag (else 403 MFA_REQUIRED); persist last_admin_mfa_at with short TTL (10–15 min); ensure login MFA flow sets the flag and re-prompts when expired.
- Auditing & observability gaps
  - Emit audit events for permission checks (success/failure with admin_id, permission key, target route/resource).
  - Add monitoring/dashboard/alerts for permission-deny spikes to catch misconfigurations.
- Testing & safety rails
  - Add unit tests that walk RoutePermissionRegistry vs router to ensure all admin routes are mapped and guarded.
  - Dry-run mode in lower envs to log routes missing permission mappings when new endpoints are added.
  - Periodic “effective ACL” report per admin to detect privilege creep (roles + allows/denies + derived permissions).
- Migration path
  - Start with role-based enforcement; then add per-admin allow/deny overrides (keep report-only toggle to ease rollout).
  - Backfill permission map for existing routes and run in “report-only” mode to surface gaps before strict enforcement.

## Arshia

### Scheduled SMS line access

- [ ] If needed, check that the campaign owner still has access to the selected
  active line before scheduled SMS dispatch. This would prevent sends after an
  assignment is revoked or a line is deactivated.

### Transaction invoice refactoring

- [ ] Move the transaction invoice repository interface from `repository/interfaces.go`
  into the transaction invoice repository file.
- [ ] Move transaction invoice and transaction flows out of the payment flow into
  their own dedicated flows.
- [ ] Define invoice PDF locks in `repository/` instead of the services folder.
- [ ] Review the bidirectional transaction, deposit receipt, and invoice lookup
  dependencies. Resolving the links repeatedly on both list paths can become
  expensive and creates a risk of circular calls and inconsistent results as
  the flows evolve. Evaluate storing the corresponding identifiers when a
  receipt is approved or an invoice is attached, with a single authoritative
  relationship, consistent updates on invoice deletion or detachment, and
  historical backfill where needed. Measure query counts and latency.
  Migration 0193 now persists the receipt-to-transaction link and backfills
  historical links. Both list paths use indexed stored relationships; continue
  reviewing broader transaction/invoice flow coupling and query latency.

### Transaction invoice PDF sandbox

- Restore Chromium sandbox isolation for invoice PDF rendering. The current
  renderer uses `--no-sandbox` and runs in the API container, so browser
  processes share its access to environment variables and mounted files.
- Evaluate a private renderer container or a narrower host and seccomp policy
  that permits Chromium's sandbox without granting broad `SYS_ADMIN` access
  to the API container. Verify Persian PDF output and the full download flow
  under the selected deployment settings.

### Campaign-tag ATR optimization

- [x] Group eligible recipients once by campaign, tag and phase, then sum
  action and eligible delivery counts for the campaign, tag, campaign-tag
  and bundle reports. Preserve zero counts and null rates for empty
  populations and tags with no test deliveries.
- [x] Compare old and new results in both directions with `EXCEPT ALL` on
  development data, integration fixtures and synthetic data. Verify file
  deletion and rollback. See [0210 ATR query optimization](docs/changes/0210-atr-query-optimization.md).
- [ ] Measure bundle-row lock duration under concurrent action-file refreshes
  on representative large bundles.

## High priority

- [ ] Fix standalone SMS acknowledgement transaction completion in `repository/sent_sms_repository.go`. The deferred handler checks the transaction-opening error instead of the returned update error and discards commit errors. Verify rollback after client-side and database failures, commit-error propagation, and preservation of caller-owned transaction behavior. See [query audit](docs/changes/0215-query-performance-audit.md).

- [ ] Optimize Smart Targeting audience capacity calculations at 20M+ profiles.
  Measure tag selectivity, index coverage, anti-joins, repeated filtering and
  percentile sorts while preserving the exact eligible population and counts.
- [ ] Reduce shared bundle lock duration during capacity calculation. Investigate
  optimistic calculation followed by locked revalidation of all eligibility and
  allocation inputs, retrying on changes. Verify concurrent finalization,
  reservations, cancellation, profile/tag edits and exclusions, and measure
  same-bundle lock waits. See [0223 capacity lock investigation](docs/changes/0223-capacity-bundle-lock-investigation.md).
