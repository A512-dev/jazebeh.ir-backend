# PersiaFava SMS provider

PersiaFava sender lines support REST API key campaign sends, test sends, extended-ID delivery status, and optional balance monitoring. Standard Bundle SMS selection follows the line color. Candoo and Payam behavior is unchanged. Migration 0189 extends provider constraints and allocates persistent six-character request IDs before sending; rollback is guarded while PersiaFava records or intents exist.

A complete response maps IDs to recipients in request order. Invalid, partial, duplicate, or uncertain send responses remain pending and notify administrators without automatic replay. Status checks use the 18-hour final schedule. Balance is interpreted as rials; configure PERSIAFAVA_BALANCE_MONITOR_* thresholds in tomans. The 20 requests/second and 100-message batch defaults are not confirmed vendor limits. Avoid overlapping six-character request IDs from other applications using the same provider account.

## REST contract

The provider base is `https://sms.persiafava.com/webservice/rest/`. Requests use POST form encoding with `api_key`; redirects are not followed. Secrets are not included in URLs.

- `sms_send` receives paired `receiver_number[]` and `note_arr[]` fields, `sender_number`, `request_uniqueid`, `tb_name_in_smsid=ok`, `date=0`, `flash=no`, `onlysend=no`, and `show_faktor=no`. A successful `result` contains a `list` of message IDs in recipient order. The scheduler validates the complete list before associating IDs with tracking IDs.
- `sms_deliver_tb_name_in_smsid` receives `smsid[]` extended IDs and returns a `list` object mapping each ID to a delivery code. Ordinary `sms_deliver` is implemented for callers that supply `dargah` but is not used by scheduled status checks.
- `user_info` returns account balance in `list.cash` as a decimal string in rials.

Status `1` is successful; `2,3,5,9,11,12,13,14,16` are unsuccessful; `-1,0,4,8,10,17` and unmapped statuses remain pending. Send responses and status payloads are retained through the existing audit and status-job facilities.

Six-character uppercase base-36 request IDs are persisted with ordered tracking IDs before dispatch. Database sequence values are never deliberately reused, including after a transaction rollback. Keep the sequence and intent table through backups and restores and avoid collisions with external applications using the same provider account. An ambiguous send must not be replayed automatically; manual recovery scripts reject PersiaFava.
