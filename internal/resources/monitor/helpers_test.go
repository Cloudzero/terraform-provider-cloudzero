//  SPDX-FileCopyrightText: Copyright (c) CloudZero, Inc. or its affiliates. All Rights Reserved.
//  SPDX-License-Identifier: Apache-2.0

package monitor

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"terraform-provider-cloudzero/internal/client"
)

// A monitor as the API returns one created with only a name: every optional field at its empty default.
const minimalMonitorJSON = `{
	"monitor_id": "m-1",
	"monitor_name": "minimal",
	"description": null,
	"detection_type": "anomaly",
	"cost_type": "REAL_COST",
	"filter_set": {},
	"group_by": [],
	"is_enabled": true,
	"threshold": {"min_cost_impact": null, "percentage": null, "operator": null},
	"notification_channels": [],
	"owner_id": "Set via API",
	"created_at": "2026-10-30T00:00:00Z",
	"updated_at": "2026-10-30T00:00:00Z"
}`

// Each non-anomaly type as the API returns it: its own settings only, and no other type's.
const thresholdMonitorJSON = `{
	"monitor_id": "m-2",
	"monitor_name": "weekly spend",
	"description": null,
	"detection_type": "threshold",
	"comparison_operator": "above",
	"evaluation_basis": "rolling_7d",
	"threshold_trigger_value": 10000,
	"warning_levels": [75, 90],
	"cost_type": "REAL_COST",
	"filter_set": {},
	"group_by": [],
	"is_enabled": true,
	"notification_channels": [],
	"owner_id": "Set via API",
	"created_at": "2026-10-30T00:00:00Z",
	"updated_at": "2026-10-30T00:00:00Z"
}`

const trendMonitorJSON = `{
	"monitor_id": "m-3",
	"monitor_name": "growth",
	"description": null,
	"detection_type": "trend",
	"trend_basis": "month_over_month",
	"trend_growth_pct": 20,
	"threshold": {"min_cost_impact": 1000},
	"building_group_value_count": null,
	"cost_type": "REAL_COST",
	"filter_set": {},
	"group_by": [],
	"is_enabled": true,
	"notification_channels": [],
	"owner_id": "Set via API",
	"created_at": "2026-10-30T00:00:00Z",
	"updated_at": "2026-10-30T00:00:00Z"
}`

const forecastMonitorJSON = `{
	"monitor_id": "m-4",
	"monitor_name": "month end",
	"description": null,
	"detection_type": "forecast",
	"comparison_operator": "above",
	"threshold_trigger_value": 100000,
	"forecast_horizon": "month_to_date",
	"forecast_recovery_buffer_pct": 5,
	"forecast_readiness": null,
	"cost_type": "REAL_COST",
	"filter_set": {},
	"group_by": [],
	"is_enabled": true,
	"notification_channels": [],
	"owner_id": "Set via API",
	"created_at": "2026-10-30T00:00:00Z",
	"updated_at": "2026-10-30T00:00:00Z"
}`

func decodeMonitor(t *testing.T, s string) *client.Monitor {
	t.Helper()
	var m client.Monitor
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return &m
}

func TestFlattenMonitor_EmptyDefaultsBecomeNull(t *testing.T) {
	var model MonitorResourceModel
	var diags diag.Diagnostics
	flattenMonitor(context.Background(), decodeMonitor(t, minimalMonitorJSON), &model, &diags)
	if diags.HasError() {
		t.Fatal(diags)
	}

	if !model.Description.IsNull() {
		t.Errorf("description = %v, want null", model.Description)
	}
	if !model.Filter.IsNull() {
		t.Errorf("filter = %v, want null", model.Filter)
	}
	if !model.GroupBy.IsNull() {
		t.Errorf("group_by = %v, want null", model.GroupBy)
	}
	if model.Threshold != nil {
		t.Errorf("threshold = %+v, want nil", model.Threshold)
	}
	if model.Notifications != nil {
		t.Errorf("notifications = %+v, want nil", model.Notifications)
	}
}

func TestFlattenMonitor_KeepsConfiguredEmptyCollections(t *testing.T) {
	ctx := context.Background()
	emptyFilter, _ := types.MapValueFrom(ctx, filterElementType, map[string][]string{})
	emptyGroupBy, _ := types.ListValueFrom(ctx, types.StringType, []string{})
	model := MonitorResourceModel{Filter: emptyFilter, GroupBy: emptyGroupBy}

	var diags diag.Diagnostics
	flattenMonitor(ctx, decodeMonitor(t, minimalMonitorJSON), &model, &diags)
	if diags.HasError() {
		t.Fatal(diags)
	}

	if !model.Filter.Equal(emptyFilter) {
		t.Errorf("filter = %v, want empty map", model.Filter)
	}
	if !model.GroupBy.Equal(emptyGroupBy) {
		t.Errorf("group_by = %v, want empty list", model.GroupBy)
	}
}

func TestFlattenMonitor_PopulatedFields(t *testing.T) {
	m := decodeMonitor(t, minimalMonitorJSON)
	m.FilterSet = map[string][]*string{"CZ:Service": {strPtr("AmazonS3"), nil}}
	m.GroupBy = []string{"CZ:Account"}
	m.Threshold = client.MonitorThreshold{Percentage: floatPtr(10)}
	m.NotificationChannels = []client.NotificationChannel{
		{ChannelType: "email", Recipients: []string{"a@example.com"}},
		{ChannelType: "slack", Recipients: []string{"C0123ABCD9"}},
	}

	var model MonitorResourceModel
	var diags diag.Diagnostics
	flattenMonitor(context.Background(), m, &model, &diags)
	if diags.HasError() {
		t.Fatal(diags)
	}

	values := model.Filter.Elements()["CZ:Service"].(types.List).Elements()
	if len(values) != 2 || values[0].(types.String).ValueString() != "AmazonS3" || !values[1].IsNull() {
		t.Errorf("filter values = %v, want [AmazonS3, null]", values)
	}
	if got := len(model.GroupBy.Elements()); got != 1 {
		t.Errorf("group_by has %d elements, want 1", got)
	}
	if model.Threshold == nil || model.Threshold.Percentage.ValueFloat64() != 10 || !model.Threshold.MinCostImpact.IsNull() {
		t.Errorf("threshold = %+v, want percentage 10 only", model.Threshold)
	}
	if model.Notifications == nil || len(model.Notifications.Email.Elements()) != 1 ||
		model.Notifications.SlackChannelID.ValueString() != "C0123ABCD9" {
		t.Errorf("notifications = %+v", model.Notifications)
	}
}

func TestFlattenMonitor_DetectionTypes(t *testing.T) {
	ctx := context.Background()
	flatten := func(t *testing.T, s string) MonitorResourceModel {
		t.Helper()
		var model MonitorResourceModel
		var diags diag.Diagnostics
		flattenMonitor(ctx, decodeMonitor(t, s), &model, &diags)
		if diags.HasError() {
			t.Fatal(diags)
		}
		return model
	}
	// Settings that must be null on a monitor of another type, or Terraform plans a change on every run.
	assertNull := func(t *testing.T, model MonitorResourceModel, names ...string) {
		t.Helper()
		values := map[string]interface{ IsNull() bool }{
			"comparison_operator":          model.ComparisonOperator,
			"evaluation_basis":             model.EvaluationBasis,
			"threshold_trigger_value":      model.ThresholdTriggerValue,
			"warning_levels":               model.WarningLevels,
			"period_start_date":            model.PeriodStartDate,
			"period_end_date":              model.PeriodEndDate,
			"period_repeats":               model.PeriodRepeats,
			"trend_basis":                  model.TrendBasis,
			"trend_growth_pct":             model.TrendGrowthPct,
			"forecast_recovery_buffer_pct": model.ForecastRecoveryBufferPct,
		}
		for _, name := range names {
			if !values[name].IsNull() {
				t.Errorf("%s = %v, want null", name, values[name])
			}
		}
	}

	t.Run("anomaly", func(t *testing.T) {
		model := flatten(t, minimalMonitorJSON)
		if got := model.DetectionType.ValueString(); got != "anomaly" {
			t.Errorf("detection_type = %q, want anomaly", got)
		}
		assertNull(t, model, "comparison_operator", "evaluation_basis", "threshold_trigger_value", "warning_levels",
			"trend_basis", "trend_growth_pct", "forecast_recovery_buffer_pct")
	})

	t.Run("missing detection_type is anomaly", func(t *testing.T) {
		m := decodeMonitor(t, minimalMonitorJSON)
		m.DetectionType = ""
		var model MonitorResourceModel
		var diags diag.Diagnostics
		flattenMonitor(ctx, m, &model, &diags)
		if got := model.DetectionType.ValueString(); got != "anomaly" {
			t.Errorf("detection_type = %q, want anomaly", got)
		}
	})

	t.Run("threshold", func(t *testing.T) {
		model := flatten(t, thresholdMonitorJSON)
		if model.DetectionType.ValueString() != "threshold" || model.ComparisonOperator.ValueString() != "above" ||
			model.EvaluationBasis.ValueString() != "rolling_7d" || model.ThresholdTriggerValue.ValueFloat64() != 10000 {
			t.Errorf("threshold settings = %+v", model)
		}
		var levels []int64
		model.WarningLevels.ElementsAs(ctx, &levels, false)
		slices.Sort(levels)
		if !slices.Equal(levels, []int64{75, 90}) {
			t.Errorf("warning_levels = %v, want [75 90]", levels)
		}
		if model.Threshold != nil {
			t.Errorf("threshold block = %+v, want nil", model.Threshold)
		}
		assertNull(t, model, "period_start_date", "period_end_date", "period_repeats",
			"trend_basis", "trend_growth_pct", "forecast_recovery_buffer_pct")
	})

	t.Run("threshold over a custom period", func(t *testing.T) {
		m := decodeMonitor(t, thresholdMonitorJSON)
		m.EvaluationBasis = strPtr("custom_period")
		m.PeriodStartDate = strPtr("2027-01-01")
		m.PeriodEndDate = strPtr("2027-03-31")
		repeats := true
		m.PeriodRepeats = &repeats
		var model MonitorResourceModel
		var diags diag.Diagnostics
		flattenMonitor(ctx, m, &model, &diags)
		if model.PeriodStartDate.ValueString() != "2027-01-01" || model.PeriodEndDate.ValueString() != "2027-03-31" ||
			!model.PeriodRepeats.ValueBool() {
			t.Errorf("period = %v to %v, repeats %v", model.PeriodStartDate, model.PeriodEndDate, model.PeriodRepeats)
		}
	})

	t.Run("period_repeats false from the API", func(t *testing.T) {
		m := decodeMonitor(t, thresholdMonitorJSON)
		repeats := false
		m.PeriodRepeats = &repeats
		var diags diag.Diagnostics

		var imported MonitorResourceModel
		flattenMonitor(ctx, m, &imported, &diags)
		if !imported.PeriodRepeats.IsNull() {
			t.Errorf("period_repeats = %v, want null when config never set it", imported.PeriodRepeats)
		}

		configured := MonitorResourceModel{PeriodRepeats: types.BoolValue(false)}
		flattenMonitor(ctx, m, &configured, &diags)
		if configured.PeriodRepeats.IsNull() || configured.PeriodRepeats.ValueBool() {
			t.Errorf("period_repeats = %v, want false", configured.PeriodRepeats)
		}
	})

	t.Run("settings the API reports for another type stay out of state", func(t *testing.T) {
		m := decodeMonitor(t, forecastMonitorJSON)
		m.EvaluationBasis = strPtr("month_to_date")
		m.TrendBasis = strPtr("week_over_week")
		m.WarningLevels = []int64{50}
		m.Threshold = client.MonitorThreshold{MinCostImpact: floatPtr(100)}
		var model MonitorResourceModel
		var diags diag.Diagnostics
		flattenMonitor(ctx, m, &model, &diags)
		assertNull(t, model, "comparison_operator", "evaluation_basis", "warning_levels", "trend_basis")
		if model.Threshold != nil {
			t.Errorf("threshold block = %+v, want nil on a forecast monitor", model.Threshold)
		}
		if model.ThresholdTriggerValue.ValueFloat64() != 100000 {
			t.Errorf("threshold_trigger_value = %v, want 100000", model.ThresholdTriggerValue)
		}
	})

	t.Run("configured period_repeats false survives the API leaving it out", func(t *testing.T) {
		model := MonitorResourceModel{PeriodRepeats: types.BoolValue(false)}
		var diags diag.Diagnostics
		flattenMonitor(ctx, decodeMonitor(t, thresholdMonitorJSON), &model, &diags)
		if model.PeriodRepeats.IsNull() || model.PeriodRepeats.ValueBool() {
			t.Errorf("period_repeats = %v, want false", model.PeriodRepeats)
		}

		model = MonitorResourceModel{PeriodRepeats: types.BoolValue(true)}
		flattenMonitor(ctx, decodeMonitor(t, thresholdMonitorJSON), &model, &diags)
		if !model.PeriodRepeats.IsNull() {
			t.Errorf("period_repeats = %v, want null once the API no longer reports it", model.PeriodRepeats)
		}
	})

	t.Run("threshold without warning levels", func(t *testing.T) {
		m := decodeMonitor(t, thresholdMonitorJSON)
		m.WarningLevels = []int64{}
		var model MonitorResourceModel
		var diags diag.Diagnostics
		flattenMonitor(ctx, m, &model, &diags)
		assertNull(t, model, "warning_levels")
	})

	t.Run("trend", func(t *testing.T) {
		model := flatten(t, trendMonitorJSON)
		if model.DetectionType.ValueString() != "trend" || model.TrendBasis.ValueString() != "month_over_month" ||
			model.TrendGrowthPct.ValueFloat64() != 20 {
			t.Errorf("trend settings = %+v", model)
		}
		if model.Threshold == nil || model.Threshold.MinCostImpact.ValueFloat64() != 1000 ||
			!model.Threshold.Percentage.IsNull() || !model.Threshold.Operator.IsNull() {
			t.Errorf("threshold = %+v, want min_cost_impact 1000 only", model.Threshold)
		}
		assertNull(t, model, "comparison_operator", "evaluation_basis", "threshold_trigger_value", "warning_levels",
			"forecast_recovery_buffer_pct")
	})

	t.Run("forecast", func(t *testing.T) {
		model := flatten(t, forecastMonitorJSON)
		if model.DetectionType.ValueString() != "forecast" || model.ThresholdTriggerValue.ValueFloat64() != 100000 ||
			model.ForecastRecoveryBufferPct.ValueFloat64() != 5 {
			t.Errorf("forecast settings = %+v", model)
		}
		assertNull(t, model, "comparison_operator", "evaluation_basis", "warning_levels", "trend_basis", "trend_growth_pct")
	})
}

func TestBuildCreateRequest(t *testing.T) {
	ctx := context.Background()
	base := func(detectionType string) MonitorResourceModel {
		return MonitorResourceModel{
			Name:                      types.StringValue("m"),
			DetectionType:             types.StringValue(detectionType),
			CostType:                  types.StringValue("REAL_COST"),
			Enabled:                   types.BoolValue(true),
			Filter:                    types.MapNull(filterElementType),
			GroupBy:                   types.ListNull(types.StringType),
			WarningLevels:             types.SetNull(types.Int64Type),
			TrendBasis:                types.StringNull(),
			ForecastRecoveryBufferPct: types.Float64Null(),
		}
	}
	const common = `"monitor_name":"m","detection_type":%q,"cost_type":"REAL_COST","is_enabled":true`

	cases := []struct {
		name          string
		detectionType string
		mutate        func(*MonitorResourceModel)
		want          string
	}{
		{"anomaly sends no other type's settings", "anomaly", func(*MonitorResourceModel) {}, ``},
		{"threshold", "threshold", func(m *MonitorResourceModel) {
			m.ComparisonOperator = types.StringValue("above")
			m.EvaluationBasis = types.StringValue("rolling_7d")
			m.ThresholdTriggerValue = types.Float64Value(10000)
			m.WarningLevels, _ = types.SetValueFrom(ctx, types.Int64Type, []int64{90, 75})
		}, `,"comparison_operator":"above","evaluation_basis":"rolling_7d","threshold_trigger_value":10000,"warning_levels":[75,90]`},
		{"threshold over a custom period", "threshold", func(m *MonitorResourceModel) {
			m.ComparisonOperator = types.StringValue("above")
			m.EvaluationBasis = types.StringValue("custom_period")
			m.ThresholdTriggerValue = types.Float64Value(10000)
			m.PeriodStartDate = types.StringValue("2027-01-01")
			m.PeriodEndDate = types.StringValue("2027-03-31")
			m.PeriodRepeats = types.BoolValue(true)
		}, `,"comparison_operator":"above","evaluation_basis":"custom_period","threshold_trigger_value":10000,"period_start_date":"2027-01-01","period_end_date":"2027-03-31","period_repeats":true`},
		{"trend without a threshold block sends an empty threshold", "trend", func(m *MonitorResourceModel) {
			m.TrendBasis = types.StringValue("week_over_week")
			m.TrendGrowthPct = types.Float64Value(20)
		}, `,"threshold":{},"trend_basis":"week_over_week","trend_growth_pct":20`},
		{"trend with a minimum", "trend", func(m *MonitorResourceModel) {
			m.TrendBasis = types.StringValue("rolling_30d")
			m.TrendGrowthPct = types.Float64Value(0)
			m.Threshold = &MonitorThresholdModel{MinCostImpact: types.Float64Value(500)}
		}, `,"threshold":{"min_cost_impact":500},"trend_basis":"rolling_30d","trend_growth_pct":0`},
		{"forecast", "forecast", func(m *MonitorResourceModel) {
			m.ThresholdTriggerValue = types.Float64Value(100000)
			m.ForecastRecoveryBufferPct = types.Float64Value(5)
		}, `,"threshold_trigger_value":100000,"forecast_recovery_buffer_pct":5`},
		{"unknown defaults are left to the API", "trend", func(m *MonitorResourceModel) {
			m.TrendBasis = types.StringUnknown()
			m.ForecastRecoveryBufferPct = types.Float64Unknown()
			m.TrendGrowthPct = types.Float64Value(20)
		}, `,"threshold":{},"trend_growth_pct":20`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := base(tc.detectionType)
			tc.mutate(&m)
			var diags diag.Diagnostics
			got, err := json.Marshal(buildCreateRequest(ctx, m, &diags))
			if err != nil || diags.HasError() {
				t.Fatal(err, diags)
			}
			want := "{" + fmt.Sprintf(common, tc.detectionType) + tc.want + "}"
			if string(got) != want {
				t.Errorf("got  %s\nwant %s", got, want)
			}
		})
	}
}

func TestBuildUpdateRequest_DetectionSettings(t *testing.T) {
	ctx := context.Background()
	var diags diag.Diagnostics
	stateOf := func(s string) MonitorResourceModel {
		var state MonitorResourceModel
		flattenMonitor(ctx, decodeMonitor(t, s), &state, &diags)
		return state
	}

	t.Run("threshold amount and window", func(t *testing.T) {
		state := stateOf(thresholdMonitorJSON)
		plan := state
		plan.ThresholdTriggerValue = types.Float64Value(5000)
		plan.EvaluationBasis = types.StringValue("month_to_date")
		req, changed := buildUpdateRequest(ctx, plan, state, &diags)
		assertJSON(t, req, changed, `{"evaluation_basis":"month_to_date","threshold_trigger_value":5000}`)
	})

	t.Run("removing warning levels clears them", func(t *testing.T) {
		state := stateOf(thresholdMonitorJSON)
		plan := state
		plan.WarningLevels = types.SetNull(types.Int64Type)
		req, changed := buildUpdateRequest(ctx, plan, state, &diags)
		assertJSON(t, req, changed, `{"warning_levels":[]}`)
	})

	t.Run("removing the period end and repeat clears them", func(t *testing.T) {
		state := stateOf(thresholdMonitorJSON)
		state.EvaluationBasis = types.StringValue("custom_period")
		state.PeriodStartDate = types.StringValue("2027-01-01")
		state.PeriodEndDate = types.StringValue("2027-03-31")
		state.PeriodRepeats = types.BoolValue(true)
		plan := state
		plan.PeriodStartDate = types.StringValue("2027-02-01")
		plan.PeriodEndDate = types.StringNull()
		plan.PeriodRepeats = types.BoolNull()
		req, changed := buildUpdateRequest(ctx, plan, state, &diags)
		assertJSON(t, req, changed, `{"period_start_date":"2027-02-01","period_end_date":null,"period_repeats":null}`)
	})

	t.Run("period_repeats null and false are the same setting", func(t *testing.T) {
		state := stateOf(thresholdMonitorJSON)
		plan := state
		plan.PeriodRepeats = types.BoolValue(false)
		if _, changed := buildUpdateRequest(ctx, plan, state, &diags); changed {
			t.Error("changed = true, want false")
		}
	})

	t.Run("turning period_repeats off", func(t *testing.T) {
		state := stateOf(thresholdMonitorJSON)
		state.PeriodRepeats = types.BoolValue(true)
		plan := state
		plan.PeriodRepeats = types.BoolValue(false)
		req, changed := buildUpdateRequest(ctx, plan, state, &diags)
		assertJSON(t, req, changed, `{"period_repeats":false}`)
	})

	t.Run("leaving a custom period clears its start", func(t *testing.T) {
		state := stateOf(thresholdMonitorJSON)
		state.EvaluationBasis = types.StringValue("custom_period")
		state.PeriodStartDate = types.StringValue("2027-01-01")
		plan := state
		plan.EvaluationBasis = types.StringValue("month_to_date")
		plan.PeriodStartDate = types.StringNull()
		req, changed := buildUpdateRequest(ctx, plan, state, &diags)
		assertJSON(t, req, changed, `{"evaluation_basis":"month_to_date","period_start_date":null}`)
	})

	t.Run("trend settings and removed minimum", func(t *testing.T) {
		state := stateOf(trendMonitorJSON)
		plan := state
		plan.TrendBasis = types.StringValue("week_over_week")
		plan.TrendGrowthPct = types.Float64Value(35)
		plan.Threshold = nil
		req, changed := buildUpdateRequest(ctx, plan, state, &diags)
		assertJSON(t, req, changed, `{"threshold":{},"trend_basis":"week_over_week","trend_growth_pct":35}`)
	})

	t.Run("forecast buffer", func(t *testing.T) {
		state := stateOf(forecastMonitorJSON)
		plan := state
		plan.ForecastRecoveryBufferPct = types.Float64Value(10)
		req, changed := buildUpdateRequest(ctx, plan, state, &diags)
		assertJSON(t, req, changed, `{"forecast_recovery_buffer_pct":10}`)
	})

	if diags.HasError() {
		t.Fatal(diags)
	}
}

func TestFlattenMonitor_RejectsMultipleSlackChannels(t *testing.T) {
	m := decodeMonitor(t, minimalMonitorJSON)
	m.NotificationChannels = []client.NotificationChannel{
		{ChannelType: "slack", Recipients: []string{"C0123ABCD9", "C0123ABCD8"}},
	}

	var model MonitorResourceModel
	var diags diag.Diagnostics
	flattenMonitor(context.Background(), m, &model, &diags)

	if !diags.HasError() || !strings.Contains(diags.Errors()[0].Summary(), "more than one Slack channel") {
		t.Fatalf("want a multiple-Slack-channel error, got %v", diags)
	}
}

func TestBuildUpdateRequest_SendsOnlyChangedFields(t *testing.T) {
	ctx := context.Background()
	var state MonitorResourceModel
	var diags diag.Diagnostics
	m := decodeMonitor(t, minimalMonitorJSON)
	m.FilterSet = map[string][]*string{"CZ:Service": {strPtr("AmazonS3")}}
	m.GroupBy = []string{"CZ:Account"}
	m.Threshold = client.MonitorThreshold{MinCostImpact: floatPtr(100)}
	m.Description = strPtr("old")
	flattenMonitor(ctx, m, &state, &diags)

	t.Run("no change", func(t *testing.T) {
		_, changed := buildUpdateRequest(ctx, state, state, &diags)
		if changed {
			t.Error("changed = true, want false")
		}
	})

	t.Run("rename leaves filter out", func(t *testing.T) {
		plan := state
		plan.Name = types.StringValue("renamed")
		req, changed := buildUpdateRequest(ctx, plan, state, &diags)
		assertJSON(t, req, changed, `{"monitor_name":"renamed"}`)
	})

	t.Run("removing optional fields clears them", func(t *testing.T) {
		plan := state
		plan.Description = types.StringNull()
		plan.Filter = types.MapNull(filterElementType)
		plan.GroupBy = types.ListNull(types.StringType)
		plan.Threshold = nil
		req, changed := buildUpdateRequest(ctx, plan, state, &diags)
		assertJSON(t, req, changed, `{"description":null,"filter_set":{},"group_by":[],"threshold":{}}`)
	})

	if diags.HasError() {
		t.Fatal(diags)
	}
}

func assertJSON(t *testing.T, req client.UpdateMonitorRequest, changed bool, want string) {
	t.Helper()
	if !changed {
		t.Error("changed = false, want true")
	}
	got, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestCheckManageable(t *testing.T) {
	m := decodeMonitor(t, minimalMonitorJSON)
	if d := checkManageable(m); d.HasError() {
		t.Errorf("user anomaly monitor rejected: %v", d)
	}

	m.OwnerID = "system"
	if d := checkManageable(m); !d.HasError() {
		t.Error("system monitor accepted")
	}

	for _, s := range []string{thresholdMonitorJSON, trendMonitorJSON, forecastMonitorJSON} {
		m = decodeMonitor(t, s)
		if d := checkManageable(m); d.HasError() {
			t.Errorf("%s monitor rejected: %v", m.DetectionType, d)
		}
	}

	m = decodeMonitor(t, minimalMonitorJSON)
	m.DetectionType = "a_type_added_later"
	if d := checkManageable(m); !d.HasError() {
		t.Error("monitor of an unknown detection type accepted")
	}
}

func TestValidateMonitor(t *testing.T) {
	ctx := context.Background()
	valid := func() MonitorResourceModel {
		return MonitorResourceModel{
			Name:        types.StringValue("ok"),
			Description: types.StringNull(),
			CostType:    types.StringValue("REAL_COST"),
			GroupBy:     types.ListNull(types.StringType),
		}
	}
	emails := func(addrs ...string) types.Set {
		v, _ := types.SetValueFrom(ctx, types.StringType, addrs)
		return v
	}
	threshold := func(minImpact, pct *float64, op *string) *MonitorThresholdModel {
		return &MonitorThresholdModel{
			MinCostImpact: types.Float64PointerValue(minImpact),
			Percentage:    types.Float64PointerValue(pct),
			Operator:      types.StringPointerValue(op),
		}
	}

	levels := func(values ...int64) types.Set {
		v, _ := types.SetValueFrom(ctx, types.Int64Type, append([]int64{}, values...))
		return v
	}
	validMonitorThen := func(base func(*MonitorResourceModel)) func(func(*MonitorResourceModel)) func(*MonitorResourceModel) {
		return func(change func(*MonitorResourceModel)) func(*MonitorResourceModel) {
			return func(m *MonitorResourceModel) {
				base(m)
				if change != nil {
					change(m)
				}
			}
		}
	}
	thresholdMonitor := validMonitorThen(func(m *MonitorResourceModel) {
		m.DetectionType = types.StringValue("threshold")
		m.ComparisonOperator = types.StringValue("above")
		m.EvaluationBasis = types.StringValue("rolling_7d")
		m.ThresholdTriggerValue = types.Float64Value(10000)
	})
	customPeriod := validMonitorThen(func(m *MonitorResourceModel) {
		m.DetectionType = types.StringValue("threshold")
		m.ComparisonOperator = types.StringValue("above")
		m.EvaluationBasis = types.StringValue("custom_period")
		m.ThresholdTriggerValue = types.Float64Value(10000)
		m.PeriodStartDate = types.StringValue("2027-01-01")
	})
	trendMonitor := validMonitorThen(func(m *MonitorResourceModel) {
		m.DetectionType = types.StringValue("trend")
		m.TrendGrowthPct = types.Float64Value(20)
	})
	forecastMonitor := validMonitorThen(func(m *MonitorResourceModel) {
		m.DetectionType = types.StringValue("forecast")
		m.ThresholdTriggerValue = types.Float64Value(100000)
	})

	cases := []struct {
		name    string
		mutate  func(*MonitorResourceModel)
		wantErr string
	}{
		{"valid", func(*MonitorResourceModel) {}, ""},
		{"bad cost type", func(m *MonitorResourceModel) { m.CostType = types.StringValue("NOPE") }, "Invalid cost type"},
		{"two group_by", func(m *MonitorResourceModel) {
			m.GroupBy, _ = types.ListValueFrom(ctx, types.StringType, []string{"a", "b"})
		}, "Too many group_by"},
		{"empty threshold", func(m *MonitorResourceModel) { m.Threshold = threshold(nil, nil, nil) }, "Empty threshold"},
		{"both limits without operator", func(m *MonitorResourceModel) {
			m.Threshold = threshold(floatPtr(1), floatPtr(5), nil)
		}, "Missing operator"},
		{"operator with one limit", func(m *MonitorResourceModel) {
			m.Threshold = threshold(floatPtr(1), nil, strPtr("AND"))
		}, "Unexpected operator"},
		{"both limits with operator", func(m *MonitorResourceModel) {
			m.Threshold = threshold(floatPtr(1), floatPtr(5), strPtr("OR"))
		}, ""},
		{"zero percentage", func(m *MonitorResourceModel) { m.Threshold = threshold(nil, floatPtr(0), nil) }, "Invalid percentage"},
		{"percentage below API minimum", func(m *MonitorResourceModel) { m.Threshold = threshold(nil, floatPtr(0.005), nil) }, "Invalid percentage"},
		{"percentage at API minimum", func(m *MonitorResourceModel) { m.Threshold = threshold(nil, floatPtr(0.01), nil) }, ""},
		{"percentage above API maximum", func(m *MonitorResourceModel) { m.Threshold = threshold(nil, floatPtr(1e12+1), nil) }, "Invalid percentage"},
		{"min_cost_impact at API maximum", func(m *MonitorResourceModel) { m.Threshold = threshold(floatPtr(1e12), nil, nil) }, ""},
		{"min_cost_impact above API maximum", func(m *MonitorResourceModel) { m.Threshold = threshold(floatPtr(1e12+1), nil, nil) }, "Invalid min_cost_impact"},
		{"negative min_cost_impact", func(m *MonitorResourceModel) { m.Threshold = threshold(floatPtr(-1), nil, nil) }, "Invalid min_cost_impact"},
		{"empty notifications", func(m *MonitorResourceModel) {
			m.Notifications = &MonitorNotificationsModel{Email: types.SetNull(types.StringType), SlackChannelID: types.StringNull()}
		}, "Empty notifications"},
		{"mixed-case email", func(m *MonitorResourceModel) {
			m.Notifications = &MonitorNotificationsModel{Email: emails("Ops@Example.com"), SlackChannelID: types.StringNull()}
		}, "must be lowercase"},
		{"slack channel name", func(m *MonitorResourceModel) {
			m.Notifications = &MonitorNotificationsModel{Email: types.SetNull(types.StringType), SlackChannelID: types.StringValue("#finops")}
		}, "Invalid Slack channel ID"},
		{"valid notifications", func(m *MonitorResourceModel) {
			m.Notifications = &MonitorNotificationsModel{Email: emails("ops@example.com"), SlackChannelID: types.StringValue("C0123ABCD9")}
		}, ""},

		{"unknown detection type", func(m *MonitorResourceModel) { m.DetectionType = types.StringValue("budget") }, "Invalid detection type"},
		{"explicit anomaly", func(m *MonitorResourceModel) { m.DetectionType = types.StringValue("anomaly") }, ""},
		{"threshold setting on an anomaly monitor", func(m *MonitorResourceModel) {
			m.ThresholdTriggerValue = types.Float64Value(10000)
		}, "Unexpected threshold_trigger_value"},
		{"trend setting on an anomaly monitor", func(m *MonitorResourceModel) {
			m.TrendGrowthPct = types.Float64Value(20)
		}, "Unexpected trend_growth_pct"},

		{"valid threshold", thresholdMonitor(nil), ""},
		{"threshold with warning levels", thresholdMonitor(func(m *MonitorResourceModel) { m.WarningLevels = levels(75, 90) }), ""},
		{"threshold without comparison_operator", thresholdMonitor(func(m *MonitorResourceModel) {
			m.ComparisonOperator = types.StringNull()
		}), "Missing comparison_operator"},
		{"threshold without evaluation_basis", thresholdMonitor(func(m *MonitorResourceModel) {
			m.EvaluationBasis = types.StringNull()
		}), "Missing evaluation_basis"},
		{"threshold without amount", thresholdMonitor(func(m *MonitorResourceModel) {
			m.ThresholdTriggerValue = types.Float64Null()
		}), "Missing threshold_trigger_value"},
		{"threshold with unknown amount", thresholdMonitor(func(m *MonitorResourceModel) {
			m.ThresholdTriggerValue = types.Float64Unknown()
		}), ""},
		{"threshold with bad operator", thresholdMonitor(func(m *MonitorResourceModel) {
			m.ComparisonOperator = types.StringValue("over")
		}), "Invalid comparison_operator"},
		{"threshold with bad window", thresholdMonitor(func(m *MonitorResourceModel) {
			m.EvaluationBasis = types.StringValue("rolling_3d")
		}), "Invalid evaluation_basis"},
		{"threshold with zero amount", thresholdMonitor(func(m *MonitorResourceModel) {
			m.ThresholdTriggerValue = types.Float64Value(0)
		}), "Invalid threshold_trigger_value"},
		{"threshold with a threshold block", thresholdMonitor(func(m *MonitorResourceModel) {
			m.Threshold = threshold(floatPtr(100), nil, nil)
		}), "Unexpected threshold"},
		{"threshold with a trend setting", thresholdMonitor(func(m *MonitorResourceModel) {
			m.TrendBasis = types.StringValue("rolling_30d")
		}), "Unexpected trend_basis"},
		{"warning levels on a below monitor", thresholdMonitor(func(m *MonitorResourceModel) {
			m.ComparisonOperator = types.StringValue("below")
			m.WarningLevels = levels(80)
		}), "Unexpected warning_levels"},
		{"warning level of 100", thresholdMonitor(func(m *MonitorResourceModel) { m.WarningLevels = levels(100) }), "Invalid warning_levels"},
		{"warning level of 0", thresholdMonitor(func(m *MonitorResourceModel) { m.WarningLevels = levels(0) }), "Invalid warning_levels"},
		{"six warning levels", thresholdMonitor(func(m *MonitorResourceModel) {
			m.WarningLevels = levels(10, 20, 30, 40, 50, 60)
		}), "Invalid warning_levels"},
		{"empty warning levels", thresholdMonitor(func(m *MonitorResourceModel) { m.WarningLevels = levels() }), "Invalid warning_levels"},

		{"null warning level", thresholdMonitor(func(m *MonitorResourceModel) {
			m.WarningLevels, _ = types.SetValue(types.Int64Type, []attr.Value{types.Int64Value(50), types.Int64Null()})
		}), "Invalid warning_levels"},
		{"warning levels at their limits", thresholdMonitor(func(m *MonitorResourceModel) {
			m.WarningLevels = levels(1, 25, 50, 75, 99)
		}), ""},
		{"threshold amount at API minimum", thresholdMonitor(func(m *MonitorResourceModel) {
			m.ThresholdTriggerValue = types.Float64Value(0.01)
		}), ""},
		{"threshold amount above API maximum", thresholdMonitor(func(m *MonitorResourceModel) {
			m.ThresholdTriggerValue = types.Float64Value(1e12 + 1)
		}), "Invalid threshold_trigger_value"},

		{"unknown detection type value with other types' settings", func(m *MonitorResourceModel) {
			m.DetectionType = types.StringUnknown()
			m.ThresholdTriggerValue = types.Float64Value(10000)
			m.TrendGrowthPct = types.Float64Value(20)
		}, ""},
		{"threshold with every setting unknown", func(m *MonitorResourceModel) {
			m.DetectionType = types.StringValue("threshold")
			m.ComparisonOperator = types.StringUnknown()
			m.EvaluationBasis = types.StringUnknown()
			m.ThresholdTriggerValue = types.Float64Unknown()
			m.WarningLevels = types.SetUnknown(types.Int64Type)
			m.PeriodStartDate = types.StringUnknown()
			m.PeriodEndDate = types.StringUnknown()
			m.PeriodRepeats = types.BoolUnknown()
		}, ""},
		{"unknown window with period dates", thresholdMonitor(func(m *MonitorResourceModel) {
			m.EvaluationBasis = types.StringUnknown()
			m.PeriodStartDate = types.StringValue("2027-01-01")
		}), ""},
		{"unknown operator with warning levels", thresholdMonitor(func(m *MonitorResourceModel) {
			m.ComparisonOperator = types.StringUnknown()
			m.WarningLevels = levels(80)
		}), ""},
		{"unknown warning level", thresholdMonitor(func(m *MonitorResourceModel) {
			m.WarningLevels, _ = types.SetValue(types.Int64Type, []attr.Value{types.Int64Value(50), types.Int64Unknown()})
		}), ""},
		{"trend with unknown growth and no threshold", trendMonitor(func(m *MonitorResourceModel) {
			m.TrendGrowthPct = types.Float64Unknown()
		}), ""},
		{"zero growth with unknown minimum", trendMonitor(func(m *MonitorResourceModel) {
			m.TrendGrowthPct = types.Float64Value(0)
			m.Threshold = &MonitorThresholdModel{MinCostImpact: types.Float64Unknown()}
		}), ""},
		{"trend with negative minimum", trendMonitor(func(m *MonitorResourceModel) {
			m.Threshold = threshold(floatPtr(-1), nil, nil)
		}), "Invalid min_cost_impact"},
		{"trend with minimum above API maximum", trendMonitor(func(m *MonitorResourceModel) {
			m.Threshold = threshold(floatPtr(1e12+1), nil, nil)
		}), "Invalid min_cost_impact"},
		{"forecast with a threshold window", forecastMonitor(func(m *MonitorResourceModel) {
			m.EvaluationBasis = types.StringValue("month_to_date")
		}), "Unexpected evaluation_basis"},
		{"forecast buffer at its limits", forecastMonitor(func(m *MonitorResourceModel) {
			m.ForecastRecoveryBufferPct = types.Float64Value(0)
		}), ""},

		{"valid custom period", customPeriod(nil), ""},
		{"custom period with end and repeat", customPeriod(func(m *MonitorResourceModel) {
			m.PeriodEndDate = types.StringValue("2027-03-31")
			m.PeriodRepeats = types.BoolValue(true)
		}), ""},
		{"custom period of one day", customPeriod(func(m *MonitorResourceModel) {
			m.PeriodEndDate = types.StringValue("2027-01-01")
		}), ""},
		{"custom period without start", customPeriod(func(m *MonitorResourceModel) {
			m.PeriodStartDate = types.StringNull()
		}), "Missing period_start_date"},
		{"custom period with a timestamp", customPeriod(func(m *MonitorResourceModel) {
			m.PeriodStartDate = types.StringValue("2027-01-01T00:00:00Z")
		}), "Invalid period_start_date"},
		{"custom period with an impossible date", customPeriod(func(m *MonitorResourceModel) {
			m.PeriodEndDate = types.StringValue("2027-02-30")
		}), "Invalid period_end_date"},
		{"custom period ending before it starts", customPeriod(func(m *MonitorResourceModel) {
			m.PeriodEndDate = types.StringValue("2026-12-31")
		}), "Invalid period_end_date"},
		{"repeating custom period without end", customPeriod(func(m *MonitorResourceModel) {
			m.PeriodRepeats = types.BoolValue(true)
		}), "Missing period_end_date"},
		{"non-repeating custom period without end", customPeriod(func(m *MonitorResourceModel) {
			m.PeriodRepeats = types.BoolValue(false)
		}), ""},
		{"below custom period without end", customPeriod(func(m *MonitorResourceModel) {
			m.ComparisonOperator = types.StringValue("below")
		}), "Missing period_end_date"},
		{"period dates on a rolling window", thresholdMonitor(func(m *MonitorResourceModel) {
			m.PeriodStartDate = types.StringValue("2027-01-01")
		}), "Unexpected period_start_date"},
		{"period_repeats on month_to_date", thresholdMonitor(func(m *MonitorResourceModel) {
			m.EvaluationBasis = types.StringValue("month_to_date")
			m.PeriodRepeats = types.BoolValue(true)
		}), "Unexpected period_repeats"},
		{"period dates on a trend monitor", trendMonitor(func(m *MonitorResourceModel) {
			m.PeriodStartDate = types.StringValue("2027-01-01")
		}), "Unexpected period_start_date"},

		{"valid trend", trendMonitor(nil), ""},
		{"trend with basis and minimum", trendMonitor(func(m *MonitorResourceModel) {
			m.TrendBasis = types.StringValue("month_over_month")
			m.Threshold = threshold(floatPtr(1000), nil, nil)
		}), ""},
		{"trend without growth", trendMonitor(func(m *MonitorResourceModel) { m.TrendGrowthPct = types.Float64Null() }), "Missing trend_growth_pct"},
		{"trend with bad basis", trendMonitor(func(m *MonitorResourceModel) {
			m.TrendBasis = types.StringValue("day_over_day")
		}), "Invalid trend_basis"},
		{"trend with tiny growth", trendMonitor(func(m *MonitorResourceModel) {
			m.TrendGrowthPct = types.Float64Value(0.001)
		}), "Invalid trend_growth_pct"},
		{"trend with percentage threshold", trendMonitor(func(m *MonitorResourceModel) {
			m.Threshold = threshold(floatPtr(100), floatPtr(10), strPtr("AND"))
		}), "Unexpected threshold setting"},
		{"trend with empty threshold", trendMonitor(func(m *MonitorResourceModel) {
			m.Threshold = threshold(nil, nil, nil)
		}), "Empty threshold"},
		{"zero growth without a minimum", trendMonitor(func(m *MonitorResourceModel) {
			m.TrendGrowthPct = types.Float64Value(0)
		}), "Missing threshold"},
		{"zero growth with a zero minimum", trendMonitor(func(m *MonitorResourceModel) {
			m.TrendGrowthPct = types.Float64Value(0)
			m.Threshold = threshold(floatPtr(0), nil, nil)
		}), "Invalid min_cost_impact"},
		{"zero growth with a minimum", trendMonitor(func(m *MonitorResourceModel) {
			m.TrendGrowthPct = types.Float64Value(0)
			m.Threshold = threshold(floatPtr(500), nil, nil)
		}), ""},
		{"trend with a threshold setting", trendMonitor(func(m *MonitorResourceModel) {
			m.EvaluationBasis = types.StringValue("rolling_7d")
		}), "Unexpected evaluation_basis"},

		{"valid forecast", forecastMonitor(nil), ""},
		{"forecast with buffer", forecastMonitor(func(m *MonitorResourceModel) {
			m.ForecastRecoveryBufferPct = types.Float64Value(10)
		}), ""},
		{"forecast without amount", forecastMonitor(func(m *MonitorResourceModel) {
			m.ThresholdTriggerValue = types.Float64Null()
		}), "Missing threshold_trigger_value"},
		{"forecast with buffer over 100", forecastMonitor(func(m *MonitorResourceModel) {
			m.ForecastRecoveryBufferPct = types.Float64Value(101)
		}), "Invalid forecast_recovery_buffer_pct"},
		{"forecast with group_by", forecastMonitor(func(m *MonitorResourceModel) {
			m.GroupBy, _ = types.ListValueFrom(ctx, types.StringType, []string{"services"})
		}), "Unexpected group_by"},
		{"forecast with comparison_operator", forecastMonitor(func(m *MonitorResourceModel) {
			m.ComparisonOperator = types.StringValue("above")
		}), "Unexpected comparison_operator"},
		{"forecast with a threshold block", forecastMonitor(func(m *MonitorResourceModel) {
			m.Threshold = threshold(floatPtr(100), nil, nil)
		}), "Unexpected threshold"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := valid()
			tc.mutate(&m)
			diags := validateMonitor(ctx, m)
			if tc.wantErr == "" {
				if diags.HasError() {
					t.Errorf("unexpected errors: %v", diags)
				}
				return
			}
			for _, d := range diags.Errors() {
				if strings.Contains(d.Summary(), tc.wantErr) {
					return
				}
			}
			t.Errorf("want error containing %q, got %v", tc.wantErr, diags)
		})
	}
}

func strPtr(s string) *string     { return &s }
func floatPtr(f float64) *float64 { return &f }
