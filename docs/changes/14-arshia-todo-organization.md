# 14 Arshia transaction invoice refactoring TODOs

Added three unchecked tasks under Arshia in `TODO.md`:

- Move the transaction invoice repository interface from `repository/interfaces.go`
  into the transaction invoice repository file.
- Move transaction invoice and transaction flows out of the payment flow into
  their own dedicated flows.
- Move invoice PDF lock definitions from the services folder into `repository/`.

This update records future work; it changes no application code. The existing
invoice PDF sandbox tasks remain in place.

Validation: reviewed the TODO entries and ran `git diff --check`. No application
tests are needed for this documentation-only change.
