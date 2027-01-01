# Admin transaction invoice number editing

The admin transaction invoice API accepts an optional `invoice_number` on
create and allows `invoice_date` and `invoice_number` to be changed on update.
Omitting the number on create allocates one automatically, starting at 1000 or
above and advancing past existing numbers. The response from create and update
contains the saved invoice and its final number.

`PUT /api/v1/admin/payments/transaction-invoices/{transaction_uuid}` continues
to update the existing invoice row, preserving its internal ID and references.
The database unique constraint protects numbers across active and deleted
invoices. Number allocation and manual number changes are serialized, and the
sequence is synchronized above stored numbers.

Invalid, zero, null, or out-of-range invoice numbers return HTTP 400 with
`TRANSACTION_INVOICE_INVALID`. A number already assigned to another invoice
returns HTTP 409 with `TRANSACTION_INVOICE_NUMBER_CONFLICT`. Existing transaction
or invoice conflicts continue to use HTTP 409; missing records return HTTP 404.

Migration `0187_raise_transaction_invoice_number_floor.sql` adds 1000 to every
existing invoice number in place, including soft-deleted invoices, without
changing invoice IDs. It then raises the sequence to the shifted maximum or 999,
whichever is greater. Its rollback is a no-op because renumbered invoices may
already have been issued externally.

Content-only edits bypass number allocation. At BIGINT exhaustion, automatic creation selects the first unused display number at or above 1000 under the allocation lock. Soft-deleted invoices continue to reserve their numbers.
