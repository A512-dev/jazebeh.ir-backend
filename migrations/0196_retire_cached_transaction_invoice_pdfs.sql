-- Invoice number changes in 0187 bypassed normal PDF revision invalidation.
-- Retire pre-existing derived cache entries, including in-flight old renders.
-- Downloads regenerate from the current invoice; cleanup removes files safely.
UPDATE transaction_invoice_pdfs
SET status = 'delete_pending', updated_at = CURRENT_TIMESTAMP
WHERE status IN ('staging', 'ready');
