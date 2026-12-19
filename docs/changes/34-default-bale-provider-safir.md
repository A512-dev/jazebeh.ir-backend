# 34. Default Bale campaign provider to Safir

- Default `BALE_PROVIDER` and the checked-in environment template to `safir` for campaign sends, uploads, and test sends.
- Existing environment values override the default; set `BALE_PROVIDER=safir` in deployed environments to switch them. Safir does not support delivery status polling through this client.
- Najva and auto remain available as explicit selections. The integration test respects `BALE_PROVIDER` and otherwise defaults to Safir.
- Added coverage for configuration selection and Safir per-recipient batch delivery.
