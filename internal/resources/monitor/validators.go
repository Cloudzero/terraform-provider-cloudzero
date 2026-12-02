//  SPDX-FileCopyrightText: Copyright (c) CloudZero, Inc. or its affiliates. All Rights Reserved.
//  SPDX-License-Identifier: Apache-2.0

package monitor

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var detectionTypes = []string{
	anomalyDetectionType,
	thresholdDetectionType,
	trendDetectionType,
	forecastDetectionType,
}

var costTypes = []string{
	"REAL_COST",
	"AMORTIZED_COST",
	"BILLED_COST",
	"CUSTOM_COST",
	"DISCOUNTED_AMORTIZED_COST",
	"DISCOUNTED_COST",
	"INVOICED_AMORTIZED_COST",
	"ON_DEMAND_COST",
}

var thresholdOperators = []string{"AND", "OR"}

var comparisonOperators = []string{operatorAbove, "below"}

var evaluationBases = []string{
	"rolling_7d",
	"rolling_14d",
	"rolling_30d",
	"month_to_date",
	"year_to_date",
}

var trendBases = []string{
	defaultTrendBasis,
	"month_over_month",
	"rolling_30d",
}

var forecastHorizons = []string{defaultForecastHorizon}

// Write-side bounds the API enforces on threshold and monitor settings; outside them create and update return 422.
const (
	minPercentage                = 0.01
	minTriggerValue              = 0.01
	maxThresholdSetting          = 1e12
	maxForecastRecoveryBufferPct = 100
	maxWarningLevels             = 5
	minWarningLevel              = 1
	maxWarningLevel              = 99
)

// Same pattern the API enforces: a Slack conversation ID, never a channel name.
var slackChannelIDPattern = regexp.MustCompile(`^[CG][A-Z0-9]{8,}$`)

// validateMonitor checks at plan time what the API would otherwise reject or silently rewrite on apply.
func validateMonitor(ctx context.Context, m MonitorResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics

	if known(m.Name) {
		if n := utf8.RuneCountInString(m.Name.ValueString()); n < 1 || n > 255 {
			diags.AddAttributeError(path.Root("name"), "Invalid name", "Must be 1-255 characters.")
		}
	}
	if known(m.Description) && utf8.RuneCountInString(m.Description.ValueString()) > 1000 {
		diags.AddAttributeError(path.Root("description"), "Invalid description", "Must be at most 1000 characters.")
	}
	if known(m.CostType) && !slices.Contains(costTypes, m.CostType.ValueString()) {
		diags.AddAttributeError(path.Root("cost_type"), "Invalid cost type",
			fmt.Sprintf("Expected one of: %s, got: %s", strings.Join(costTypes, ", "), m.CostType.ValueString()))
	}
	if known(m.GroupBy) && len(m.GroupBy.Elements()) > 1 {
		diags.AddAttributeError(path.Root("group_by"), "Too many group_by dimensions", "A monitor can group by at most one dimension.")
	}
	if n := m.Notifications; n != nil {
		diags.Append(validateNotifications(ctx, n)...)
	}

	if m.DetectionType.IsUnknown() {
		return diags
	}
	detectionType := anomalyDetectionType
	if !m.DetectionType.IsNull() {
		detectionType = m.DetectionType.ValueString()
		if !slices.Contains(detectionTypes, detectionType) {
			diags.AddAttributeError(path.Root("detection_type"), "Invalid detection_type",
				fmt.Sprintf("Expected one of: %s, got: %s", strings.Join(detectionTypes, ", "), detectionType))
			return diags
		}
	}

	switch detectionType {
	case anomalyDetectionType:
		diags.Append(validateAnomalyMonitor(m)...)
	case thresholdDetectionType:
		diags.Append(validateThresholdMonitor(ctx, m)...)
	case trendDetectionType:
		diags.Append(validateTrendMonitor(m)...)
	case forecastDetectionType:
		diags.Append(validateForecastMonitor(m)...)
	}

	return diags
}

func validateAnomalyMonitor(m MonitorResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics
	if t := m.Threshold; t != nil {
		diags.Append(validateThreshold(t)...)
	}
	diags.Append(rejectFieldIfSet(m.ComparisonOperator, "comparison_operator", "threshold and forecast")...)
	diags.Append(rejectFieldIfSet(m.EvaluationBasis, "evaluation_basis", "threshold")...)
	diags.Append(rejectFieldIfSet(m.ThresholdTriggerValue, "threshold_trigger_value", "threshold and forecast")...)
	diags.Append(rejectFieldIfSet(m.WarningLevels, "warning_levels", "threshold")...)
	diags.Append(rejectFieldIfSet(m.TrendBasis, "trend_basis", "trend")...)
	diags.Append(rejectFieldIfSet(m.TrendGrowthPct, "trend_growth_pct", "trend")...)
	diags.Append(rejectFieldIfSet(m.ForecastHorizon, "forecast_horizon", "forecast")...)
	diags.Append(rejectFieldIfSet(m.ForecastRecoveryBufferPct, "forecast_recovery_buffer_pct", "forecast")...)
	return diags
}

func validateThresholdMonitor(ctx context.Context, m MonitorResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics

	if m.ComparisonOperator.IsNull() {
		diags.AddAttributeError(path.Root("comparison_operator"), "Missing comparison_operator",
			"comparison_operator (\"above\" or \"below\") is required for threshold monitors.")
	} else if known(m.ComparisonOperator) && !slices.Contains(comparisonOperators, m.ComparisonOperator.ValueString()) {
		diags.AddAttributeError(path.Root("comparison_operator"), "Invalid comparison_operator",
			fmt.Sprintf("Expected one of: %s, got: %s", strings.Join(comparisonOperators, ", "), m.ComparisonOperator.ValueString()))
	}

	if m.EvaluationBasis.IsNull() {
		diags.AddAttributeError(path.Root("evaluation_basis"), "Missing evaluation_basis",
			fmt.Sprintf("evaluation_basis (%s) is required for threshold monitors.", strings.Join(evaluationBases, ", ")))
	} else if known(m.EvaluationBasis) && !slices.Contains(evaluationBases, m.EvaluationBasis.ValueString()) {
		diags.AddAttributeError(path.Root("evaluation_basis"), "Invalid evaluation_basis",
			fmt.Sprintf("Expected one of: %s, got: %s", strings.Join(evaluationBases, ", "), m.EvaluationBasis.ValueString()))
	}

	diags.Append(validateTriggerValue(m.ThresholdTriggerValue, "threshold")...)

	if known(m.WarningLevels) {
		var levels []types.Int64
		diags.Append(m.WarningLevels.ElementsAs(ctx, &levels, false)...)
		if known(m.ComparisonOperator) && m.ComparisonOperator.ValueString() != operatorAbove && len(levels) > 0 {
			diags.AddAttributeError(path.Root("warning_levels"), "Invalid warning_levels",
				"warning_levels is only supported when comparison_operator is \"above\".")
		}
		if len(levels) > maxWarningLevels {
			diags.AddAttributeError(path.Root("warning_levels"), "Too many warning_levels",
				fmt.Sprintf("A threshold monitor can have at most %d warning levels.", maxWarningLevels))
		}
		var prev int64
		for i, lvl := range levels {
			if !known(lvl) {
				continue
			}
			v := lvl.ValueInt64()
			if v < minWarningLevel || v > maxWarningLevel {
				diags.AddAttributeError(path.Root("warning_levels"), "Invalid warning_levels value",
					fmt.Sprintf("Each warning level must be between %d and %d, got %d.", minWarningLevel, maxWarningLevel, v))
			}
			if i > 0 && known(levels[i-1]) {
				if v == prev {
					diags.AddAttributeError(path.Root("warning_levels"), "Duplicate warning_levels value",
						fmt.Sprintf("Duplicate warning level %d; warning_levels must not contain repeats.", v))
				} else if v < prev {
					diags.AddAttributeError(path.Root("warning_levels"), "Unsorted warning_levels",
						"warning_levels must be in ascending order.")
				}
			}
			prev = v
		}
	}

	if m.Threshold != nil {
		diags.AddAttributeError(path.Root("threshold"), "Unexpected threshold block",
			"threshold block is only supported on anomaly and trend monitors; use threshold_trigger_value on threshold monitors.")
	}
	diags.Append(rejectFieldIfSet(m.TrendBasis, "trend_basis", "trend")...)
	diags.Append(rejectFieldIfSet(m.TrendGrowthPct, "trend_growth_pct", "trend")...)
	diags.Append(rejectFieldIfSet(m.ForecastHorizon, "forecast_horizon", "forecast")...)
	diags.Append(rejectFieldIfSet(m.ForecastRecoveryBufferPct, "forecast_recovery_buffer_pct", "forecast")...)
	return diags
}

func validateTrendMonitor(m MonitorResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics

	if known(m.TrendBasis) && !slices.Contains(trendBases, m.TrendBasis.ValueString()) {
		diags.AddAttributeError(path.Root("trend_basis"), "Invalid trend_basis",
			fmt.Sprintf("Expected one of: %s, got: %s", strings.Join(trendBases, ", "), m.TrendBasis.ValueString()))
	}

	if m.TrendGrowthPct.IsNull() {
		diags.AddAttributeError(path.Root("trend_growth_pct"), "Missing trend_growth_pct",
			"trend_growth_pct is required for trend monitors.")
	} else if known(m.TrendGrowthPct) {
		v := m.TrendGrowthPct.ValueFloat64()
		if v < 0 || v > maxThresholdSetting || (v > 0 && v < minPercentage) {
			diags.AddAttributeError(path.Root("trend_growth_pct"), "Invalid trend_growth_pct",
				fmt.Sprintf("Must be 0, or between %g and %.0f.", minPercentage, maxThresholdSetting))
		}
		if v == 0 {
			if m.Threshold == nil || m.Threshold.MinCostImpact.IsNull() {
				diags.AddAttributeError(path.Root("threshold"), "Missing min_cost_impact",
					fmt.Sprintf("threshold.min_cost_impact of at least %g is required when trend_growth_pct is 0.", minTriggerValue))
			} else if known(m.Threshold.MinCostImpact) && m.Threshold.MinCostImpact.ValueFloat64() < minTriggerValue {
				diags.AddAttributeError(path.Root("threshold").AtName("min_cost_impact"), "Invalid min_cost_impact",
					fmt.Sprintf("Must be at least %g when trend_growth_pct is 0.", minTriggerValue))
			}
		}
	}

	if t := m.Threshold; t != nil {
		diags.Append(validateTrendThreshold(t)...)
	}

	diags.Append(rejectFieldIfSet(m.ComparisonOperator, "comparison_operator", "threshold and forecast")...)
	diags.Append(rejectFieldIfSet(m.EvaluationBasis, "evaluation_basis", "threshold")...)
	diags.Append(rejectFieldIfSet(m.ThresholdTriggerValue, "threshold_trigger_value", "threshold and forecast")...)
	diags.Append(rejectFieldIfSet(m.WarningLevels, "warning_levels", "threshold")...)
	diags.Append(rejectFieldIfSet(m.ForecastHorizon, "forecast_horizon", "forecast")...)
	diags.Append(rejectFieldIfSet(m.ForecastRecoveryBufferPct, "forecast_recovery_buffer_pct", "forecast")...)
	return diags
}

func validateTrendThreshold(t *MonitorThresholdModel) diag.Diagnostics {
	var diags diag.Diagnostics
	p := path.Root("threshold")

	if !t.Percentage.IsNull() {
		diags.AddAttributeError(p.AtName("percentage"), "Unexpected percentage",
			"percentage is only supported on anomaly monitors.")
	}
	if !t.Operator.IsNull() {
		diags.AddAttributeError(p.AtName("operator"), "Unexpected operator",
			"operator is only supported on anomaly monitors.")
	}
	if t.MinCostImpact.IsUnknown() {
		return diags
	}
	if t.MinCostImpact.IsNull() {
		diags.AddAttributeError(p, "Empty threshold",
			"Set min_cost_impact, or remove the threshold block.")
		return diags
	}
	if v := t.MinCostImpact.ValueFloat64(); v < 0 || v > maxThresholdSetting {
		diags.AddAttributeError(p.AtName("min_cost_impact"), "Invalid min_cost_impact",
			fmt.Sprintf("Must be between 0 and %.0f.", maxThresholdSetting))
	}
	return diags
}

func validateForecastMonitor(m MonitorResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics

	diags.Append(validateTriggerValue(m.ThresholdTriggerValue, "forecast")...)

	if known(m.ComparisonOperator) && m.ComparisonOperator.ValueString() != operatorAbove {
		diags.AddAttributeError(path.Root("comparison_operator"), "Invalid comparison_operator",
			"Forecast monitors support only \"above\".")
	}
	if known(m.ForecastHorizon) && !slices.Contains(forecastHorizons, m.ForecastHorizon.ValueString()) {
		diags.AddAttributeError(path.Root("forecast_horizon"), "Invalid forecast_horizon",
			fmt.Sprintf("Expected one of: %s, got: %s", strings.Join(forecastHorizons, ", "), m.ForecastHorizon.ValueString()))
	}
	if known(m.ForecastRecoveryBufferPct) {
		if v := m.ForecastRecoveryBufferPct.ValueFloat64(); v < 0 || v > maxForecastRecoveryBufferPct {
			diags.AddAttributeError(path.Root("forecast_recovery_buffer_pct"), "Invalid forecast_recovery_buffer_pct",
				fmt.Sprintf("Must be between 0 and %d.", maxForecastRecoveryBufferPct))
		}
	}
	if known(m.GroupBy) && len(m.GroupBy.Elements()) > 0 {
		diags.AddAttributeError(path.Root("group_by"), "Invalid group_by",
			"group_by is not supported on forecast monitors.")
	}
	if m.Threshold != nil {
		diags.AddAttributeError(path.Root("threshold"), "Unexpected threshold block",
			"threshold block is only supported on anomaly and trend monitors; use threshold_trigger_value on forecast monitors.")
	}
	diags.Append(rejectFieldIfSet(m.EvaluationBasis, "evaluation_basis", "threshold")...)
	diags.Append(rejectFieldIfSet(m.WarningLevels, "warning_levels", "threshold")...)
	diags.Append(rejectFieldIfSet(m.TrendBasis, "trend_basis", "trend")...)
	diags.Append(rejectFieldIfSet(m.TrendGrowthPct, "trend_growth_pct", "trend")...)
	return diags
}

func validateTriggerValue(v types.Float64, detectionType string) diag.Diagnostics {
	var diags diag.Diagnostics
	p := path.Root("threshold_trigger_value")
	if v.IsNull() {
		diags.AddAttributeError(p, "Missing threshold_trigger_value",
			fmt.Sprintf("threshold_trigger_value is required for %s monitors.", detectionType))
		return diags
	}
	if known(v) {
		if val := v.ValueFloat64(); val < minTriggerValue || val > maxThresholdSetting {
			diags.AddAttributeError(p, "Invalid threshold_trigger_value",
				fmt.Sprintf("Must be between %g and %.0f.", minTriggerValue, maxThresholdSetting))
		}
	}
	return diags
}

func rejectFieldIfSet(v attr.Value, name, supportedOn string) diag.Diagnostics {
	var diags diag.Diagnostics
	if v != nil && !v.IsNull() {
		diags.AddAttributeError(path.Root(name), fmt.Sprintf("Unexpected %s", name),
			fmt.Sprintf("%s is only supported on %s monitors.", name, supportedOn))
	}
	return diags
}

func validateThreshold(t *MonitorThresholdModel) diag.Diagnostics {
	var diags diag.Diagnostics
	p := path.Root("threshold")

	if t.MinCostImpact.IsUnknown() || t.Percentage.IsUnknown() || t.Operator.IsUnknown() {
		return diags
	}

	hasMin := !t.MinCostImpact.IsNull()
	hasPct := !t.Percentage.IsNull()
	hasOp := !t.Operator.IsNull()

	switch {
	case !hasMin && !hasPct:
		diags.AddAttributeError(p, "Empty threshold",
			"Set min_cost_impact, percentage, or both. To raise an incident for every anomaly, remove the threshold block.")
	case hasMin && hasPct && !hasOp:
		diags.AddAttributeError(p.AtName("operator"), "Missing operator",
			"operator (AND or OR) is required when both min_cost_impact and percentage are set.")
	case (!hasMin || !hasPct) && hasOp:
		diags.AddAttributeError(p.AtName("operator"), "Unexpected operator",
			"operator is only allowed when both min_cost_impact and percentage are set.")
	}

	if hasMin {
		if v := t.MinCostImpact.ValueFloat64(); v < 0 || v > maxThresholdSetting {
			diags.AddAttributeError(p.AtName("min_cost_impact"), "Invalid min_cost_impact",
				fmt.Sprintf("Must be between 0 and %.0f.", maxThresholdSetting))
		}
	}
	if hasPct {
		if v := t.Percentage.ValueFloat64(); v < minPercentage || v > maxThresholdSetting {
			diags.AddAttributeError(p.AtName("percentage"), "Invalid percentage",
				fmt.Sprintf("Must be between %g and %.0f.", minPercentage, maxThresholdSetting))
		}
	}
	if hasOp && !slices.Contains(thresholdOperators, t.Operator.ValueString()) {
		diags.AddAttributeError(p.AtName("operator"), "Invalid operator",
			fmt.Sprintf("Expected one of: %s, got: %s", strings.Join(thresholdOperators, ", "), t.Operator.ValueString()))
	}

	return diags
}

func validateNotifications(ctx context.Context, n *MonitorNotificationsModel) diag.Diagnostics {
	var diags diag.Diagnostics
	p := path.Root("notifications")

	if n.Email.IsUnknown() || n.SlackChannelID.IsUnknown() {
		return diags
	}
	if n.Email.IsNull() && n.SlackChannelID.IsNull() {
		diags.AddAttributeError(p, "Empty notifications",
			"Set email, slack_channel_id, or both. To send no notifications, remove the notifications block.")
		return diags
	}

	if !n.Email.IsNull() {
		var addrs []types.String
		diags.Append(n.Email.ElementsAs(ctx, &addrs, false)...)
		if len(addrs) == 0 {
			diags.AddAttributeError(p.AtName("email"), "Empty email list",
				"Provide at least one address, or remove the email attribute.")
		}
		// The API trims and lowercases addresses, so any other spelling would read back as a change.
		for _, a := range addrs {
			if !known(a) {
				continue
			}
			addr := a.ValueString()
			if addr != strings.ToLower(strings.TrimSpace(addr)) {
				diags.AddAttributeError(p.AtName("email"), "Email address must be lowercase",
					fmt.Sprintf("Write %q as %q.", addr, strings.ToLower(strings.TrimSpace(addr))))
			}
		}
	}

	if known(n.SlackChannelID) && !slackChannelIDPattern.MatchString(n.SlackChannelID.ValueString()) {
		diags.AddAttributeError(p.AtName("slack_channel_id"), "Invalid Slack channel ID",
			fmt.Sprintf("Expected a Slack channel ID such as \"C0123ABCD9\", not a channel name. Got: %q", n.SlackChannelID.ValueString()))
	}

	return diags
}

func known(v attr.Value) bool {
	return !v.IsNull() && !v.IsUnknown()
}
