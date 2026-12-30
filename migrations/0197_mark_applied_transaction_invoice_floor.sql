-- Enforce the floor after 0187 without changing issued numbers or sequence position.
BEGIN;
SELECT pg_advisory_xact_lock(741852963);
DO $$
BEGIN
    IF (SELECT last_value FROM transaction_invoice_number_seq) < 999 THEN
        RAISE EXCEPTION 'Invoice sequence is below the 0187 floor; verify migration history';
    END IF;
    ALTER SEQUENCE transaction_invoice_number_seq MINVALUE 999 START WITH 1000;
END
$$;
COMMIT;
