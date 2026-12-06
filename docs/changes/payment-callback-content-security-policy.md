# Payment callback content security policy

The production edge policy now permits the exact inline style and countdown
script blocks in all four payment result templates. This restores their layout
and automatic wallet redirect without permitting arbitrary inline code.

When changing a payment template's style or script, update its SHA-256 hash in
`docker/nginx/nginx.conf`. Run `python3 -m unittest scripts.test_payment_callback_csp`
to verify the policy matches the templates. Deploy the updated edge Nginx
configuration for the fix to take effect.
