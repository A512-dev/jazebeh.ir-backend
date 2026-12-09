-- Migration: 0178_create_transaction_invoices.sql
-- Description: Add editable transaction invoices and ordered line items.

BEGIN;

CREATE SEQUENCE transaction_invoice_number_seq
    AS BIGINT
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    NO CYCLE;

CREATE TABLE transaction_invoices (
    id BIGSERIAL PRIMARY KEY,
    invoice_number BIGINT NOT NULL DEFAULT nextval('transaction_invoice_number_seq'),
    transaction_id BIGINT NOT NULL,
    invoice_date VARCHAR(10),

    seller_name VARCHAR(255),
    seller_national_id VARCHAR(32),
    seller_registration_number VARCHAR(64),
    -- seller_economic_number VARCHAR(64), not needed for now
    seller_postal_code VARCHAR(32),
    seller_website TEXT,
    seller_address TEXT,

    buyer_name VARCHAR(255),
    buyer_national_id VARCHAR(32),
    -- buyer_economic_number VARCHAR(64), not needed for now
    buyer_phone VARCHAR(32),
    buyer_postal_code VARCHAR(32),
    buyer_address TEXT,

    bank_name VARCHAR(255),
    iban VARCHAR(64),     -- international bank account number
    account_number VARCHAR(64),
    account_holder VARCHAR(255),
    service_subtotal BIGINT,
    tax BIGINT,
    charges BIGINT,
    payable_total BIGINT,

    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at TIMESTAMP WITH TIME ZONE,

    CONSTRAINT fk_transaction_invoices_transaction_id
        FOREIGN KEY (transaction_id) REFERENCES transactions(id) ON DELETE RESTRICT,
    CONSTRAINT uk_transaction_invoices_invoice_number UNIQUE (invoice_number)
);

ALTER SEQUENCE transaction_invoice_number_seq
    OWNED BY transaction_invoices.invoice_number;

CREATE INDEX idx_transaction_invoices_transaction_id
    ON transaction_invoices(transaction_id);

CREATE INDEX idx_transaction_invoices_deleted_at
    ON transaction_invoices(deleted_at);

CREATE UNIQUE INDEX uk_transaction_invoices_active_transaction_id
    ON transaction_invoices(transaction_id)
    WHERE deleted_at IS NULL;

CREATE TABLE transaction_invoice_items (
    id BIGSERIAL PRIMARY KEY,
    invoice_id BIGINT NOT NULL,
    position INTEGER NOT NULL,
    service_code VARCHAR(255),
    description TEXT,
    unit VARCHAR(64) DEFAULT 'unit',
    quantity NUMERIC,
    unit_price BIGINT DEFAULT 1000000, -- 1 mil toman
    discount_amount BIGINT,
    line_total BIGINT, -- entered by the admin; quantity and unit price are informational

    CONSTRAINT fk_transaction_invoice_items_invoice_id
        FOREIGN KEY (invoice_id) REFERENCES transaction_invoices(id) ON DELETE CASCADE,
    CONSTRAINT uk_transaction_invoice_items_invoice_position
        UNIQUE (invoice_id, position),
    CONSTRAINT ck_transaction_invoice_items_position_positive
        CHECK (position > 0)
);

CREATE INDEX idx_transaction_invoice_items_invoice_id
    ON transaction_invoice_items(invoice_id);

COMMIT;
