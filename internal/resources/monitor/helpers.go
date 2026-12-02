//  SPDX-FileCopyrightText: Copyright (c) CloudZero, Inc. or its affiliates. All Rights Reserved.
//  SPDX-License-Identifier: Apache-2.0

package monitor

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"terraform-provider-cloudzero/internal/client"
)

const (
	systemOwnerID                    = "system"
	anomalyDetectionType             = "anomaly"
	thresholdDetectionType           = "threshold"
	trendDetectionType               = "trend"
	forecastDetectionType            = "forecast"
	operatorAbove                    = "above"
	defaultTrendBasis                = "week_over_week"
	defaultForecastHorizon           = "month_to_date"
	defaultForecastRecoveryBufferPct = 5.0
	channelTypeEmail                 = "email"
	channelTypeSlack                 = "slack"
)

var filterElementType = types.ListType{ElemType: types.StringType}

type detectionTypeStringDefault struct {
	detectionType string
	defaultValue  string
}

func defaultForDetectionTypeString(detectionType, defaultValue string) planmodifier.String {
	return detectionTypeStringDefault{detectionType: detectionType, defaultValue: defaultValue}
}

func (m detectionTypeStringDefault) Description(_ context.Context) string {
	return fmt.Sprintf("Defaults to %q for %s monitors, and null otherwise.", m.defaultValue, m.detectionType)
}

func (m detectionTypeStringDefault) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m detectionTypeStringDefault) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.ConfigValue.IsNull() {
		return
	}
	var dt types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("detection_type"), &dt)...)
	if resp.Diagnostics.HasError() || dt.IsUnknown() {
		return
	}
	if dt.ValueString() == m.detectionType {
		resp.PlanValue = types.StringValue(m.defaultValue)
	} else {
		resp.PlanValue = types.StringNull()
	}
}

type detectionTypeFloat64Default struct {
	detectionType string
	defaultValue  float64
}

func defaultForDetectionTypeFloat64(detectionType string, defaultValue float64) planmodifier.Float64 {
	return detectionTypeFloat64Default{detectionType: detectionType, defaultValue: defaultValue}
}

func (m detectionTypeFloat64Default) Description(_ context.Context) string {
	return fmt.Sprintf("Defaults to %g for %s monitors, and null otherwise.", m.defaultValue, m.detectionType)
}

func (m detectionTypeFloat64Default) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m detectionTypeFloat64Default) PlanModifyFloat64(ctx context.Context, req planmodifier.Float64Request, resp *planmodifier.Float64Response) {
	if !req.ConfigValue.IsNull() {
		return
	}
	var dt types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("detection_type"), &dt)...)
	if resp.Diagnostics.HasError() || dt.IsUnknown() {
		return
	}
	if dt.ValueString() == m.detectionType {
		resp.PlanValue = types.Float64Value(m.defaultValue)
	} else {
		resp.PlanValue = types.Float64Null()
	}
}

// checkManageable rejects monitors this resource does not manage, so they never enter state (import runs Read).
func checkManageable(m *client.Monitor) diag.Diagnostics {
	var diags diag.Diagnostics
	if m.OwnerID == systemOwnerID {
		diags.AddError(
			"System monitor cannot be managed by Terraform",
			fmt.Sprintf("Monitor %s was created by CloudZero. Manage it in the CloudZero UI.", m.ID),
		)
	}
	if m.DetectionType != "" && !slices.Contains(detectionTypes, m.DetectionType) {
		diags.AddError(
			"Unsupported monitor type",
			fmt.Sprintf("Monitor %s is a %q monitor. cloudzero_monitor supports: %s.", m.ID, m.DetectionType, strings.Join(detectionTypes, ", ")),
		)
	}
	return diags
}

func expandFilter(ctx context.Context, m types.Map, diags *diag.Diagnostics) map[string][]*string {
	if m.IsNull() || m.IsUnknown() {
		return nil
	}

	var raw map[string][]types.String
	diags.Append(m.ElementsAs(ctx, &raw, false)...)

	result := make(map[string][]*string, len(raw))
	for k, values := range raw {
		vs := make([]*string, len(values))
		for i, v := range values {
			vs[i] = v.ValueStringPointer()
		}
		result[k] = vs
	}
	return result
}

func expandGroupBy(ctx context.Context, l types.List, diags *diag.Diagnostics) []string {
	if l.IsNull() || l.IsUnknown() {
		return nil
	}

	var result []string
	diags.Append(l.ElementsAs(ctx, &result, false)...)
	return result
}

func expandWarningLevels(ctx context.Context, l types.List, diags *diag.Diagnostics) []int64 {
	if l.IsNull() || l.IsUnknown() {
		return nil
	}

	var result []int64
	diags.Append(l.ElementsAs(ctx, &result, false)...)
	return result
}

func expandThreshold(t *MonitorThresholdModel) *client.MonitorThreshold {
	if t == nil {
		return nil
	}
	return &client.MonitorThreshold{
		MinCostImpact: t.MinCostImpact.ValueFloat64Pointer(),
		Percentage:    t.Percentage.ValueFloat64Pointer(),
		Operator:      t.Operator.ValueStringPointer(),
	}
}

func expandNotifications(ctx context.Context, n *MonitorNotificationsModel, diags *diag.Diagnostics) []client.NotificationChannel {
	channels := []client.NotificationChannel{}
	if n == nil {
		return channels
	}

	if !n.Email.IsNull() && !n.Email.IsUnknown() {
		var addrs []string
		diags.Append(n.Email.ElementsAs(ctx, &addrs, false)...)
		channels = append(channels, client.NotificationChannel{ChannelType: channelTypeEmail, Recipients: addrs})
	}
	if !n.SlackChannelID.IsNull() && !n.SlackChannelID.IsUnknown() {
		channels = append(channels, client.NotificationChannel{
			ChannelType: channelTypeSlack,
			Recipients:  []string{n.SlackChannelID.ValueString()},
		})
	}
	return channels
}

// buildCreateRequest builds the POST /v2/monitors body from the planned model.
func buildCreateRequest(ctx context.Context, plan MonitorResourceModel, diags *diag.Diagnostics) client.CreateMonitorRequest {
	detectionType := plan.DetectionType.ValueString()
	var reqDetectionType string
	if detectionType != anomalyDetectionType {
		reqDetectionType = detectionType
	}
	threshold := expandThreshold(plan.Threshold)
	if detectionType == trendDetectionType && threshold == nil {
		// Omitting threshold on a new trend monitor gives it the API's $1,000 default;
		// sending an empty object sets min_cost_impact to null so it alerts on trend_growth_pct alone.
		threshold = &client.MonitorThreshold{}
	}

	return client.CreateMonitorRequest{
		Name:                      plan.Name.ValueString(),
		Description:               plan.Description.ValueStringPointer(),
		DetectionType:             reqDetectionType,
		CostType:                  plan.CostType.ValueString(),
		FilterSet:                 expandFilter(ctx, plan.Filter, diags),
		GroupBy:                   expandGroupBy(ctx, plan.GroupBy, diags),
		IsEnabled:                 plan.Enabled.ValueBool(),
		Threshold:                 threshold,
		ComparisonOperator:        plan.ComparisonOperator.ValueStringPointer(),
		EvaluationBasis:           plan.EvaluationBasis.ValueStringPointer(),
		ThresholdTriggerValue:     plan.ThresholdTriggerValue.ValueFloat64Pointer(),
		WarningLevels:             expandWarningLevels(ctx, plan.WarningLevels, diags),
		TrendBasis:                plan.TrendBasis.ValueStringPointer(),
		TrendGrowthPct:            plan.TrendGrowthPct.ValueFloat64Pointer(),
		ForecastHorizon:           plan.ForecastHorizon.ValueStringPointer(),
		ForecastRecoveryBufferPct: plan.ForecastRecoveryBufferPct.ValueFloat64Pointer(),
	}
}

// buildUpdateRequest sends only the fields that changed. Sending filter_set makes the API re-check
// it against cost data, so an unrelated edit like a rename must not include it.
func buildUpdateRequest(ctx context.Context, plan, state MonitorResourceModel, diags *diag.Diagnostics) (client.UpdateMonitorRequest, bool) {
	var req client.UpdateMonitorRequest
	changed := false

	if !plan.Name.Equal(state.Name) {
		req.Name = plan.Name.ValueStringPointer()
		changed = true
	}
	if !plan.Description.Equal(state.Description) {
		description := plan.Description.ValueStringPointer()
		req.Description = &description
		changed = true
	}
	if !plan.CostType.Equal(state.CostType) {
		req.CostType = plan.CostType.ValueStringPointer()
		changed = true
	}
	if !plan.Enabled.Equal(state.Enabled) {
		req.IsEnabled = plan.Enabled.ValueBoolPointer()
		changed = true
	}
	if !plan.Filter.Equal(state.Filter) {
		filter := expandFilter(ctx, plan.Filter, diags)
		if filter == nil {
			filter = map[string][]*string{}
		}
		req.FilterSet = &filter
		changed = true
	}
	if !plan.GroupBy.Equal(state.GroupBy) {
		groupBy := expandGroupBy(ctx, plan.GroupBy, diags)
		if groupBy == nil {
			groupBy = []string{}
		}
		req.GroupBy = &groupBy
		changed = true
	}
	if !thresholdEqual(plan.Threshold, state.Threshold) {
		req.Threshold = expandThreshold(plan.Threshold)
		if req.Threshold == nil {
			req.Threshold = &client.MonitorThreshold{}
		}
		changed = true
	}
	if !plan.ComparisonOperator.Equal(state.ComparisonOperator) {
		req.ComparisonOperator = plan.ComparisonOperator.ValueStringPointer()
		changed = true
	}
	if !plan.EvaluationBasis.Equal(state.EvaluationBasis) {
		req.EvaluationBasis = plan.EvaluationBasis.ValueStringPointer()
		changed = true
	}
	if !plan.ThresholdTriggerValue.Equal(state.ThresholdTriggerValue) {
		req.ThresholdTriggerValue = plan.ThresholdTriggerValue.ValueFloat64Pointer()
		changed = true
	}
	if !plan.WarningLevels.Equal(state.WarningLevels) {
		warningLevels := expandWarningLevels(ctx, plan.WarningLevels, diags)
		if warningLevels == nil {
			warningLevels = []int64{}
		}
		req.WarningLevels = &warningLevels
		changed = true
	}
	if !plan.TrendBasis.Equal(state.TrendBasis) {
		req.TrendBasis = plan.TrendBasis.ValueStringPointer()
		changed = true
	}
	if !plan.TrendGrowthPct.Equal(state.TrendGrowthPct) {
		req.TrendGrowthPct = plan.TrendGrowthPct.ValueFloat64Pointer()
		changed = true
	}
	if !plan.ForecastHorizon.Equal(state.ForecastHorizon) {
		req.ForecastHorizon = plan.ForecastHorizon.ValueStringPointer()
		changed = true
	}
	if !plan.ForecastRecoveryBufferPct.Equal(state.ForecastRecoveryBufferPct) {
		req.ForecastRecoveryBufferPct = plan.ForecastRecoveryBufferPct.ValueFloat64Pointer()
		changed = true
	}

	return req, changed
}

func thresholdEqual(a, b *MonitorThresholdModel) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.MinCostImpact.Equal(b.MinCostImpact) && a.Percentage.Equal(b.Percentage) && a.Operator.Equal(b.Operator)
}

func notificationsEqual(a, b *MonitorNotificationsModel) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Email.Equal(b.Email) && a.SlackChannelID.Equal(b.SlackChannelID)
}

// flattenMonitor maps the API's empty defaults ({}, [], an all-null threshold, no channels) to null,
// matching an omitted attribute or block. A filter or group_by already set to an empty value in the
// model (written as {} or [] in config) stays empty. Anything else makes Terraform report an inconsistent result.
func flattenMonitor(ctx context.Context, m *client.Monitor, model *MonitorResourceModel, diags *diag.Diagnostics) {
	model.ID = types.StringValue(m.ID)
	model.Name = types.StringValue(m.Name)
	model.Description = types.StringPointerValue(m.Description)
	if m.DetectionType != "" {
		model.DetectionType = types.StringValue(m.DetectionType)
	} else {
		model.DetectionType = types.StringValue(anomalyDetectionType)
	}
	model.CostType = types.StringValue(m.CostType)
	model.Enabled = types.BoolValue(m.IsEnabled)
	model.ComparisonOperator = types.StringPointerValue(m.ComparisonOperator)
	model.EvaluationBasis = types.StringPointerValue(m.EvaluationBasis)
	model.ThresholdTriggerValue = types.Float64PointerValue(m.ThresholdTriggerValue)
	model.TrendBasis = types.StringPointerValue(m.TrendBasis)
	model.TrendGrowthPct = types.Float64PointerValue(m.TrendGrowthPct)
	model.ForecastHorizon = types.StringPointerValue(m.ForecastHorizon)
	model.ForecastRecoveryBufferPct = types.Float64PointerValue(m.ForecastRecoveryBufferPct)
	model.OwnerID = types.StringValue(m.OwnerID)
	model.CreatedAt = types.StringValue(m.CreatedAt)
	model.UpdatedAt = types.StringValue(m.UpdatedAt)

	if len(m.FilterSet) == 0 {
		if !known(model.Filter) || len(model.Filter.Elements()) > 0 {
			model.Filter = types.MapNull(filterElementType)
		}
	} else {
		filter := make(map[string][]types.String, len(m.FilterSet))
		for k, values := range m.FilterSet {
			vs := make([]types.String, len(values))
			for i, v := range values {
				vs[i] = types.StringPointerValue(v)
			}
			filter[k] = vs
		}
		v, d := types.MapValueFrom(ctx, filterElementType, filter)
		diags.Append(d...)
		model.Filter = v
	}

	if len(m.GroupBy) == 0 {
		if !known(model.GroupBy) || len(model.GroupBy.Elements()) > 0 {
			model.GroupBy = types.ListNull(types.StringType)
		}
	} else {
		v, d := types.ListValueFrom(ctx, types.StringType, m.GroupBy)
		diags.Append(d...)
		model.GroupBy = v
	}

	if len(m.WarningLevels) == 0 {
		if !known(model.WarningLevels) || len(model.WarningLevels.Elements()) > 0 {
			model.WarningLevels = types.ListNull(types.Int64Type)
		}
	} else {
		v, d := types.ListValueFrom(ctx, types.Int64Type, m.WarningLevels)
		diags.Append(d...)
		model.WarningLevels = v
	}

	if m.Threshold.IsEmpty() {
		model.Threshold = nil
	} else {
		model.Threshold = &MonitorThresholdModel{
			MinCostImpact: types.Float64PointerValue(m.Threshold.MinCostImpact),
			Percentage:    types.Float64PointerValue(m.Threshold.Percentage),
			Operator:      types.StringPointerValue(m.Threshold.Operator),
		}
	}

	model.Notifications = flattenNotifications(ctx, m.NotificationChannels, diags)
}

func flattenNotifications(ctx context.Context, channels []client.NotificationChannel, diags *diag.Diagnostics) *MonitorNotificationsModel {
	if len(channels) == 0 {
		return nil
	}

	n := &MonitorNotificationsModel{
		Email:          types.SetNull(types.StringType),
		SlackChannelID: types.StringNull(),
	}
	for _, c := range channels {
		if len(c.Recipients) == 0 {
			continue
		}
		switch c.ChannelType {
		case channelTypeEmail:
			v, d := types.SetValueFrom(ctx, types.StringType, c.Recipients)
			diags.Append(d...)
			n.Email = v
		case channelTypeSlack:
			// Keeping only one would make the next notifications update delete the others.
			if len(c.Recipients) > 1 {
				diags.AddError("Monitor has more than one Slack channel",
					fmt.Sprintf("cloudzero_monitor supports one Slack channel per monitor, but this monitor notifies %d: %s. "+
						"Remove all but one in the CloudZero UI, then retry.", len(c.Recipients), strings.Join(c.Recipients, ", ")))
				continue
			}
			n.SlackChannelID = types.StringValue(c.Recipients[0])
		}
	}
	return n
}
