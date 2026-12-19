-- Customer-scoped line-number access assignments. The migration backfills every
-- existing customer/line pair (including inactive lines) up to a fixed ID
-- cutoff. Customers and line numbers created concurrently or afterwards are not
-- auto-assigned and must be assigned explicitly.

BEGIN;

CREATE TABLE IF NOT EXISTS customer_line_numbers (
    id BIGSERIAL PRIMARY KEY,
    customer_id INTEGER NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    line_number_id INTEGER NOT NULL REFERENCES line_numbers(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT uk_customer_line_numbers_customer_line UNIQUE (customer_id, line_number_id)
);

CREATE INDEX IF NOT EXISTS idx_customer_line_numbers_line_number_id
    ON customer_line_numbers(line_number_id);

COMMENT ON TABLE customer_line_numbers IS
    'Line numbers that a customer may select and send campaigns with';

DO $$
DECLARE
    customer_cutoff INTEGER;
    line_number_cutoff INTEGER;
BEGIN
    SELECT COALESCE(MAX(id), 0) INTO customer_cutoff FROM customers;
    SELECT COALESCE(MAX(id), 0) INTO line_number_cutoff FROM line_numbers;

    INSERT INTO customer_line_numbers (customer_id, line_number_id)
    SELECT c.id, l.id
    FROM customers c
    CROSS JOIN line_numbers l
    WHERE c.id <= customer_cutoff
      AND l.id <= line_number_cutoff
    ON CONFLICT (customer_id, line_number_id) DO NOTHING;
END
$$;

COMMIT;