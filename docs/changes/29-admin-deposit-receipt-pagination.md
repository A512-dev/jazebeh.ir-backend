# Admin deposit receipt pagination

The admin deposit receipt list now accepts `page` and `page_size` query parameters and returns pagination metadata with the items. Existing `limit` and `offset` parameters remain supported for compatibility. Pagination totals respect the active receipt filters.

Admin responses include the exact zero-based `offset` and a `next_offset` when more rows exist. For an offset between page boundaries, `page` is omitted. Continue a legacy offset request with its original limit and the returned next offset.
