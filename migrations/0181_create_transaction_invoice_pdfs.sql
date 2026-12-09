-- Migration: 0181_create_transaction_invoice_pdfs.sql
-- Description: Track privately stored rendered transaction invoice PDFs.

BEGIN;

CREATE TABLE transaction_invoice_pdfs (
    id UUID PRIMARY KEY,
    invoice_id BIGINT NOT NULL,
    revision_digest CHAR(64) NOT NULL,
    relative_file_path TEXT NOT NULL,
    file_sha256 CHAR(64),
    status VARCHAR(20) NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,

    CONSTRAINT ck_transaction_invoice_pdfs_status
        CHECK (status IN ('staging', 'ready', 'delete_pending'))
);

CREATE UNIQUE INDEX uk_transaction_invoice_pdfs_live_revision
    ON transaction_invoice_pdfs (invoice_id, revision_digest)
    WHERE status IN ('staging', 'ready');

CREATE INDEX idx_transaction_invoice_pdfs_cleanup
    ON transaction_invoice_pdfs (status, updated_at);

COMMIT;
