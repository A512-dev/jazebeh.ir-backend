# 0194 Platform settings deactivation SMS

When an administrator changes a platform setting from another status to inactive, the business flow sends a Persian SMS to the owning customer's representative mobile number. The message includes the service name and platform. Configure it with `MESSAGE_PLATFORM_SETTINGS_DEACTIVATED_TEMPLATE`; its two `{}` placeholders represent the name and platform, in that order. Repeating an inactive status or changing to another status does not send an SMS.

The status update succeeds independently of customer lookup or SMS delivery; failures are logged and are not retried. Delivery is best effort, so concurrent requests or process failures can result in duplicate or missed notifications. Reliable delivery would require a transactional outbox.

The template is read only from the environment. If it is missing or does not contain exactly two placeholders, the notification is skipped and the configuration error is logged.

The main, development, and staging environment examples include the template. VS Code loads `.env.development`, while Docker deployments pass the value from their configured environment file. Direct `go run` invocations need the chosen file loaded into the process environment first.
