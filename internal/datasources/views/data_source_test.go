//  SPDX-FileCopyrightText: Copyright (c) CloudZero, Inc. or its affiliates. All Rights Reserved.
//  SPDX-License-Identifier: Apache-2.0

package views

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"terraform-provider-cloudzero/internal/client"
)

// The model and schema are kept in step by hand; State.Set fails if they drift apart.
func TestFlattenView_FitsSchema(t *testing.T) {
	ctx := context.Background()
	var schemaResp datasource.SchemaResponse
	(&ViewsDataSource{}).Schema(ctx, datasource.SchemaRequest{}, &schemaResp)

	bodies := []string{
		`{"id": "v1", "name": "Bare", "principal_dimension": "CZ:Account"}`,
		`{"id": "v2", "name": "Nulls", "principal_dimension": "CZ:Account", "filter": {}, "description": null, "dimensions": null,
			"time_range": {}, "connections": {"slack": [{"id": "C0123456789"}]}, "notifications": null}`,
		`{"id": "v3", "name": "Full", "description": "Team spend", "principal_dimension": "CZ:Account", "secondary_dimension": "CZ:Service",
			"additional_group_by_dimensions": ["CZ:Region"], "filter": {"!CZ:Service": ["AmazonS3"]}, "excluded_dimensions": ["CZ:Region"],
			"cost_types": ["real_cost"], "primary_cost_type": "real_cost", "granularity": "daily", "time_range": {"unit": "days", "value": 30},
			"chart_type": "bar", "series_count": 10,
			"connections": {"email": {"addresses": ["team@example.com"], "include_all_organizers": true}, "slack": [{"id": "C0123456789", "name": "finops"}]},
			"notifications": {"weekly": false, "monthly": true}, "last_updated": "1700000000"}`,
	}
	model := ViewsDataSourceModel{}
	for _, b := range bodies {
		var v client.View
		if err := json.Unmarshal([]byte(b), &v); err != nil {
			t.Fatal(err)
		}
		model.Views = append(model.Views, flattenView(v))
	}

	state := tfsdk.State{Schema: schemaResp.Schema}
	if diags := state.Set(ctx, &model); diags.HasError() {
		t.Fatal(diags)
	}

	full := path.Root("views").AtListIndex(2)
	var unit, slackName, costType types.String
	var weekly types.Bool
	state.GetAttribute(ctx, full.AtName("time_range").AtName("unit"), &unit)
	state.GetAttribute(ctx, full.AtName("connections").AtName("slack").AtListIndex(0).AtName("name"), &slackName)
	state.GetAttribute(ctx, full.AtName("cost_types").AtListIndex(0), &costType)
	state.GetAttribute(ctx, full.AtName("notifications").AtName("weekly"), &weekly)
	if unit.ValueString() != "days" || slackName.ValueString() != "finops" || costType.ValueString() != "real_cost" || weekly.IsNull() || weekly.ValueBool() {
		t.Errorf("full view not read: unit=%v slack=%v cost=%v weekly=%v", unit, slackName, costType, weekly)
	}

	var emptyRange types.Object
	var missingName types.String
	nulls := path.Root("views").AtListIndex(1)
	state.GetAttribute(ctx, nulls.AtName("time_range"), &emptyRange)
	state.GetAttribute(ctx, nulls.AtName("connections").AtName("slack").AtListIndex(0).AtName("name"), &missingName)
	if !emptyRange.IsNull() || !missingName.IsNull() {
		t.Errorf("empty time_range and missing slack name must be null, got %v and %v", emptyRange, missingName)
	}
}
