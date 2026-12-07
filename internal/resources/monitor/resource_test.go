//  SPDX-FileCopyrightText: Copyright (c) CloudZero, Inc. or its affiliates. All Rights Reserved.
//  SPDX-License-Identifier: Apache-2.0

package monitor_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"

	"terraform-provider-cloudzero/internal/provider"
)

var testAccProtoV6ProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"cloudzero": providerserver.NewProtocol6WithError(provider.New("test")()),
}

const testResource = "cloudzero_monitor.test"

// Not parallel: the API rejects a second monitor with the same detection settings, and the minimal
// configs here differ only by name.
func TestAccMonitorResource_basic(t *testing.T) {
	rName := "tf-acc-" + acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	noChanges := resource.ConfigPlanChecks{
		PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:           testAccMonitorMinimalConfig(rName),
				ConfigPlanChecks: noChanges,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(testResource, "id"),
					resource.TestCheckResourceAttr(testResource, "name", rName),
					resource.TestCheckResourceAttr(testResource, "cost_type", "ON_DEMAND_COST"),
					resource.TestCheckResourceAttr(testResource, "enabled", "true"),
					resource.TestCheckNoResourceAttr(testResource, "filter.%"),
					resource.TestCheckNoResourceAttr(testResource, "threshold.%"),
					resource.TestCheckNoResourceAttr(testResource, "notifications.%"),
				),
			},
			{
				Config:           testAccMonitorExplicitEmptyConfig(rName),
				ConfigPlanChecks: noChanges,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testResource, "filter.%", "0"),
					resource.TestCheckResourceAttr(testResource, "group_by.#", "0"),
				),
			},
			{
				Config:           testAccMonitorFullConfig(rName),
				ConfigPlanChecks: noChanges,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testResource, "filter.cloud_provider.0", "AWS"),
					resource.TestCheckResourceAttr(testResource, "group_by.0", "services"),
					resource.TestCheckResourceAttr(testResource, "threshold.min_cost_impact", "50"),
					resource.TestCheckResourceAttr(testResource, "threshold.percentage", "10"),
					resource.TestCheckResourceAttr(testResource, "threshold.operator", "AND"),
					resource.TestCheckResourceAttr(testResource, "notifications.email.#", "1"),
					resource.TestCheckResourceAttr(testResource, "enabled", "false"),
				),
			},
			{
				ResourceName:      testResource,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config:           testAccMonitorFullConfig(rName + "-renamed"),
				ConfigPlanChecks: noChanges,
				Check:            resource.TestCheckResourceAttr(testResource, "name", rName+"-renamed"),
			},
			{
				Config:           testAccMonitorMinimalConfig(rName),
				ConfigPlanChecks: noChanges,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(testResource, "filter.%"),
					resource.TestCheckNoResourceAttr(testResource, "group_by.#"),
					resource.TestCheckNoResourceAttr(testResource, "threshold.%"),
					resource.TestCheckNoResourceAttr(testResource, "notifications.%"),
				),
			},
		},
	})
}

// The amounts and rates below are random because the API rejects a second monitor with the same
// detection settings, and a monitor left behind by a failed run would otherwise block the next one.
func TestAccMonitorResource_threshold(t *testing.T) {
	rName := "tf-acc-" + acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	amount := acctest.RandIntRange(1000, 900000)
	noChanges := resource.ConfigPlanChecks{
		PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:           testAccMonitorAnomalyConfig(rName, amount),
				ConfigPlanChecks: noChanges,
				Check:            resource.TestCheckResourceAttr(testResource, "detection_type", "anomaly"),
			},
			{
				Config: testAccMonitorThresholdConfig(rName, amount, "rolling_7d", ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(testResource, plancheck.ResourceActionReplace),
					},
					PostApplyPostRefresh: noChanges.PostApplyPostRefresh,
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testResource, "detection_type", "threshold"),
					resource.TestCheckResourceAttr(testResource, "comparison_operator", "above"),
					resource.TestCheckResourceAttr(testResource, "evaluation_basis", "rolling_7d"),
					resource.TestCheckResourceAttr(testResource, "threshold_trigger_value", fmt.Sprint(amount)),
					resource.TestCheckNoResourceAttr(testResource, "warning_levels.#"),
					resource.TestCheckNoResourceAttr(testResource, "threshold.%"),
					resource.TestCheckNoResourceAttr(testResource, "trend_basis"),
					resource.TestCheckNoResourceAttr(testResource, "forecast_recovery_buffer_pct"),
				),
			},
			{
				Config: testAccMonitorThresholdConfig(rName, amount+1, "month_to_date", "warning_levels = [90, 75]"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(testResource, plancheck.ResourceActionUpdate),
					},
					PostApplyPostRefresh: noChanges.PostApplyPostRefresh,
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testResource, "evaluation_basis", "month_to_date"),
					resource.TestCheckResourceAttr(testResource, "threshold_trigger_value", fmt.Sprint(amount+1)),
					resource.TestCheckResourceAttr(testResource, "warning_levels.#", "2"),
					resource.TestCheckTypeSetElemAttr(testResource, "warning_levels.*", "75"),
					resource.TestCheckTypeSetElemAttr(testResource, "warning_levels.*", "90"),
				),
			},
			{
				ResourceName:      testResource,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config:           testAccMonitorThresholdConfig(rName, amount+1, "month_to_date", ""),
				ConfigPlanChecks: noChanges,
				Check:            resource.TestCheckNoResourceAttr(testResource, "warning_levels.#"),
			},
		},
	})
}

// The period sits in the future: the API rejects a non-repeating period that has already ended.
func TestAccMonitorResource_thresholdCustomPeriod(t *testing.T) {
	rName := "tf-acc-" + acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	amount := acctest.RandIntRange(1000, 900000)
	year := time.Now().UTC().Year() + 1
	start, end := fmt.Sprintf("%d-01-01", year), fmt.Sprintf("%d-03-31", year)
	noChanges := resource.ConfigPlanChecks{
		PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
	}
	period := func(lines ...string) string { return strings.Join(lines, "\n  ") }

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccMonitorThresholdConfig(rName, amount, "custom_period",
					period(fmt.Sprintf("period_start_date = %q", start), "period_repeats = false")),
				ConfigPlanChecks: noChanges,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testResource, "evaluation_basis", "custom_period"),
					resource.TestCheckResourceAttr(testResource, "period_start_date", start),
					resource.TestCheckNoResourceAttr(testResource, "period_end_date"),
					resource.TestCheckResourceAttr(testResource, "period_repeats", "false"),
				),
			},
			{
				Config: testAccMonitorThresholdConfig(rName, amount, "custom_period",
					period(fmt.Sprintf("period_start_date = %q", start), fmt.Sprintf("period_end_date = %q", end), "period_repeats = true")),
				ConfigPlanChecks: noChanges,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testResource, "period_end_date", end),
					resource.TestCheckResourceAttr(testResource, "period_repeats", "true"),
				),
			},
			{
				ResourceName:      testResource,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: testAccMonitorThresholdConfig(rName, amount, "custom_period",
					period(fmt.Sprintf("period_start_date = %q", start))),
				ConfigPlanChecks: noChanges,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(testResource, "period_end_date"),
					resource.TestCheckNoResourceAttr(testResource, "period_repeats"),
				),
			},
			{
				Config:           testAccMonitorThresholdConfig(rName, amount, "month_to_date", ""),
				ConfigPlanChecks: noChanges,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testResource, "evaluation_basis", "month_to_date"),
					resource.TestCheckNoResourceAttr(testResource, "period_start_date"),
				),
			},
		},
	})
}

func TestAccMonitorResource_trend(t *testing.T) {
	rName := "tf-acc-" + acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	growth := acctest.RandIntRange(10, 900000)
	noChanges := resource.ConfigPlanChecks{
		PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:           testAccMonitorTrendConfig(rName, growth, ""),
				ConfigPlanChecks: noChanges,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testResource, "detection_type", "trend"),
					resource.TestCheckResourceAttr(testResource, "trend_basis", "week_over_week"),
					resource.TestCheckResourceAttr(testResource, "trend_growth_pct", fmt.Sprint(growth)),
					resource.TestCheckNoResourceAttr(testResource, "threshold.%"),
					resource.TestCheckNoResourceAttr(testResource, "threshold_trigger_value"),
				),
			},
			{
				Config: testAccMonitorTrendConfig(rName, growth, `
  trend_basis = "month_over_month"
  threshold {
    min_cost_impact = 500
  }
`),
				ConfigPlanChecks: noChanges,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testResource, "trend_basis", "month_over_month"),
					resource.TestCheckResourceAttr(testResource, "threshold.min_cost_impact", "500"),
				),
			},
			{
				ResourceName:      testResource,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config:           testAccMonitorTrendConfig(rName, growth, ""),
				ConfigPlanChecks: noChanges,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testResource, "trend_basis", "week_over_week"),
					resource.TestCheckNoResourceAttr(testResource, "threshold.%"),
				),
			},
		},
	})
}

func TestAccMonitorResource_forecast(t *testing.T) {
	rName := "tf-acc-" + acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	amount := acctest.RandIntRange(1000, 900000)
	noChanges := resource.ConfigPlanChecks{
		PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:           testAccMonitorForecastConfig(rName, amount, ""),
				ConfigPlanChecks: noChanges,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testResource, "detection_type", "forecast"),
					resource.TestCheckResourceAttr(testResource, "threshold_trigger_value", fmt.Sprint(amount)),
					resource.TestCheckResourceAttr(testResource, "forecast_recovery_buffer_pct", "5"),
					resource.TestCheckNoResourceAttr(testResource, "comparison_operator"),
				),
			},
			{
				Config:           testAccMonitorForecastConfig(rName, amount, "forecast_recovery_buffer_pct = 10"),
				ConfigPlanChecks: noChanges,
				Check:            resource.TestCheckResourceAttr(testResource, "forecast_recovery_buffer_pct", "10"),
			},
			{
				ResourceName:      testResource,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config:           testAccMonitorForecastConfig(rName, amount, ""),
				ConfigPlanChecks: noChanges,
				Check:            resource.TestCheckResourceAttr(testResource, "forecast_recovery_buffer_pct", "5"),
			},
		},
	})
}

// The API stores a false period_repeats as unset; these check it does not do the same to a numeric zero.
func TestAccMonitorResource_zeroSettings(t *testing.T) {
	rName := "tf-acc-" + acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	amount := acctest.RandIntRange(1000, 900000)
	noChanges := resource.ConfigPlanChecks{
		PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccMonitorTrendConfig(rName, 0, fmt.Sprintf(`
  threshold {
    min_cost_impact = %d
  }
`, amount)),
				ConfigPlanChecks: noChanges,
				Check:            resource.TestCheckResourceAttr(testResource, "trend_growth_pct", "0"),
			},
			{
				Config:           testAccMonitorForecastConfig(rName, amount, "forecast_recovery_buffer_pct = 0"),
				ConfigPlanChecks: noChanges,
				Check:            resource.TestCheckResourceAttr(testResource, "forecast_recovery_buffer_pct", "0"),
			},
		},
	})
}

func TestAccMonitorResource_invalidConfig(t *testing.T) {
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
resource "cloudzero_monitor" "test" {
  name = "invalid"
  notifications {
    email = ["Ops@Example.com"]
  }
}
`,
				ExpectError: regexp.MustCompile(`must be lowercase`),
			},
			{
				Config: `
resource "cloudzero_monitor" "test" {
  name = "invalid"
  threshold {
    min_cost_impact = 50
    percentage      = 10
  }
}
`,
				ExpectError: regexp.MustCompile(`Missing operator`),
			},
			{
				Config: `
resource "cloudzero_monitor" "test" {
  name                    = "invalid"
  detection_type          = "threshold"
  comparison_operator     = "above"
  threshold_trigger_value = 10000
}
`,
				ExpectError: regexp.MustCompile(`Missing evaluation_basis`),
			},
			{
				Config: `
resource "cloudzero_monitor" "test" {
  name             = "invalid"
  evaluation_basis = "rolling_7d"
}
`,
				ExpectError: regexp.MustCompile(`evaluation_basis does not apply to anomaly monitors`),
			},
		},
	})
}

func testAccMonitorMinimalConfig(name string) string {
	return fmt.Sprintf(`
resource "cloudzero_monitor" "test" {
  name      = %q
  cost_type = "ON_DEMAND_COST"
}
`, name)
}

func testAccMonitorAnomalyConfig(name string, minCostImpact int) string {
	return fmt.Sprintf(`
resource "cloudzero_monitor" "test" {
  name      = %q
  cost_type = "ON_DEMAND_COST"
  threshold {
    min_cost_impact = %d
  }
}
`, name, minCostImpact)
}

func testAccMonitorThresholdConfig(name string, amount int, basis, extra string) string {
	return fmt.Sprintf(`
resource "cloudzero_monitor" "test" {
  name                    = %q
  cost_type               = "ON_DEMAND_COST"
  detection_type          = "threshold"
  comparison_operator     = "above"
  evaluation_basis        = %q
  threshold_trigger_value = %d
  %s
}
`, name, basis, amount, extra)
}

func testAccMonitorTrendConfig(name string, growth int, extra string) string {
	return fmt.Sprintf(`
resource "cloudzero_monitor" "test" {
  name             = %q
  cost_type        = "ON_DEMAND_COST"
  detection_type   = "trend"
  trend_growth_pct = %d
  %s
}
`, name, growth, extra)
}

func testAccMonitorForecastConfig(name string, amount int, extra string) string {
	return fmt.Sprintf(`
resource "cloudzero_monitor" "test" {
  name                    = %q
  cost_type               = "ON_DEMAND_COST"
  detection_type          = "forecast"
  threshold_trigger_value = %d
  %s
}
`, name, amount, extra)
}

func testAccMonitorExplicitEmptyConfig(name string) string {
	return fmt.Sprintf(`
resource "cloudzero_monitor" "test" {
  name      = %q
  cost_type = "ON_DEMAND_COST"
  filter    = {}
  group_by  = []
}
`, name)
}

func testAccMonitorFullConfig(name string) string {
	return fmt.Sprintf(`
resource "cloudzero_monitor" "test" {
  name        = %q
  description = "Managed by the Terraform acceptance tests"
  cost_type   = "ON_DEMAND_COST"
  enabled     = false

  filter = {
    cloud_provider = ["AWS"]
  }
  group_by = ["services"]

  threshold {
    min_cost_impact = 50
    percentage      = 10
    operator        = "AND"
  }

  notifications {
    email = ["tf-acc@example.com"]
  }
}
`, name)
}
