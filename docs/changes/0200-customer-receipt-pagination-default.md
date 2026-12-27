# Customer receipt pagination default

The customer deposit-receipt endpoint uses the documented default page size of 50 when `page_size` is omitted. Explicit page sizes, including `page_size=3`, are passed to the receipt repository as the query limit. A server must be restarted after updating its executable to serve the pagination implementation.
