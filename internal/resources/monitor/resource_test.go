//  SPDX-FileCopyrightText: Copyright (c) CloudZero, Inc. or its affiliates. All Rights Reserved.
//  SPDX-License-Identifier: Apache-2.0

package monitor_test

import (
	"fmt"
	"regexp"
	"testing"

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
			{
				Config:           testAccMonitorThresholdConfig(rName),
				ConfigPlanChecks: noChanges,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testResource, "detection_type", "threshold"),
					resource.TestCheckResourceAttr(testResource, "comparison_operator", "above"),
					resource.TestCheckResourceAttr(testResource, "evaluation_basis", "rolling_7d"),
					resource.TestCheckResourceAttr(testResource, "threshold_trigger_value", "50000"),
					resource.TestCheckResourceAttr(testResource, "warning_levels.#", "2"),
					resource.TestCheckResourceAttr(testResource, "warning_levels.0", "50"),
					resource.TestCheckResourceAttr(testResource, "warning_levels.1", "80"),
				),
			},
			{
				ResourceName:      testResource,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config:           testAccMonitorTrendMinimalConfig(rName),
				ConfigPlanChecks: noChanges,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testResource, "detection_type", "trend"),
					resource.TestCheckResourceAttr(testResource, "trend_basis", "week_over_week"),
					resource.TestCheckResourceAttr(testResource, "trend_growth_pct", "20"),
					resource.TestCheckNoResourceAttr(testResource, "threshold.%"),
				),
			},
			{
				Config:           testAccMonitorTrendConfig(rName),
				ConfigPlanChecks: noChanges,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testResource, "detection_type", "trend"),
					resource.TestCheckResourceAttr(testResource, "trend_basis", "month_over_month"),
					resource.TestCheckResourceAttr(testResource, "trend_growth_pct", "20"),
					resource.TestCheckResourceAttr(testResource, "threshold.min_cost_impact", "1000"),
				),
			},
			{
				Config:           testAccMonitorForecastConfig(rName),
				ConfigPlanChecks: noChanges,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testResource, "detection_type", "forecast"),
					resource.TestCheckResourceAttr(testResource, "comparison_operator", "above"),
					resource.TestCheckResourceAttr(testResource, "forecast_horizon", "month_to_date"),
					resource.TestCheckResourceAttr(testResource, "forecast_recovery_buffer_pct", "5"),
					resource.TestCheckResourceAttr(testResource, "threshold_trigger_value", "100000"),
				),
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
  threshold_trigger_value = 50000
}
`,
				ExpectError: regexp.MustCompile(`Missing evaluation_basis`),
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

func testAccMonitorThresholdConfig(name string) string {
	return fmt.Sprintf(`
resource "cloudzero_monitor" "test" {
  name                    = %q
  detection_type          = "threshold"
  cost_type               = "ON_DEMAND_COST"
  comparison_operator     = "above"
  evaluation_basis        = "rolling_7d"
  threshold_trigger_value = 50000
  warning_levels          = [50, 80]
}
`, name)
}

func testAccMonitorTrendMinimalConfig(name string) string {
	return fmt.Sprintf(`
resource "cloudzero_monitor" "test" {
  name             = %q
  detection_type   = "trend"
  cost_type        = "ON_DEMAND_COST"
  trend_growth_pct = 20
}
`, name)
}

func testAccMonitorTrendConfig(name string) string {
	return fmt.Sprintf(`
resource "cloudzero_monitor" "test" {
  name             = %q
  detection_type   = "trend"
  cost_type        = "ON_DEMAND_COST"
  trend_basis      = "month_over_month"
  trend_growth_pct = 20

  threshold {
    min_cost_impact = 1000
  }
}
`, name)
}

func testAccMonitorForecastConfig(name string) string {
	return fmt.Sprintf(`
resource "cloudzero_monitor" "test" {
  name                    = %q
  detection_type          = "forecast"
  cost_type               = "ON_DEMAND_COST"
  threshold_trigger_value = 100000
}
`, name)
}
