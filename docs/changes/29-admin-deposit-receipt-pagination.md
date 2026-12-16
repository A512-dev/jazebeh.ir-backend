# Admin deposit receipt pagination

The admin deposit receipt list now accepts `page` and `page_size` query parameters and returns pagination metadata with the items. Existing `limit` and `offset` parameters remain supported for compatibility. Pagination totals respect the active receipt filters.
