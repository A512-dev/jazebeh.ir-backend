-- See docs/duplicate-campaign-budget-freeze.md for preconditions and invocation.
\set ON_ERROR_STOP on
BEGIN;
CREATE TEMP TABLE freeze_repair_input ON COMMIT DROP AS
SELECT :'campaign_uuid'::uuid AS campaign_uuid, :'keep_id'::bigint AS keep_id,
       :'reverse_id'::bigint AS reverse_id, :'reverse_correlation'::uuid AS reverse_correlation;

DO $$
DECLARE
    args freeze_repair_input%ROWTYPE;
    c campaigns%ROWTYPE;
    original transactions%ROWTYPE;
    duplicate transactions%ROWTYPE;
    current_balance balance_snapshots%ROWTYPE;
    repair_id uuid := gen_random_uuid();
    audit jsonb;
    before_balances jsonb;
    after_balances jsonb;
    corrected_at timestamptz;
    restore_free bigint;
    restore_credit bigint;
BEGIN
    SELECT * INTO STRICT args FROM freeze_repair_input;
    SELECT * INTO STRICT c FROM campaigns WHERE uuid = args.campaign_uuid FOR UPDATE;
    IF c.status <> 'waiting-for-approval' THEN
        RAISE EXCEPTION 'Campaign must still be waiting for approval';
    END IF;
    SELECT * INTO STRICT original FROM transactions WHERE id = args.keep_id;
    PERFORM 1 FROM wallets WHERE id = original.wallet_id AND customer_id = c.customer_id FOR NO KEY UPDATE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'Wallet ownership mismatch';
    END IF;
    SELECT * INTO STRICT duplicate FROM transactions WHERE id = args.reverse_id FOR UPDATE;
    IF duplicate.correlation_id <> args.reverse_correlation OR original.id >= duplicate.id
       OR original.wallet_id <> duplicate.wallet_id OR original.amount <> duplicate.amount
       OR original.currency <> duplicate.currency OR duplicate.amount <= 0
       OR original.correlation_id = duplicate.correlation_id THEN
        RAISE EXCEPTION 'Freeze identities or amounts differ from expected pair';
    END IF;
    -- Only handle a clean pair. Any campaign-linked release, debit, or other
    -- movement requires a separate reconciliation, including soft-deleted rows.
    IF (SELECT count(*) FROM transactions WHERE metadata->>'campaign_id' = c.id::text) <> 2
       OR (SELECT count(*) FROM transactions WHERE id IN (original.id, duplicate.id)
           AND customer_id = c.customer_id AND deleted_at IS NULL
           AND metadata->>'campaign_id' = c.id::text AND type = 'freeze' AND status = 'completed'
           AND metadata->>'source' = 'campaign_update' AND metadata->>'operation' = 'reserve_budget') <> 2 THEN
        RAISE EXCEPTION 'Expected exactly two matching completed campaign freezes';
    END IF;
    IF original.balance_after IS DISTINCT FROM duplicate.balance_before OR EXISTS (
        SELECT 1 FROM transactions t
        CROSS JOIN LATERAL (SELECT
            (t.balance_before->>'free')::bigint - (t.balance_after->>'free')::bigint AS free_used,
            (t.balance_before->>'credit')::bigint - (t.balance_after->>'credit')::bigint AS credit_used
        ) funding
        WHERE t.id IN (original.id, duplicate.id) AND (
            funding.free_used < 0 OR funding.credit_used < 0
            OR funding.free_used + funding.credit_used IS DISTINCT FROM t.amount
            OR (t.balance_after->>'frozen')::bigint - (t.balance_before->>'frozen')::bigint IS DISTINCT FROM t.amount
            OR (t.balance_before - 'free' - 'credit' - 'frozen') <> (t.balance_after - 'free' - 'credit' - 'frozen')
            OR (SELECT count(*) FROM balance_snapshots s WHERE s.wallet_id = t.wallet_id
                AND s.correlation_id = t.correlation_id AND s.customer_id = c.customer_id AND s.deleted_at IS NULL
                AND s.metadata->>'campaign_id' = c.id::text AND s.reason = 'campaign_budget_reserved_waiting_for_approval'
                AND s.free_balance = (t.balance_after->>'free')::bigint
                AND s.credit_balance = (t.balance_after->>'credit')::bigint
                AND s.frozen_balance = (t.balance_after->>'frozen')::bigint) <> 1
        )
    ) THEN
        RAISE EXCEPTION 'Expected consecutive, snapshot-backed freezes with verified free and credit funding';
    END IF;

    SELECT * INTO STRICT current_balance FROM balance_snapshots
    WHERE wallet_id = duplicate.wallet_id AND deleted_at IS NULL ORDER BY created_at DESC, id DESC LIMIT 1;
    corrected_at := clock_timestamp();
    IF current_balance.customer_id <> c.customer_id OR current_balance.created_at >= corrected_at
       OR current_balance.frozen_balance < original.amount + duplicate.amount THEN
        RAISE EXCEPTION 'Current wallet snapshot cannot support the correction';
    END IF;
    before_balances := jsonb_build_object('free', current_balance.free_balance, 'frozen', current_balance.frozen_balance,
        'credit', current_balance.credit_balance, 'locked', current_balance.locked_balance,
        'spent_on_campaign', current_balance.spent_on_campaign, 'agency_share_with_tax', current_balance.agency_share_with_tax,
        'total', current_balance.total_balance);
    restore_free := (duplicate.balance_before->>'free')::bigint - (duplicate.balance_after->>'free')::bigint;
    restore_credit := (duplicate.balance_before->>'credit')::bigint - (duplicate.balance_after->>'credit')::bigint;
    current_balance.free_balance := current_balance.free_balance + restore_free;
    current_balance.credit_balance := current_balance.credit_balance + restore_credit;
    current_balance.frozen_balance := current_balance.frozen_balance - duplicate.amount;
    after_balances := before_balances || jsonb_build_object('free', current_balance.free_balance,
        'credit', current_balance.credit_balance, 'frozen', current_balance.frozen_balance);
    audit := jsonb_build_object('source', 'campaign_freeze_reconciliation', 'operation', 'reverse_duplicate_freeze',
        'campaign_id', c.id, 'retained_transaction_id', original.id, 'reversed_transaction_id', duplicate.id,
        'reversed_correlation_id', duplicate.correlation_id);
    INSERT INTO balance_snapshots (wallet_id, customer_id, correlation_id, free_balance, frozen_balance,
        credit_balance, locked_balance, spent_on_campaign, agency_share_with_tax, total_balance,
        reason, metadata, created_at, updated_at)
    VALUES (duplicate.wallet_id, c.customer_id, repair_id, current_balance.free_balance, current_balance.frozen_balance,
        current_balance.credit_balance, current_balance.locked_balance, current_balance.spent_on_campaign,
        current_balance.agency_share_with_tax, current_balance.total_balance, 'reverse_duplicate_campaign_freeze', audit,
        corrected_at, corrected_at);
    INSERT INTO transactions (wallet_id, customer_id, correlation_id, type, status, amount, currency,
        balance_before, balance_after, metadata, created_at, updated_at)
    VALUES (duplicate.wallet_id, c.customer_id, repair_id, 'unfreeze', 'completed', duplicate.amount, duplicate.currency,
        before_balances, after_balances, audit, corrected_at, corrected_at);
    UPDATE transactions SET status = 'reversed', updated_at = corrected_at WHERE id = duplicate.id;
END;
$$;
COMMIT;
