# 03 Transaction invoice models and repositories

Commit 2: `Add transaction invoice models and repositories`.

## Data structure and persistence

Add structured invoice headers and ordered items within the existing `models`, `repository`, and `app/dto` packages. The public association uses a transaction UUID; persistence resolves and stores its numeric transaction ID. Invoice persistence does not change customer identity or financial transaction values.

- `models/transaction_invoice.go` stores nullable saved seller, buyer, bank, date, and money fields. Money uses signed whole-toman `*int64`; quantities use decimal strings backed by PostgreSQL `NUMERIC`.
- `app/dto/transaction_invoice_dto.go` defines create/update/response shapes and `Optional[T]`, distinguishing omission, null, zero, empty text, and empty arrays. The final item input is editable `total`; `line_total` and subtotal are server-calculated.
- `repository/interfaces.go` and `repository/transaction_invoice_repository.go` add atomic creation, active lookup with position-ordered items, content updates, optional item replacement, and soft deletion. Calls honor the active repository transaction context.
- `repository/transaction_repository.go` adds the update lock helper. The customer shared-lock helper belongs to the later customer download commit.

Omitted item arrays retain existing rows and IDs; explicit arrays replace the collection in one transaction. Invoice number and transaction association cannot be changed through updates. Soft deletion retains the old invoice number and items while permitting a replacement active invoice.

## Migrations

Include the existing up/down files for 0178, 0179, and 0180, their ordered manifest entries, and the corresponding schema reference in `migrations/README.md`.

| Migration | Effect |
|---|---|
| 0178 | Add global invoice sequence, invoice headers, ordered items, foreign keys, and partial uniqueness for one active invoice per transaction. |
| 0179 | Prepare the `admin_detach_invoice_from_transaction` audit enum value used by the admin API commit. Its rollback is intentionally a no-op. |
| 0180 | Add editable item `total`; backfill it from saved line total plus discount, preserving existing net amounts. BIGINT overflow aborts the migration atomically. |

Keep all SQL files and filenames unchanged. The schema commit applies 0178–0180 in order rather than publishing an intermediate shape with obsolete calculation semantics. The production filename tracker must not advance past a migration that a later commit would introduce. Dropping the invoice tables on rollback destroys invoice data; normal soft deletion does not recycle numbers. Seller and buyer economic-number fields are intentionally excluded.

## Recorded verification

Earlier notes record passing model/repository tests and vet, optional-field tests, migration registrations, and Graphify refresh. Temporary-schema PostgreSQL checks verified 0178 up/down, active uniqueness, replacement after soft deletion, increasing invoice numbers, exact numeric quantities, signed amounts, and default units/prices. Later invoice integration fixtures also apply 0180.

Include `app/dto/transaction_invoice_dto_test.go` and `repository/transaction_invoice_lock_test.go` assertions available at this stage. These results predate regrouping; rerun the relevant checks and isolated migration validation for the constructed commit.

## Verification on the regrouped branch

`go build ./...` and `go test ./models ./repository ./app/dto -count=1` passed. Both manifests were checked against all migration files: 180 up and 177 down entries, each present exactly once. PostgreSQL behavior is checked later with the complete integration fixtures.
