# Default signup agency discounts to zero

## Change

Signup now creates a non-expiring agency discount with a `0` rate for every
customer who has a referring agency, regardless of the new customer's account
type. Marketing agency accounts no longer receive the previous `0.5` rate.
Customers without a referring agency still have no agency discount record.

## Validation

- `go test ./business_flow -run 'TestCreateDefaultDiscount' -count=1` passed.
- `make ci-test-unit` passed.
- `make graphify-update` completed and refreshed the local code graph.
- `go vet ./business_flow` and `git diff --check` passed.
