resource "cloudzero_view" "engineering" {
  name                = "Engineering"
  description         = "Spend for the engineering accounts"
  principal_dimension = "CZ:Account"
  secondary_dimension = "CZ:Service"

  filter = {
    "CZ:Account"  = ["123456789012", "987654321098"]
    "!CZ:Service" = ["AWSSupportBusiness"]
  }

  cost_types        = ["real_cost", "billed_cost"]
  primary_cost_type = "real_cost"
  granularity       = "daily"
  chart_type        = "bar"
  series_count      = 10

  time_range {
    unit  = "days"
    value = 30
  }

  notifications = {
    weekly  = true
    monthly = false
  }

  connections {
    email {
      addresses              = ["team@example.com"]
      include_all_organizers = false
    }

    slack {
      id = "C0123456789"
    }
  }
}
