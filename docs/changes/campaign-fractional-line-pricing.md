# Preserve fractional campaign line pricing

SMS pricing converted the product of the line number factor and message part
count to an integer before multiplying by the platform base price. A one-part
message with a factor of 1.5 therefore charged a factor of 1.

Apply the base price, full line factor, and part count before converting the
result to the integer monetary amount. Update both live campaign pricing and
the metadata pricing helper. Keep the existing truncation of fractional monetary
units and the existing segment surcharge and non-SMS formulas.

With base price 200, page price 200, segment factor 1, line factor 1.5, and one
part, the price is now 500 rather than 400. A budget of 15,000,000 covers 30,000
recipients when capacity permits. No migration or configuration change is needed;
existing stored transactions are not rewritten.

Regression coverage exercises live and metadata pricing for one and three SMS
parts, factors below one, integer factors, and non-SMS pricing.

Validation: focused pricing tests and `make ci-test-unit` passed, including race
detection. The maintained suite required local socket access for httptest and
miniredis. `git diff --check` passed. Graphify refresh was attempted but blocked:
the CLI is unavailable and setup could not download its package under the network
restrictions.
