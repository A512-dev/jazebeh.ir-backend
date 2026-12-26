# 41 Admin campaign schedule ordering

The admin campaign listing now reads the `orderby` query parameter. The supported
`schedule_time_asc` and `schedule_time_desc` values sort campaigns by their
`schedule_at` value and place campaigns without a valid schedule after scheduled
campaigns. Requests without a supported value keep the existing default order.
