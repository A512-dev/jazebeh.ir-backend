# Reviewed SMS submission and replay

A reviewed test send records acceptance only after the SMS provider acknowledges the submitted message and returns a message ID. PayamSMS recipient errors and explicit Candoo rejections record a failed delivery. An empty result, a mismatched acknowledgement or a lost response leaves delivery uncertain. Reusing the idempotency key returns the stored outcome.

The reviewed path permits one SMS submission per delivery claim. PayamSMS and Candoo skip submission retries for these claims, and reviewed SMS submissions do not follow HTTP redirects. Token acquisition, scheduled campaigns and legacy test sends retain their existing retry policies.

The change applies to new submissions. Historical accepted preview records do not contain the provider acknowledgements needed to reclassify them.
