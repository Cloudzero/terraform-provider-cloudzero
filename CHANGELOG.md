# Changelog

## 0.1.2 (Unreleased)

BREAKING CHANGES:

* resource/cloudzero_view: remove the `anomalies` block. Anomaly detection is configured with monitors, so use `cloudzero_monitor` instead. Delete the block from existing configurations; the view itself is not changed or replaced.
* resource/cloudzero_view: the settings listed under enhancements are now managed. One that is set on a view in the CloudZero app but absent from its configuration is cleared on the next `terraform apply`. After upgrading, run `terraform plan`, and add any setting it shows as removed to the configuration if you want to keep it.

ENHANCEMENTS:

* resource/cloudzero_view: add `description`, `secondary_dimension`, `additional_group_by_dimensions`, `dimensions`, `excluded_dimensions`, `cost_types`, `primary_cost_type`, `granularity`, `time_range`, `chart_type`, `series_count`, and `notifications`. A change made to one of them in the CloudZero app now shows up in `terraform plan`, and `terraform apply` restores the configured value. A `notifications` flag left out of the configuration keeps whatever value the view has.
* resource/cloudzero_view: `connections.slack.name` is now optional. CloudZero looks up the first channel's name from its ID.
* data-source/cloudzero_views: return each view's full configuration, including filters, connections, and the settings above.

BUG FIXES:

* resource/cloudzero_view: fix "Provider produced inconsistent result after apply" when the `connections` block is omitted.
* provider: read API responses larger than 64 KB. `data.cloudzero_views` failed with "unexpected end of JSON input" in organizations with many views.
* resource/cloudzero_view: fail with an error when a response does not contain a view, where an empty view was previously stored.
* resource/cloudzero_view: fix "Provider produced inconsistent result after apply" when `connections.email.addresses` is set to an empty list.
* resource/cloudzero_view: changing `filter` to `{}` now clears the view's filters. The empty filter was previously left out of the update.

## 0.1.1 (Unreleased)

FEATURES:

* **New Resource:** `cloudzero_monitor`: manage CloudZero anomaly monitors with filters, grouping, cost type, significance threshold, and email/Slack notifications. System monitors created by CloudZero are not supported.

BUG FIXES:

* provider: stop resending POST and PATCH requests after a network error. A request that timed out after the server applied it could otherwise create a duplicate resource.

* resource/cloudzero_aws_account: fix `Update` not setting `transaction_id` from the registration response, which caused "Provider produced inconsistent result after apply" on every in-place update even though the change had already taken effect ([#6](https://github.com/Cloudzero/terraform-provider-cloudzero/issues/6))

## 0.1.0 (Unreleased)

FEATURES:

* **New Resource:** `cloudzero_view` — manage CloudZero Views with filters, connections (email/Slack), and anomaly detection configuration
* **New Resource:** `cloudzero_budget` — manage CloudZero Budgets with monthly planned limits and alert thresholds
* **New Resource:** `cloudzero_insight` — manage CloudZero Insights with status, effort, cost impact tracking
* **New Resource:** `cloudzero_aws_account` — register AWS accounts with CloudZero via cross-account IAM role
* **New Data Source:** `cloudzero_views` — list all Views
* **New Data Source:** `cloudzero_budgets` — list all Budgets
