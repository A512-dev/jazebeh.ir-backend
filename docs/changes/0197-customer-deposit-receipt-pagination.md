# Customer deposit receipt pagination

`GET /api/v1/payments/deposit-receipts` accepts positive `page` and `page_size` parameters, defaulting to 1 and 50. The response includes `pagination` with `total`, `page`, `limit`, and `total_pages`; totals respect the authenticated customer and language filter. Receipts remain ordered by newest ID first.
