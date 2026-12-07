//  SPDX-FileCopyrightText: Copyright (c) CloudZero, Inc. or its affiliates. All Rights Reserved.
//  SPDX-License-Identifier: Apache-2.0

package view

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func viewSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	(&ViewResource{}).Schema(context.Background(), resource.SchemaRequest{}, &resp)
	return resp.Schema
}

func slack(id string, name types.String) ViewConnectionsSlackModel {
	return ViewConnectionsSlackModel{ID: types.StringValue(id), Name: name}
}

func modelWithSlack(channels ...ViewConnectionsSlackModel) ViewResourceModel {
	m := minimalModel()
	m.Notifications = notifications(types.BoolValue(true), types.BoolValue(true))
	m.Connections = &ViewConnectionsModel{Slack: channels}
	return m
}

func TestSlackNameFromState(t *testing.T) {
	ctx := context.Background()
	s := viewSchema(t)
	unknown := types.StringUnknown()

	state := tfsdk.State{Schema: s}
	if diags := state.Set(ctx, modelWithSlack(slack("C1", types.StringValue("one")), slack("C2", types.StringValue("two")))); diags.HasError() {
		t.Fatal(diags)
	}
	noState := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}

	tests := map[string]struct {
		state  tfsdk.State
		plan   []ViewConnectionsSlackModel
		index  int
		want   types.String
		config types.String
	}{
		"name from another resource is not guessed": {state: state, plan: []ViewConnectionsSlackModel{slack("C1", unknown)}, want: unknown, config: unknown},
		"same channel keeps its name":               {state: state, plan: []ViewConnectionsSlackModel{slack("C1", unknown), slack("C2", unknown)}, index: 1, want: types.StringValue("two")},
		"different channel is looked up":            {state: state, plan: []ViewConnectionsSlackModel{slack("C1", unknown), slack("C3", unknown)}, index: 1, want: unknown},
		"swapped channels are looked up":            {state: state, plan: []ViewConnectionsSlackModel{slack("C2", unknown), slack("C1", unknown)}, index: 0, want: unknown},
		"appended channel is looked up":             {state: state, plan: []ViewConnectionsSlackModel{slack("C1", unknown), slack("C2", unknown), slack("C3", unknown)}, index: 2, want: unknown},
		"configured name is left alone":             {state: state, plan: []ViewConnectionsSlackModel{slack("C1", types.StringValue("mine"))}, index: 0, want: types.StringValue("mine")},
		"new resource has nothing to reuse":         {state: noState, plan: []ViewConnectionsSlackModel{slack("C1", unknown)}, index: 0, want: unknown},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			plan := tfsdk.Plan{Schema: s}
			if diags := plan.Set(ctx, modelWithSlack(tc.plan...)); diags.HasError() {
				t.Fatal(diags)
			}
			if tc.config.IsNull() && !tc.plan[tc.index].Name.IsUnknown() {
				tc.config = tc.plan[tc.index].Name
			}
			namePath := path.Root("connections").AtName("slack").AtListIndex(tc.index).AtName("name")
			var stateValue types.String
			if !tc.state.Raw.IsNull() {
				tc.state.GetAttribute(ctx, namePath, &stateValue)
			} else {
				stateValue = types.StringNull()
			}

			resp := planmodifier.StringResponse{PlanValue: tc.plan[tc.index].Name}
			slackNameFromState{}.PlanModifyString(ctx, planmodifier.StringRequest{
				Path: namePath, Plan: plan, State: tc.state, PlanValue: tc.plan[tc.index].Name, StateValue: stateValue, ConfigValue: tc.config,
			}, &resp)

			if resp.Diagnostics.HasError() {
				t.Fatal(resp.Diagnostics)
			}
			if !resp.PlanValue.Equal(tc.want) {
				t.Errorf("got %v, want %v", resp.PlanValue, tc.want)
			}
		})
	}
}

func TestKnownFromState(t *testing.T) {
	ctx := context.Background()
	yes, null := types.BoolValue(true), types.BoolNull()
	unknownObj := types.ObjectUnknown(notificationsAttrTypes)

	objects := map[string]struct{ state, plan, want, config types.Object }{
		"value from another resource is not guessed": {notifications(yes, yes), unknownObj, unknownObj, unknownObj},
		"set state is kept":                          {state: notifications(yes, yes), plan: unknownObj, want: notifications(yes, yes)},
		"partly null state is reread":                {state: notifications(yes, null), plan: unknownObj, want: unknownObj},
		"null state is reread":                       {state: types.ObjectNull(notificationsAttrTypes), plan: unknownObj, want: unknownObj},
		"configured value wins":                      {state: notifications(yes, yes), plan: notifications(null, yes), want: notifications(null, yes)},
	}
	for name, tc := range objects {
		t.Run("object: "+name, func(t *testing.T) {
			resp := planmodifier.ObjectResponse{PlanValue: tc.plan}
			knownObjectFromState{}.PlanModifyObject(ctx, planmodifier.ObjectRequest{PlanValue: tc.plan, StateValue: tc.state, ConfigValue: tc.config}, &resp)
			if !resp.PlanValue.Equal(tc.want) {
				t.Errorf("got %v, want %v", resp.PlanValue, tc.want)
			}
		})
	}

	bools := map[string]struct{ state, plan, want, config types.Bool }{
		"value from another resource is not guessed": {yes, types.BoolUnknown(), types.BoolUnknown(), types.BoolUnknown()},
		"set state is kept":                          {state: yes, plan: types.BoolUnknown(), want: yes},
		"null state is reread":                       {state: null, plan: types.BoolUnknown(), want: types.BoolUnknown()},
		"configured value wins":                      {state: yes, plan: types.BoolValue(false), want: types.BoolValue(false)},
	}
	for name, tc := range bools {
		t.Run("bool: "+name, func(t *testing.T) {
			resp := planmodifier.BoolResponse{PlanValue: tc.plan}
			knownBoolFromState{}.PlanModifyBool(ctx, planmodifier.BoolRequest{PlanValue: tc.plan, StateValue: tc.state, ConfigValue: tc.config}, &resp)
			if !resp.PlanValue.Equal(tc.want) {
				t.Errorf("got %v, want %v", resp.PlanValue, tc.want)
			}
		})
	}
}

// A dynamic block fed by another resource leaves a block unknown until apply; validation must not fail on it.
func TestValidateConfig_UnknownBlocks(t *testing.T) {
	ctx := context.Background()
	s := viewSchema(t)
	objT := s.Type().TerraformType(ctx).(tftypes.Object)
	connT := objT.AttributeTypes["connections"].(tftypes.Object)

	tests := map[string]func(map[string]tftypes.Value){
		"nothing unknown": func(map[string]tftypes.Value) {},
		"slack list": func(v map[string]tftypes.Value) {
			v["connections"] = tftypes.NewValue(connT, map[string]tftypes.Value{
				"email": tftypes.NewValue(connT.AttributeTypes["email"], nil),
				"slack": tftypes.NewValue(connT.AttributeTypes["slack"], tftypes.UnknownValue),
			})
		},
		"connections": func(v map[string]tftypes.Value) { v["connections"] = tftypes.NewValue(connT, tftypes.UnknownValue) },
		"time_range": func(v map[string]tftypes.Value) {
			v["time_range"] = tftypes.NewValue(objT.AttributeTypes["time_range"], tftypes.UnknownValue)
		},
		"notifications": func(v map[string]tftypes.Value) {
			v["notifications"] = tftypes.NewValue(objT.AttributeTypes["notifications"], tftypes.UnknownValue)
		},
		"filter": func(v map[string]tftypes.Value) {
			v["filter"] = tftypes.NewValue(objT.AttributeTypes["filter"], tftypes.UnknownValue)
		},
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			vals := map[string]tftypes.Value{}
			for k, ty := range objT.AttributeTypes {
				vals[k] = tftypes.NewValue(ty, nil)
			}
			vals["name"] = tftypes.NewValue(tftypes.String, "Engineering")
			vals["principal_dimension"] = tftypes.NewValue(tftypes.String, "CZ:Account")
			vals["filter"] = tftypes.NewValue(objT.AttributeTypes["filter"], map[string]tftypes.Value{})
			mutate(vals)

			var resp resource.ValidateConfigResponse
			(&ViewResource{}).ValidateConfig(ctx, resource.ValidateConfigRequest{
				Config: tfsdk.Config{Schema: s, Raw: tftypes.NewValue(objT, vals)},
			}, &resp)
			if resp.Diagnostics.HasError() {
				t.Errorf("unexpected error: %v", resp.Diagnostics)
			}
		})
	}
}

func TestValidateConfig_ReportsTimeRangeErrors(t *testing.T) {
	ctx := context.Background()
	s := viewSchema(t)
	m := minimalModel()
	m.Notifications = types.ObjectNull(notificationsAttrTypes)
	m.TimeRange = &ViewTimeRangeModel{Unit: types.StringValue("days"), Value: types.Int64Null(), Start: types.StringNull(), End: types.StringNull(), Anchor: types.StringNull()}
	plan := tfsdk.Plan{Schema: s}
	if diags := plan.Set(ctx, m); diags.HasError() {
		t.Fatal(diags)
	}

	var resp resource.ValidateConfigResponse
	(&ViewResource{}).ValidateConfig(ctx, resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: s, Raw: plan.Raw}}, &resp)
	if !resp.Diagnostics.HasError() {
		t.Error("want an error for a rolling range without value")
	}
}
