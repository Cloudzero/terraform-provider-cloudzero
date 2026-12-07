//  SPDX-FileCopyrightText: Copyright (c) CloudZero, Inc. or its affiliates. All Rights Reserved.
//  SPDX-License-Identifier: Apache-2.0

package monitor

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func monitorSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	(&MonitorResource{}).Schema(context.Background(), resource.SchemaRequest{}, &resp)
	return resp.Schema
}

func modelOfType(detectionType types.String) MonitorResourceModel {
	return MonitorResourceModel{
		ID:            types.StringValue("m-1"),
		Name:          types.StringValue("m"),
		DetectionType: detectionType,
		CostType:      types.StringValue("REAL_COST"),
		Enabled:       types.BoolValue(true),
		Filter:        types.MapNull(filterElementType),
		GroupBy:       types.ListNull(types.StringType),
		WarningLevels: types.SetNull(types.Int64Type),
		UpdatedAt:     types.StringValue("2026-10-30T00:00:00Z"),
	}
}

func planOf(t *testing.T, model MonitorResourceModel) tfsdk.Plan {
	t.Helper()
	plan := tfsdk.Plan{Schema: monitorSchema(t)}
	if diags := plan.Set(context.Background(), model); diags.HasError() {
		t.Fatal(diags)
	}
	return plan
}

func TestDefaultForDetectionType(t *testing.T) {
	ctx := context.Background()
	trendBasis := stringDefaultForDetectionType{detectionType: detectionTrend, value: defaultTrendBasis}
	buffer := float64DefaultForDetectionType{detectionType: detectionForecast, value: defaultForecastRecoveryBufferPct}

	cases := []struct {
		name          string
		detectionType types.String
		wantBasis     types.String
		wantBuffer    types.Float64
	}{
		{"anomaly gets neither", types.StringValue("anomaly"), types.StringNull(), types.Float64Null()},
		{"threshold gets neither", types.StringValue("threshold"), types.StringNull(), types.Float64Null()},
		{"trend gets trend_basis", types.StringValue("trend"), types.StringValue("week_over_week"), types.Float64Null()},
		{"forecast gets the buffer", types.StringValue("forecast"), types.StringNull(), types.Float64Value(5)},
		{"unknown type stays unknown", types.StringUnknown(), types.StringUnknown(), types.Float64Unknown()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			plan := planOf(t, modelOfType(tc.detectionType))

			// The prior values stand in for state: with config null, the framework proposes the state value.
			sResp := planmodifier.StringResponse{PlanValue: types.StringValue("month_over_month")}
			trendBasis.PlanModifyString(ctx, planmodifier.StringRequest{
				ConfigValue: types.StringNull(), PlanValue: sResp.PlanValue, Plan: plan,
			}, &sResp)
			if sResp.Diagnostics.HasError() || !sResp.PlanValue.Equal(tc.wantBasis) {
				t.Errorf("trend_basis = %v, want %v (%v)", sResp.PlanValue, tc.wantBasis, sResp.Diagnostics)
			}

			fResp := planmodifier.Float64Response{PlanValue: types.Float64Value(10)}
			buffer.PlanModifyFloat64(ctx, planmodifier.Float64Request{
				ConfigValue: types.Float64Null(), PlanValue: fResp.PlanValue, Plan: plan,
			}, &fResp)
			if fResp.Diagnostics.HasError() || !fResp.PlanValue.Equal(tc.wantBuffer) {
				t.Errorf("forecast_recovery_buffer_pct = %v, want %v (%v)", fResp.PlanValue, tc.wantBuffer, fResp.Diagnostics)
			}
		})
	}

	t.Run("a configured value is left alone", func(t *testing.T) {
		plan := planOf(t, modelOfType(types.StringValue("anomaly")))

		sResp := planmodifier.StringResponse{PlanValue: types.StringValue("rolling_30d")}
		trendBasis.PlanModifyString(ctx, planmodifier.StringRequest{
			ConfigValue: types.StringValue("rolling_30d"), PlanValue: sResp.PlanValue, Plan: plan,
		}, &sResp)
		if sResp.PlanValue.ValueString() != "rolling_30d" {
			t.Errorf("trend_basis = %v, want the configured rolling_30d", sResp.PlanValue)
		}

		fResp := planmodifier.Float64Response{PlanValue: types.Float64Value(0)}
		buffer.PlanModifyFloat64(ctx, planmodifier.Float64Request{
			ConfigValue: types.Float64Value(0), PlanValue: fResp.PlanValue, Plan: plan,
		}, &fResp)
		if fResp.PlanValue.IsNull() || fResp.PlanValue.ValueFloat64() != 0 {
			t.Errorf("forecast_recovery_buffer_pct = %v, want the configured 0", fResp.PlanValue)
		}
	})
}

func TestModifyPlan_UpdatedAt(t *testing.T) {
	ctx := context.Background()
	r := &MonitorResource{}
	trend := func(basis string) MonitorResourceModel {
		m := modelOfType(types.StringValue("trend"))
		m.TrendBasis = types.StringValue(basis)
		m.TrendGrowthPct = types.Float64Value(20)
		return m
	}
	stateOf := func(model MonitorResourceModel) tfsdk.State {
		state := tfsdk.State{Schema: monitorSchema(t)}
		if diags := state.Set(ctx, model); diags.HasError() {
			t.Fatal(diags)
		}
		return state
	}
	updatedAt := func(t *testing.T, plan tfsdk.Plan) types.String {
		t.Helper()
		var model MonitorResourceModel
		if diags := plan.Get(ctx, &model); diags.HasError() {
			t.Fatal(diags)
		}
		return model.UpdatedAt
	}
	run := func(state tfsdk.State, plan tfsdk.Plan) tfsdk.Plan {
		resp := resource.ModifyPlanResponse{Plan: plan}
		r.ModifyPlan(ctx, resource.ModifyPlanRequest{State: state, Plan: plan}, &resp)
		if resp.Diagnostics.HasError() {
			t.Fatal(resp.Diagnostics)
		}
		return resp.Plan
	}

	t.Run("no change keeps it", func(t *testing.T) {
		got := updatedAt(t, run(stateOf(trend("week_over_week")), planOf(t, trend("week_over_week"))))
		if got.IsUnknown() {
			t.Error("updated_at is unknown, want the state value")
		}
	})

	t.Run("a change made only by a plan modifier marks it unknown", func(t *testing.T) {
		got := updatedAt(t, run(stateOf(trend("month_over_month")), planOf(t, trend("week_over_week"))))
		if !got.IsUnknown() {
			t.Errorf("updated_at = %v, want unknown", got)
		}
	})

	t.Run("create and destroy are left alone", func(t *testing.T) {
		schema := monitorSchema(t)
		nullState := tfsdk.State{Schema: schema, Raw: stateOf(trend("week_over_week")).Raw.Copy()}
		nullState.RemoveResource(ctx)
		if got := updatedAt(t, run(nullState, planOf(t, trend("week_over_week")))); got.IsUnknown() {
			t.Error("create: updated_at was touched")
		}

		nullPlan := tfsdk.Plan{Schema: schema, Raw: nullState.Raw}
		if got := run(stateOf(trend("week_over_week")), nullPlan); !got.Raw.IsNull() {
			t.Error("destroy: plan was touched")
		}
	})
}

func TestDetectionTypeRequiresReplace(t *testing.T) {
	cases := []struct {
		name  string
		state types.String
		plan  string
		want  bool
	}{
		{"state from before the attribute, still anomaly", types.StringNull(), "anomaly", false},
		{"state from before the attribute, now threshold", types.StringNull(), "threshold", true},
		{"anomaly to threshold", types.StringValue("anomaly"), "threshold", true},
		{"threshold to trend", types.StringValue("threshold"), "trend", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var resp stringplanmodifier.RequiresReplaceIfFuncResponse
			detectionTypeRequiresReplace(context.Background(), planmodifier.StringRequest{
				StateValue: tc.state, PlanValue: types.StringValue(tc.plan),
			}, &resp)
			if resp.RequiresReplace != tc.want {
				t.Errorf("RequiresReplace = %v, want %v", resp.RequiresReplace, tc.want)
			}
		})
	}
}
