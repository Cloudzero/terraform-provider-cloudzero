//  SPDX-FileCopyrightText: Copyright (c) CloudZero, Inc. or its affiliates. All Rights Reserved.
//  SPDX-License-Identifier: Apache-2.0

package monitor

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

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
	if !model.WarningLevels.IsNull() {
		t.Errorf("warning_levels = %v, want null", model.WarningLevels)
	}
	if model.DetectionType.ValueString() != "anomaly" {
		t.Errorf("detection_type = %v, want anomaly", model.DetectionType)
	}
	if !model.ComparisonOperator.IsNull() || !model.EvaluationBasis.IsNull() || !model.ThresholdTriggerValue.IsNull() {
		t.Errorf("threshold monitor fields should be null on anomaly monitor")
	}
	if !model.TrendBasis.IsNull() || !model.TrendGrowthPct.IsNull() {
		t.Errorf("trend monitor fields should be null on anomaly monitor")
	}
	if !model.ForecastHorizon.IsNull() || !model.ForecastRecoveryBufferPct.IsNull() {
		t.Errorf("forecast monitor fields should be null on anomaly monitor")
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
	emptyWarnings, _ := types.ListValueFrom(ctx, types.Int64Type, []int64{})
	model := MonitorResourceModel{Filter: emptyFilter, GroupBy: emptyGroupBy, WarningLevels: emptyWarnings}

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
	if !model.WarningLevels.Equal(emptyWarnings) {
		t.Errorf("warning_levels = %v, want empty list", model.WarningLevels)
	}
}

func TestFlattenMonitor_ThresholdTrendForecastFields(t *testing.T) {
	ctx := context.Background()

	t.Run("threshold monitor", func(t *testing.T) {
		raw := `{
			"monitor_id": "m-thresh",
			"monitor_name": "threshold",
			"description": null,
			"detection_type": "threshold",
			"cost_type": "REAL_COST",
			"filter_set": {},
			"group_by": [],
			"is_enabled": true,
			"comparison_operator": "above",
			"evaluation_basis": "rolling_7d",
			"threshold_trigger_value": 4000,
			"warning_levels": [50, 80],
			"notification_channels": [],
			"owner_id": "Set via API",
			"created_at": "2026-10-30T00:00:00Z",
			"updated_at": "2026-10-30T00:00:00Z"
		}`
		var model MonitorResourceModel
		var diags diag.Diagnostics
		flattenMonitor(ctx, decodeMonitor(t, raw), &model, &diags)
		if diags.HasError() {
			t.Fatal(diags)
		}
		if model.DetectionType.ValueString() != "threshold" ||
			model.ComparisonOperator.ValueString() != "above" ||
			model.EvaluationBasis.ValueString() != "rolling_7d" ||
			model.ThresholdTriggerValue.ValueFloat64() != 4000 ||
			len(model.WarningLevels.Elements()) != 2 {
			t.Errorf("unexpected threshold model: %+v", model)
		}
		if model.Threshold != nil {
			t.Errorf("threshold block = %+v, want nil", model.Threshold)
		}
	})

	t.Run("trend monitor", func(t *testing.T) {
		raw := `{
			"monitor_id": "m-trend",
			"monitor_name": "trend",
			"description": null,
			"detection_type": "trend",
			"cost_type": "REAL_COST",
			"filter_set": {},
			"group_by": [],
			"is_enabled": true,
			"trend_basis": "month_over_month",
			"trend_growth_pct": 20,
			"threshold": {"min_cost_impact": 1000},
			"notification_channels": [],
			"owner_id": "Set via API",
			"created_at": "2026-10-30T00:00:00Z",
			"updated_at": "2026-10-30T00:00:00Z"
		}`
		var model MonitorResourceModel
		var diags diag.Diagnostics
		flattenMonitor(ctx, decodeMonitor(t, raw), &model, &diags)
		if diags.HasError() {
			t.Fatal(diags)
		}
		if model.DetectionType.ValueString() != "trend" ||
			model.TrendBasis.ValueString() != "month_over_month" ||
			model.TrendGrowthPct.ValueFloat64() != 20 ||
			model.Threshold == nil || model.Threshold.MinCostImpact.ValueFloat64() != 1000 {
			t.Errorf("unexpected trend model: %+v", model)
		}
	})

	t.Run("forecast monitor", func(t *testing.T) {
		raw := `{
			"monitor_id": "m-forecast",
			"monitor_name": "forecast",
			"description": null,
			"detection_type": "forecast",
			"cost_type": "REAL_COST",
			"filter_set": {},
			"group_by": [],
			"is_enabled": true,
			"comparison_operator": "above",
			"threshold_trigger_value": 100000,
			"forecast_horizon": "month_to_date",
			"forecast_recovery_buffer_pct": 5,
			"notification_channels": [],
			"owner_id": "Set via API",
			"created_at": "2026-10-30T00:00:00Z",
			"updated_at": "2026-10-30T00:00:00Z"
		}`
		var model MonitorResourceModel
		var diags diag.Diagnostics
		flattenMonitor(ctx, decodeMonitor(t, raw), &model, &diags)
		if diags.HasError() {
			t.Fatal(diags)
		}
		if model.DetectionType.ValueString() != "forecast" ||
			model.ComparisonOperator.ValueString() != "above" ||
			model.ThresholdTriggerValue.ValueFloat64() != 100000 ||
			model.ForecastHorizon.ValueString() != "month_to_date" ||
			model.ForecastRecoveryBufferPct.ValueFloat64() != 5 {
			t.Errorf("unexpected forecast model: %+v", model)
		}
	})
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

func TestBuildCreateRequest(t *testing.T) {
	ctx := context.Background()
	var diags diag.Diagnostics

	t.Run("anomaly monitor omits detection_type and empty threshold", func(t *testing.T) {
		plan := MonitorResourceModel{
			Name:          types.StringValue("anomaly"),
			DetectionType: types.StringValue("anomaly"),
			CostType:      types.StringValue("REAL_COST"),
			Enabled:       types.BoolValue(true),
		}
		req := buildCreateRequest(ctx, plan, &diags)
		got, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		want := `{"monitor_name":"anomaly","cost_type":"REAL_COST","is_enabled":true}`
		if string(got) != want {
			t.Errorf("got %s, want %s", got, want)
		}
	})

	t.Run("trend monitor without threshold sends empty threshold object to suppress API default", func(t *testing.T) {
		plan := MonitorResourceModel{
			Name:           types.StringValue("trend"),
			DetectionType:  types.StringValue("trend"),
			CostType:       types.StringValue("REAL_COST"),
			Enabled:        types.BoolValue(true),
			TrendBasis:     types.StringValue("week_over_week"),
			TrendGrowthPct: types.Float64Value(20),
		}
		req := buildCreateRequest(ctx, plan, &diags)
		got, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		want := `{"monitor_name":"trend","detection_type":"trend","cost_type":"REAL_COST","is_enabled":true,"threshold":{},"trend_basis":"week_over_week","trend_growth_pct":20}`
		if string(got) != want {
			t.Errorf("got %s, want %s", got, want)
		}
	})

	if diags.HasError() {
		t.Fatal(diags)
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

	t.Run("threshold monitor fields update and clear warning_levels", func(t *testing.T) {
		threshState := state
		threshState.WarningLevels, _ = types.ListValueFrom(ctx, types.Int64Type, []int64{50, 80})
		threshState.ComparisonOperator = types.StringValue("above")
		threshState.EvaluationBasis = types.StringValue("rolling_7d")
		threshState.ThresholdTriggerValue = types.Float64Value(4000)

		plan := threshState
		plan.EvaluationBasis = types.StringValue("rolling_14d")
		plan.ThresholdTriggerValue = types.Float64Value(5000)
		plan.WarningLevels = types.ListNull(types.Int64Type)

		req, changed := buildUpdateRequest(ctx, plan, threshState, &diags)
		assertJSON(t, req, changed, `{"evaluation_basis":"rolling_14d","threshold_trigger_value":5000,"warning_levels":[]}`)
	})

	t.Run("existing anomaly monitor upgraded from prior state without detection_type has no diff", func(t *testing.T) {
		priorState := state
		priorState.DetectionType = types.StringNull()
		plan := state
		plan.DetectionType = types.StringValue("anomaly")
		_, changed := buildUpdateRequest(ctx, plan, priorState, &diags)
		if changed {
			t.Error("changed = true for prior anomaly state without detection_type, want false")
		}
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
	for _, dt := range []string{"anomaly", "threshold", "trend", "forecast"} {
		m := decodeMonitor(t, minimalMonitorJSON)
		m.DetectionType = dt
		if d := checkManageable(m); d.HasError() {
			t.Errorf("user %s monitor rejected: %v", dt, d)
		}
	}

	m := decodeMonitor(t, minimalMonitorJSON)
	m.OwnerID = "system"
	if d := checkManageable(m); !d.HasError() {
		t.Error("system monitor accepted")
	}

	m = decodeMonitor(t, minimalMonitorJSON)
	m.DetectionType = "unknown_future_type"
	if d := checkManageable(m); !d.HasError() {
		t.Error("unknown monitor type accepted")
	}
}

func TestValidateMonitor(t *testing.T) {
	ctx := context.Background()
	valid := func() MonitorResourceModel {
		return MonitorResourceModel{
			Name:                      types.StringValue("ok"),
			Description:               types.StringNull(),
			DetectionType:             types.StringNull(),
			CostType:                  types.StringValue("REAL_COST"),
			GroupBy:                   types.ListNull(types.StringType),
			ComparisonOperator:        types.StringNull(),
			EvaluationBasis:           types.StringNull(),
			ThresholdTriggerValue:     types.Float64Null(),
			WarningLevels:             types.ListNull(types.Int64Type),
			TrendBasis:                types.StringNull(),
			TrendGrowthPct:            types.Float64Null(),
			ForecastHorizon:           types.StringNull(),
			ForecastRecoveryBufferPct: types.Float64Null(),
		}
	}
	validThreshold := func(m *MonitorResourceModel) {
		m.DetectionType = types.StringValue("threshold")
		m.ComparisonOperator = types.StringValue("above")
		m.EvaluationBasis = types.StringValue("rolling_7d")
		m.ThresholdTriggerValue = types.Float64Value(4000)
	}
	validTrend := func(m *MonitorResourceModel) {
		m.DetectionType = types.StringValue("trend")
		m.TrendGrowthPct = types.Float64Value(20)
	}
	validForecast := func(m *MonitorResourceModel) {
		m.DetectionType = types.StringValue("forecast")
		m.ThresholdTriggerValue = types.Float64Value(100000)
	}
	emails := func(addrs ...string) types.Set {
		v, _ := types.SetValueFrom(ctx, types.StringType, addrs)
		return v
	}
	warnings := func(levels ...int64) types.List {
		v, _ := types.ListValueFrom(ctx, types.Int64Type, levels)
		return v
	}
	threshold := func(minImpact, pct *float64, op *string) *MonitorThresholdModel {
		return &MonitorThresholdModel{
			MinCostImpact: types.Float64PointerValue(minImpact),
			Percentage:    types.Float64PointerValue(pct),
			Operator:      types.StringPointerValue(op),
		}
	}

	cases := []struct {
		name    string
		mutate  func(*MonitorResourceModel)
		wantErr string
	}{
		{"valid", func(*MonitorResourceModel) {}, ""},
		{"bad detection_type", func(m *MonitorResourceModel) { m.DetectionType = types.StringValue("nope") }, "Invalid detection_type"},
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
		{"anomaly rejects evaluation_basis", func(m *MonitorResourceModel) {
			m.EvaluationBasis = types.StringValue("rolling_7d")
		}, "Unexpected evaluation_basis"},
		{"valid threshold monitor", func(m *MonitorResourceModel) {
			validThreshold(m)
			m.WarningLevels = warnings(50, 80)
		}, ""},
		{"threshold monitor missing evaluation_basis", func(m *MonitorResourceModel) {
			validThreshold(m)
			m.EvaluationBasis = types.StringNull()
		}, "Missing evaluation_basis"},
		{"threshold monitor invalid evaluation_basis", func(m *MonitorResourceModel) {
			validThreshold(m)
			m.EvaluationBasis = types.StringValue("daily")
		}, "Invalid evaluation_basis"},
		{"threshold monitor missing comparison_operator", func(m *MonitorResourceModel) {
			validThreshold(m)
			m.ComparisonOperator = types.StringNull()
		}, "Missing comparison_operator"},
		{"threshold monitor missing trigger value", func(m *MonitorResourceModel) {
			validThreshold(m)
			m.ThresholdTriggerValue = types.Float64Null()
		}, "Missing threshold_trigger_value"},
		{"threshold monitor warning_levels with below", func(m *MonitorResourceModel) {
			validThreshold(m)
			m.ComparisonOperator = types.StringValue("below")
			m.WarningLevels = warnings(50)
		}, "Invalid warning_levels"},
		{"threshold monitor duplicate warning_levels", func(m *MonitorResourceModel) {
			validThreshold(m)
			m.WarningLevels = warnings(50, 50)
		}, "Duplicate warning_levels"},
		{"threshold monitor unsorted warning_levels", func(m *MonitorResourceModel) {
			validThreshold(m)
			m.WarningLevels = warnings(80, 50)
		}, "Unsorted warning_levels"},
		{"threshold monitor warning_levels out of bounds", func(m *MonitorResourceModel) {
			validThreshold(m)
			m.WarningLevels = warnings(100)
		}, "Invalid warning_levels value"},
		{"threshold monitor too many warning_levels", func(m *MonitorResourceModel) {
			validThreshold(m)
			m.WarningLevels = warnings(10, 20, 30, 40, 50, 60)
		}, "Too many warning_levels"},
		{"threshold monitor rejects threshold block", func(m *MonitorResourceModel) {
			validThreshold(m)
			m.Threshold = threshold(floatPtr(100), nil, nil)
		}, "Unexpected threshold block"},
		{"valid trend monitor", func(m *MonitorResourceModel) {
			validTrend(m)
			m.TrendBasis = types.StringValue("month_over_month")
			m.Threshold = threshold(floatPtr(500), nil, nil)
		}, ""},
		{"trend monitor zero growth with min_cost_impact", func(m *MonitorResourceModel) {
			validTrend(m)
			m.TrendGrowthPct = types.Float64Value(0)
			m.Threshold = threshold(floatPtr(100), nil, nil)
		}, ""},
		{"trend monitor zero growth without min_cost_impact", func(m *MonitorResourceModel) {
			validTrend(m)
			m.TrendGrowthPct = types.Float64Value(0)
		}, "Missing min_cost_impact"},
		{"trend monitor rejects percentage in threshold", func(m *MonitorResourceModel) {
			validTrend(m)
			m.Threshold = threshold(nil, floatPtr(10), nil)
		}, "Unexpected percentage"},
		{"valid forecast monitor", func(m *MonitorResourceModel) {
			validForecast(m)
			m.ComparisonOperator = types.StringValue("above")
			m.ForecastHorizon = types.StringValue("month_to_date")
			m.ForecastRecoveryBufferPct = types.Float64Value(10)
		}, ""},
		{"forecast monitor rejects below operator", func(m *MonitorResourceModel) {
			validForecast(m)
			m.ComparisonOperator = types.StringValue("below")
		}, "Invalid comparison_operator"},
		{"forecast monitor rejects group_by", func(m *MonitorResourceModel) {
			validForecast(m)
			m.GroupBy, _ = types.ListValueFrom(ctx, types.StringType, []string{"services"})
		}, "Invalid group_by"},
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
