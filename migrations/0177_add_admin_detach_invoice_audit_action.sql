-- Add the audit action before deploying code that detaches uploaded invoices.
ALTER TYPE audit_action_enum ADD VALUE IF NOT EXISTS 'admin_detach_invoice_from_transaction';
