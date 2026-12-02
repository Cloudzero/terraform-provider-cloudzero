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

resource "cloudzero_monitor" "monthly_spend_threshold" {
  name           = "Monthly spend above $50,000"
  detection_type = "threshold"

  comparison_operator     = "above"
  evaluation_basis        = "month_to_date"
  threshold_trigger_value = 50000
  warning_levels          = [50, 80]

  notifications {
    email = ["platform-team@example.com"]
  }
}
