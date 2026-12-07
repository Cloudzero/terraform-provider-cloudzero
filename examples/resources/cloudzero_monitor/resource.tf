resource "cloudzero_monitor" "s3_by_account" {
  name        = "S3 spend by account"
  description = "Alerts the platform team when S3 spend in any account jumps."

  filter = {
    "services" = ["AmazonS3"]
  }
  group_by = ["accounts"]

  threshold {
    min_cost_impact = 100
    percentage      = 20
    operator        = "AND"
  }

  notifications {
    email            = ["platform-team@example.com"]
    slack_channel_id = "C0123ABCD9"
  }
}

# Alert when spend over a rolling 7 days goes above $10,000, with warnings at 75% and 90% of it.
resource "cloudzero_monitor" "weekly_spend_limit" {
  name           = "Weekly spend above $10,000"
  detection_type = "threshold"

  comparison_operator     = "above"
  evaluation_basis        = "rolling_7d"
  threshold_trigger_value = 10000
  warning_levels          = [75, 90]

  notifications {
    email = ["platform-team@example.com"]
  }
}

# Alert when spend in each quarter goes above $50,000. The period starts again the day after it ends.
resource "cloudzero_monitor" "quarterly_spend_limit" {
  name           = "Quarterly spend above $50,000"
  detection_type = "threshold"

  comparison_operator     = "above"
  evaluation_basis        = "custom_period"
  period_start_date       = "2027-01-01"
  period_end_date         = "2027-03-31"
  period_repeats          = true
  threshold_trigger_value = 50000
}

# Alert when a service's spend grows more than 20% month over month, by at least $1,000.
resource "cloudzero_monitor" "service_growth" {
  name           = "Service spend growing month over month"
  detection_type = "trend"

  group_by         = ["services"]
  trend_basis      = "month_over_month"
  trend_growth_pct = 20

  threshold {
    min_cost_impact = 1000
  }
}

# Alert when month-end spend is projected to go above $100,000.
resource "cloudzero_monitor" "month_end_forecast" {
  name           = "Month-end spend projected above $100,000"
  detection_type = "forecast"

  threshold_trigger_value = 100000
}
