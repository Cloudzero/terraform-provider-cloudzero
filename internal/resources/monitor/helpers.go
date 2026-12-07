//  SPDX-FileCopyrightText: Copyright (c) CloudZero, Inc. or its affiliates. All Rights Reserved.
//  SPDX-License-Identifier: Apache-2.0

package monitor

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"terraform-provider-cloudzero/internal/client"
)

const (
	systemOwnerID    = "system"
	channelTypeEmail = "email"
	channelTypeSlack = "slack"
)

const (
	detectionAnomaly   = "anomaly"
	detectionThreshold = "threshold"
	detectionTrend     = "trend"
	detectionForecast  = "forecast"
)

// Sent explicitly on create, so state does not depend on the API's own defaults staying the same.
const (
	defaultTrendBasis                = "week_over_week"
	defaultForecastRecoveryBufferPct = 5.0
)

var filterElementType = types.ListType{ElemType: types.StringType}

// checkManageable rejects monitors this resource does not manage, so they never enter state (import runs Read).
func checkManageable(m *client.Monitor) diag.Diagnostics {
	var diags diag.Diagnostics
	if m.OwnerID == systemOwnerID {
		diags.AddError(
			"System monitor cannot be managed by Terraform",
			fmt.Sprintf("Monitor %s was created by CloudZero. Manage it in the CloudZero UI.", m.ID),
		)
	}
	if t := detectionTypeOf(m); !slices.Contains(detectionTypes, t) {
		diags.AddError(
			"Unsupported monitor type",
			fmt.Sprintf("Monitor %s is a %q monitor. This version of cloudzero_monitor supports: %s.", m.ID, t, strings.Join(detectionTypes, ", ")),
		)
	}
	return diags
}

// An absent detection_type means anomaly, as the API itself reads it.
func detectionTypeOf(m *client.Monitor) string {
	if m.DetectionType == "" {
		return detectionAnomaly
	}
	return m.DetectionType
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

func expandWarningLevels(ctx context.Context, s types.Set, diags *diag.Diagnostics) []int64 {
	if s.IsNull() || s.IsUnknown() {
		return nil
	}

	var levels []int64
	diags.Append(s.ElementsAs(ctx, &levels, false)...)
	slices.Sort(levels)
	return levels
}

func buildCreateRequest(ctx context.Context, plan MonitorResourceModel, diags *diag.Diagnostics) client.CreateMonitorRequest {
	req := client.CreateMonitorRequest{
		Name:          plan.Name.ValueString(),
		Description:   plan.Description.ValueStringPointer(),
		DetectionType: plan.DetectionType.ValueString(),
		CostType:      plan.CostType.ValueString(),
		FilterSet:     expandFilter(ctx, plan.Filter, diags),
		GroupBy:       expandGroupBy(ctx, plan.GroupBy, diags),
		IsEnabled:     plan.Enabled.ValueBool(),
		Threshold:     expandThreshold(plan.Threshold),

		ComparisonOperator:    plan.ComparisonOperator.ValueStringPointer(),
		EvaluationBasis:       plan.EvaluationBasis.ValueStringPointer(),
		ThresholdTriggerValue: plan.ThresholdTriggerValue.ValueFloat64Pointer(),
		WarningLevels:         expandWarningLevels(ctx, plan.WarningLevels, diags),
		PeriodStartDate:       plan.PeriodStartDate.ValueStringPointer(),
		PeriodEndDate:         plan.PeriodEndDate.ValueStringPointer(),
		PeriodRepeats:         plan.PeriodRepeats.ValueBoolPointer(),
		TrendGrowthPct:        plan.TrendGrowthPct.ValueFloat64Pointer(),
	}
	// ValueStringPointer on an unknown would send "", so an unknown is left out and the API default applies.
	if !plan.TrendBasis.IsUnknown() {
		req.TrendBasis = plan.TrendBasis.ValueStringPointer()
	}
	if !plan.ForecastRecoveryBufferPct.IsUnknown() {
		req.ForecastRecoveryBufferPct = plan.ForecastRecoveryBufferPct.ValueFloat64Pointer()
	}
	// With threshold left out the API gives a new trend monitor a 1000 minimum. An empty one means no
	// minimum, which is what an omitted block must mean for state to match.
	if req.Threshold == nil && req.DetectionType == detectionTrend {
		req.Threshold = &client.MonitorThreshold{}
	}
	return req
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
		levels := expandWarningLevels(ctx, plan.WarningLevels, diags)
		if levels == nil {
			levels = []int64{}
		}
		req.WarningLevels = &levels
		changed = true
	}
	if !plan.PeriodStartDate.Equal(state.PeriodStartDate) {
		start := plan.PeriodStartDate.ValueStringPointer()
		req.PeriodStartDate = &start
		changed = true
	}
	if !plan.PeriodEndDate.Equal(state.PeriodEndDate) {
		end := plan.PeriodEndDate.ValueStringPointer()
		req.PeriodEndDate = &end
		changed = true
	}
	// Null and false are the same setting to the API. Sending the difference would be a no-op that
	// still re-runs its period checks, which reject a period that has already ended.
	if plan.PeriodRepeats.ValueBool() != state.PeriodRepeats.ValueBool() {
		repeats := plan.PeriodRepeats.ValueBoolPointer()
		req.PeriodRepeats = &repeats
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

// flattenMonitor maps the API's empty defaults ({}, [], an all-null threshold, no channels, no warning levels) to null,
// matching an omitted attribute or block. A filter or group_by already set to an empty value in the
// model (written as {} or [] in config) stays empty. Anything else makes Terraform report an inconsistent result.
func flattenMonitor(ctx context.Context, m *client.Monitor, model *MonitorResourceModel, diags *diag.Diagnostics) {
	model.ID = types.StringValue(m.ID)
	model.Name = types.StringValue(m.Name)
	model.Description = types.StringPointerValue(m.Description)
	model.CostType = types.StringValue(m.CostType)
	model.Enabled = types.BoolValue(m.IsEnabled)

	detectionType := detectionTypeOf(m)
	model.DetectionType = types.StringValue(detectionType)
	flattenDetection(ctx, detectionType, m, model, diags)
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

	hasThresholdBlock := detectionType == detectionAnomaly || detectionType == detectionTrend
	if m.Threshold.IsEmpty() || !hasThresholdBlock {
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

// flattenDetection keeps only the settings that belong to the monitor's detection type. The API also
// reports some it fixes for a type (a forecast monitor's comparison_operator is always "above"), and
// config cannot set those, so in state they would be a difference no apply could remove.
func flattenDetection(ctx context.Context, detectionType string, m *client.Monitor, model *MonitorResourceModel, diags *diag.Diagnostics) {
	model.ComparisonOperator = types.StringNull()
	model.EvaluationBasis = types.StringNull()
	model.ThresholdTriggerValue = types.Float64Null()
	model.WarningLevels = types.SetNull(types.Int64Type)
	model.PeriodStartDate = types.StringNull()
	model.PeriodEndDate = types.StringNull()
	model.TrendBasis = types.StringNull()
	model.TrendGrowthPct = types.Float64Null()
	model.ForecastRecoveryBufferPct = types.Float64Null()
	configuredRepeats := model.PeriodRepeats
	model.PeriodRepeats = types.BoolNull()

	switch detectionType {
	case detectionThreshold:
		model.ComparisonOperator = types.StringPointerValue(m.ComparisonOperator)
		model.EvaluationBasis = types.StringPointerValue(m.EvaluationBasis)
		model.ThresholdTriggerValue = types.Float64PointerValue(m.ThresholdTriggerValue)
		model.PeriodStartDate = types.StringPointerValue(m.PeriodStartDate)
		model.PeriodEndDate = types.StringPointerValue(m.PeriodEndDate)
		if len(m.WarningLevels) > 0 {
			v, d := types.SetValueFrom(ctx, types.Int64Type, m.WarningLevels)
			diags.Append(d...)
			model.WarningLevels = v
		}
		// The API stores false as unset and leaves it out, so a configured false must not read back as null.
		switch {
		case m.PeriodRepeats != nil && *m.PeriodRepeats:
			model.PeriodRepeats = types.BoolValue(true)
		case known(configuredRepeats) && !configuredRepeats.ValueBool():
			model.PeriodRepeats = types.BoolValue(false)
		}
	case detectionTrend:
		model.TrendBasis = types.StringPointerValue(m.TrendBasis)
		model.TrendGrowthPct = types.Float64PointerValue(m.TrendGrowthPct)
	case detectionForecast:
		model.ThresholdTriggerValue = types.Float64PointerValue(m.ThresholdTriggerValue)
		model.ForecastRecoveryBufferPct = types.Float64PointerValue(m.ForecastRecoveryBufferPct)
	}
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
