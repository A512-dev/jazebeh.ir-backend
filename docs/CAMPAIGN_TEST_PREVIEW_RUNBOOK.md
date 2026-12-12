# Campaign test-send preview recovery runbook

Use this runbook only when `CAMPAIGN_REVIEW_TEST_ENABLED=true` and a
single-number `/api/v1/campaigns/:uuid/test-send` request is stuck, uncertain
or reported as already-claimed. It does not apply to regular campaign reviews,
campaign status, approval progress or the notification ledger.

The authoritative state is one row in `campaign_review_preview_attempts`. The
same customer/idempotency-key pair is single use and is never reused for a
different campaign, recipient or campaign specification.

## Safety rules

- Do not set `delivery_state` back to `not_started`; that can send the message a
  second time.
- Do not edit `campaign_id`, `customer_id`, `idempotency_key`,
  `input_fingerprint`, `recipient`, `input_snapshot` or `preparation`.
- Treat `claimed` as possibly contacted. Resolve it by investigation, never by
  resetting it.
- Do not touch `accepted`, `failed` or `uncertain` delivery states.
- Wait at least 15 minutes after `updated_at` before declaring an attempt stale.
  The request budget is at most 300 seconds at the proxy and normally 120
  seconds in the handler.
- Require a change ticket, record the operator and ticket with the query output,
  and keep provider evidence in the ticket. The table has no operator-note
  column, so do not put ticket text or secrets in `technical_error_code`.
- A terminal attempt requires a new idempotency key; the existing customer-wide
  30-second cooldown still applies to the new key.

## Locate the attempt

Load the deployment environment through the supported procedure, then use the
PostgreSQL container and the configured database:

```bash
docker exec -it yamata-postgres-beta \
  psql -X -v ON_ERROR_STOP=1 -U "$DB_USER" -d "$DB_NAME"
```

At the prompt, inspect by attempt id or by customer/key:

```sql
\set attempt_id 12345
SELECT id, campaign_id, customer_id, idempotency_key,
       preparation_state, review_state, final_result, score_complete,
       delivery_state, technical_error_code, created_at, updated_at
FROM campaign_review_preview_attempts
WHERE id = :attempt_id;

-- Or:
\set customer_id 42
\set key 'the-idempotency-key'
SELECT id, campaign_id, customer_id, idempotency_key,
       preparation_state, review_state, final_result, score_complete,
       delivery_state, technical_error_code, created_at, updated_at
FROM campaign_review_preview_attempts
WHERE customer_id = :customer_id AND idempotency_key = :'key';
```

Find stale attempts that may need review:

```sql
SELECT id, campaign_id, customer_id, idempotency_key,
       preparation_state, review_state, final_result, score_complete,
       delivery_state, updated_at
FROM campaign_review_preview_attempts
WHERE (delivery_state = 'claimed'
       AND updated_at < now() - interval '15 minutes')
   OR (delivery_state = 'not_started'
       AND (preparation_state = 'pending'
            OR review_state IN ('pending', 'processing'))
       AND updated_at < now() - interval '15 minutes')
ORDER BY updated_at;
```

## Decide the resolution

| Stored state | Meaning | Safe action |
|---|---|---|
| `delivery_state=accepted` | Provider accepted the message. | No action. A retry returns the stored duplicate. |
| `delivery_state=failed` | The app recorded a definite failure before provider contact. | No action. A retry returns `CAMPAIGN_TEST_SEND_DELIVERY_FAILED`; use a new key for a new attempt. |
| `delivery_state=uncertain` | Provider may have accepted it. | No action. A retry returns `CAMPAIGN_TEST_SEND_DELIVERY_UNCERTAIN`; use a new key only after deciding a duplicate is acceptable. |
| `delivery_state=claimed` | A worker claimed the single-use delivery gate. It may have crashed before or after provider contact. | Check provider logs for the recipient, line number and attempt time. Record `accepted` only if the provider confirms acceptance, `failed` only if the provider confirms no message was accepted, otherwise `uncertain`. |
| `delivery_state=not_started` and review is approved/complete | Delivery was never claimed. | No SQL action. Retrying the same key safely claims delivery once. |
| `delivery_state=not_started` and preparation/review is pending or processing | No provider contact is possible yet. | After 15 minutes with no active request, mark the stalled stages failed so the key is terminal. Use a new key for a new send. |
| `final_result` is not `approved`, or `score_complete` is not true | Review blocked the message. | No action. Correct the content and use a new key; do not override the result. |

## Resolve a claimed delivery

Choose one terminal state based on provider evidence. The `WHERE` guard makes
the update a no-op if another person already resolved it.

```sql
\set attempt_id 12345
BEGIN;
SELECT id, delivery_state, technical_error_code, updated_at
FROM campaign_review_preview_attempts
WHERE id = :attempt_id
FOR UPDATE;

-- Choose exactly one:
UPDATE campaign_review_preview_attempts
SET delivery_state = 'accepted',
    technical_error_code = NULL,
    updated_at = now()
WHERE id = :attempt_id AND delivery_state = 'claimed';

UPDATE campaign_review_preview_attempts
SET delivery_state = 'failed',
    technical_error_code = 'DELIVERY_FAILED_OPERATOR_VERIFIED',
    updated_at = now()
WHERE id = :attempt_id AND delivery_state = 'claimed';

UPDATE campaign_review_preview_attempts
SET delivery_state = 'uncertain',
    technical_error_code = 'DELIVERY_UNCERTAIN_OPERATOR_REVIEWED',
    updated_at = now()
WHERE id = :attempt_id AND delivery_state = 'claimed';

SELECT id, delivery_state, technical_error_code, updated_at
FROM campaign_review_preview_attempts
WHERE id = :attempt_id;
COMMIT;
```

If the provider cannot be checked, or its logs are inconclusive, use
`uncertain`. Never guess `failed` and retry the same key.

## Abandon a stale pre-provider attempt

This is safe only when `delivery_state=not_started`; it records that the claimed
attempt will never reach the provider. It does not enable the same key again.

```sql
\set attempt_id 12345
BEGIN;
SELECT id, preparation_state, review_state, delivery_state, updated_at
FROM campaign_review_preview_attempts
WHERE id = :attempt_id
FOR UPDATE;

UPDATE campaign_review_preview_attempts
SET preparation_state = CASE
        WHEN preparation_state = 'pending' THEN 'failed'
        ELSE preparation_state
    END,
    review_state = 'failed',
    technical_error_code = 'ABANDONED_OPERATOR_REVIEWED',
    updated_at = now()
WHERE id = :attempt_id
  AND delivery_state = 'not_started'
  AND review_state IN ('pending', 'processing');

SELECT id, preparation_state, review_state, delivery_state,
       technical_error_code, updated_at
FROM campaign_review_preview_attempts
WHERE id = :attempt_id;
COMMIT;
```

## Verify and close

1. Retry the same request key once. It must return the terminal stored outcome
   and must not create a provider request.
2. For a new send, use a new key after the customer-wide cooldown; do not delete
   the old row.
3. Record the attempt id, key prefix, terminal state, provider evidence and
   ticket id in the change record.
4. If the same state recurs, stop manual recovery and investigate process
   crashes, database transition errors or provider timeouts before enabling the
   gate for more customers.

