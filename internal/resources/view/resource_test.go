//  SPDX-FileCopyrightText: Copyright (c) CloudZero, Inc. or its affiliates. All Rights Reserved.
//  SPDX-License-Identifier: Apache-2.0

package view_test

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"terraform-provider-cloudzero/internal/provider"
)

var testAccProtoV6ProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"cloudzero": providerserver.NewProtocol6WithError(provider.New("test")()),
}

func TestAccViewResource_basic(t *testing.T) {
	rName := "tf-acc-" + acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	updatedName := rName + "-updated"

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Create and verify
			{
				Config: testAccViewConfig(rName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("cloudzero_view.test", "id"),
					resource.TestCheckResourceAttr("cloudzero_view.test", "name", rName),
					resource.TestCheckResourceAttr("cloudzero_view.test", "principal_dimension", "CZ:Account"),
					resource.TestCheckResourceAttrSet("cloudzero_view.test", "last_updated"),
					resource.TestCheckNoResourceAttr("cloudzero_view.test", "granularity"),
					resource.TestCheckNoResourceAttr("cloudzero_view.test", "time_range.unit"),
				),
			},
			// Import
			{
				ResourceName:      "cloudzero_view.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Update name
			{
				Config: testAccViewConfig(updatedName),
				Check:  resource.TestCheckResourceAttr("cloudzero_view.test", "name", updatedName),
			},
			// Destroy is implicit
		},
	})
}

func TestAccViewResource_settings(t *testing.T) {
	rName := "tf-acc-" + acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccViewSettingsConfig(rName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudzero_view.test", "description", "Managed by Terraform"),
					resource.TestCheckResourceAttr("cloudzero_view.test", "secondary_dimension", "CZ:Service"),
					resource.TestCheckResourceAttr("cloudzero_view.test", "additional_group_by_dimensions.0", "CZ:Region"),
					resource.TestCheckResourceAttr("cloudzero_view.test", "excluded_dimensions.0", "CZ:CloudProvider"),
					resource.TestCheckResourceAttr("cloudzero_view.test", "cost_types.#", "2"),
					resource.TestCheckResourceAttr("cloudzero_view.test", "primary_cost_type", "real_cost"),
					resource.TestCheckResourceAttr("cloudzero_view.test", "granularity", "daily"),
					resource.TestCheckResourceAttr("cloudzero_view.test", "chart_type", "bar"),
					resource.TestCheckResourceAttr("cloudzero_view.test", "series_count", "10"),
					resource.TestCheckResourceAttr("cloudzero_view.test", "time_range.unit", "days"),
					resource.TestCheckResourceAttr("cloudzero_view.test", "time_range.value", "30"),
					resource.TestCheckResourceAttr("cloudzero_view.test", "notifications.weekly", "false"),
					resource.TestCheckResourceAttr("cloudzero_view.test", "notifications.monthly", "true"),
				),
			},
			{
				ResourceName:      "cloudzero_view.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Removing the optional settings must clear them on the view. Notifications keep their value.
			{
				Config: testAccViewConfig(rName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("cloudzero_view.test", "description"),
					resource.TestCheckNoResourceAttr("cloudzero_view.test", "secondary_dimension"),
					resource.TestCheckNoResourceAttr("cloudzero_view.test", "excluded_dimensions.#"),
					resource.TestCheckNoResourceAttr("cloudzero_view.test", "cost_types.#"),
					resource.TestCheckNoResourceAttr("cloudzero_view.test", "granularity"),
					resource.TestCheckNoResourceAttr("cloudzero_view.test", "time_range.unit"),
					resource.TestCheckResourceAttr("cloudzero_view.test", "notifications.weekly", "false"),
				),
			},
		},
	})
}

func testAccViewConfig(name string) string {
	return fmt.Sprintf(`
resource "cloudzero_view" "test" {
  name                = %q
  principal_dimension = "CZ:Account"

  filter = {}
}
`, name)
}

func testAccViewSettingsConfig(name string) string {
	return fmt.Sprintf(`
resource "cloudzero_view" "test" {
  name                           = %q
  description                    = "Managed by Terraform"
  principal_dimension            = "CZ:Account"
  secondary_dimension            = "CZ:Service"
  additional_group_by_dimensions = ["CZ:Region"]

  filter = {
    "!CZ:Service" = ["AmazonS3"]
  }

  excluded_dimensions = ["CZ:CloudProvider"]
  cost_types          = ["real_cost", "billed_cost"]
  primary_cost_type   = "real_cost"
  granularity         = "daily"
  chart_type          = "bar"
  series_count        = 10

  time_range {
    unit  = "days"
    value = 30
  }

  notifications = {
    weekly = false
  }
}
`, name)
}
