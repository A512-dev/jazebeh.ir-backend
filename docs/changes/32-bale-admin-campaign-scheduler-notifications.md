# 32. Bale admin notification changes

This document records the implementation in order. Earlier sections describe the behavior at that point in the work; later sections describe subsequent changes.

## Initial campaign scheduler implementation

The four campaign schedulers (SMS, Bale, Rubika, and Splus) now send their
best-effort `notifyAdmin` alerts to a configured Bale group through the Bot API
`sendMessage` endpoint instead of admin SMS. A new `services.BaleAdminNotifier`
performs one JSON send per alert, honors the configured timeout, and rejects
empty or over-4,096-character messages. Failures are logged without exposing
the bot token and never stop campaign execution.

New configuration is kept separate from the existing `BALE_*` Safir/Najva
campaign messaging: `BALE_ADMIN_ENABLED` (default `false`),
`BALE_ADMIN_BOT_TOKEN`, `BALE_ADMIN_CHAT_ID`, `BALE_ADMIN_BASE_URL` (default
`https://tapi.bale.ai`), and `BALE_ADMIN_TIMEOUT` (default `10s`). A
development/staging-only `BALE_ADMIN_FORCE_LIVE` flag lets the notifier send
real messages while the rest of the app remains mocked; it must never be set in
production.

A shared `scheduler.AdminNotifier` interface and `notifyAdminAsync` helper start
each send asynchronously with a bounded context. `NotificationSender`,
`notificationService`, and `AdminConfig` remain in place for the SMS paths that
still use them: audience-shortfall warnings, campaign-monitor warnings, and
Payam/Candoo balance alerts are unchanged.

Tests cover the notifier request path, response handling, timeouts, message
validation, mock/disabled modes, and token redaction, plus scheduler-helper
asynchronous delivery and routing.

## 33. Share the Bale admin notifier

- Added a shared admin notifier interface and helpers for synchronous delivery and bounded asynchronous delivery.
- Missing or disabled delivery reports the existing unavailable error; enabled mock delivery remains simulated.
- Asynchronous failure logs omit potentially sensitive error details.

## 34. Wire Bale notifications into business flows

- Constructed the shared mock-aware Bale notifier in application setup and passed it explicitly to the affected business flows, including the automatic campaign-review approver.
- Kept existing SMS delivery behavior while preparing the later notification migration.
- The later migration will retain deposit-reviewer SMS and campaign approval, rejection, and cancellation SMS alongside Bale alerts.

## 35. Route audience shortfall alerts to Bale

- Send one asynchronous Bale group message when a campaign has fewer eligible audiences than requested; notification failures do not stop partial execution.
- Use the shared admin notifier directly in campaign schedulers and remove their unused SMS and admin-mobile dependencies.
- Reuse the application-level Bale notifier for campaign schedulers.

## 36. Route scheduler monitoring alerts to Bale

- Campaign delivery and click-integrity monitors synchronously send one Bale group alert per batch. Unavailable delivery remains unsent, and uncertain outcomes require manual reconciliation.
- Payam and Candoo balance monitors synchronously send Bale warnings without requiring admin phone numbers. Failed sends leave the warning schedule unchanged for a later balance check.
- Removed the obsolete scheduler SMS notification interface and documented the updated scheduler delivery behavior.

## 37. Add Bale notifications to business flows

- Route ticket, platform-settings, missing segment-price, and new verified-user admin alerts to the Bale group. Signup and login send new verified-user alerts in the background after their transactions commit.
- Send new-ticket and customer-reply alerts in the background after saving so the ticket response can return while Bale delivery is pending.
- Add independent Bale alerts for campaign submission, rejection, and cancellation while retaining existing admin and customer SMS.
- Send Bale alerts for deposit receipt submissions and invoice issuance requests while retaining deposit-reviewer SMS. Invoice request failure and rate-limit cleanup continue to follow the synchronous reviewer SMS result.
- Automatic campaign approval is handled separately in the next step.

## 38. Add Bale automatic-approval notifications

- Send automatic campaign-approval alerts to the Bale admin group in the background, while preserving customer and admin SMS.
- Reuse the existing notification ledger with recipient `bale`, independently from phone-number claims. Existing claims suppress duplicate attempts; no schema change is needed.
- Disabled Bale delivery creates no claim. After a claim, successful and failed sends use the existing outcome states, with `BALE_SEND_FAILED` on failure. Mock sends count as accepted, not proof of receipt.

## 39. Document Bale admin notification delivery

- Documented the event-by-event delivery matrix, including retained campaign and deposit-reviewer SMS.
- Clarified invoice request failure handling, monitoring and balance retry behavior, the existing automatic-approval ledger, and disabled and mock delivery.
- Updated development, staging, and template comments to describe the notifier's application-wide scope.
