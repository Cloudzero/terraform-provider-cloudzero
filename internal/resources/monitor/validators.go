//  SPDX-FileCopyrightText: Copyright (c) CloudZero, Inc. or its affiliates. All Rights Reserved.
//  SPDX-License-Identifier: Apache-2.0

package monitor

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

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

var (
	detectionTypes      = []string{detectionAnomaly, detectionThreshold, detectionTrend, detectionForecast}
	comparisonOperators = []string{"above", "below"}
	evaluationBases     = []string{"rolling_7d", "rolling_14d", "rolling_30d", "month_to_date", "year_to_date", basisCustomPeriod}
	trendBases          = []string{"week_over_week", "month_over_month", "rolling_30d"}
)

const (
	basisCustomPeriod = "custom_period"
	calendarDayLayout = "2006-01-02"
)

// Write-side bounds the API enforces on detection settings; outside them create and update return 422.
const (
	minPositiveSetting  = 0.01
	maxThresholdSetting = 1e12
	maxWarningLevels    = 5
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

	diags.Append(validateDetection(ctx, m)...)
	if n := m.Notifications; n != nil {
		diags.Append(validateNotifications(ctx, n)...)
	}

	return diags
}

func validateDetection(ctx context.Context, m MonitorResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics

	if m.DetectionType.IsUnknown() {
		return diags
	}
	detectionType := detectionAnomaly
	if !m.DetectionType.IsNull() {
		detectionType = m.DetectionType.ValueString()
	}
	if !slices.Contains(detectionTypes, detectionType) {
		diags.AddAttributeError(path.Root("detection_type"), "Invalid detection type",
			fmt.Sprintf("Expected one of: %s, got: %s", strings.Join(detectionTypes, ", "), detectionType))
		return diags
	}

	isThreshold := detectionType == detectionThreshold
	isTrend := detectionType == detectionTrend
	isForecast := detectionType == detectionForecast

	settings := []struct {
		name     string
		value    attr.Value
		applies  bool
		required bool
	}{
		{"comparison_operator", m.ComparisonOperator, isThreshold, isThreshold},
		{"evaluation_basis", m.EvaluationBasis, isThreshold, isThreshold},
		{"threshold_trigger_value", m.ThresholdTriggerValue, isThreshold || isForecast, isThreshold || isForecast},
		{"warning_levels", m.WarningLevels, isThreshold, false},
		{"period_start_date", m.PeriodStartDate, isThreshold, false},
		{"period_end_date", m.PeriodEndDate, isThreshold, false},
		{"period_repeats", m.PeriodRepeats, isThreshold, false},
		{"trend_basis", m.TrendBasis, isTrend, false},
		{"trend_growth_pct", m.TrendGrowthPct, isTrend, isTrend},
		{"forecast_recovery_buffer_pct", m.ForecastRecoveryBufferPct, isForecast, false},
	}
	for _, s := range settings {
		switch {
		case s.value.IsUnknown():
		case !s.applies && !s.value.IsNull():
			diags.AddAttributeError(path.Root(s.name), "Unexpected "+s.name,
				fmt.Sprintf("%s does not apply to %s monitors.", s.name, detectionType))
		case s.required && s.value.IsNull():
			diags.AddAttributeError(path.Root(s.name), "Missing "+s.name,
				fmt.Sprintf("%s is required when detection_type is %q.", s.name, detectionType))
		}
	}

	if known(m.ComparisonOperator) && !slices.Contains(comparisonOperators, m.ComparisonOperator.ValueString()) {
		diags.AddAttributeError(path.Root("comparison_operator"), "Invalid comparison_operator",
			fmt.Sprintf("Expected one of: %s, got: %s", strings.Join(comparisonOperators, ", "), m.ComparisonOperator.ValueString()))
	}
	if known(m.EvaluationBasis) && !slices.Contains(evaluationBases, m.EvaluationBasis.ValueString()) {
		diags.AddAttributeError(path.Root("evaluation_basis"), "Invalid evaluation_basis",
			fmt.Sprintf("Expected one of: %s, got: %s", strings.Join(evaluationBases, ", "), m.EvaluationBasis.ValueString()))
	}
	if known(m.ThresholdTriggerValue) {
		if v := m.ThresholdTriggerValue.ValueFloat64(); v < minPositiveSetting || v > maxThresholdSetting {
			diags.AddAttributeError(path.Root("threshold_trigger_value"), "Invalid threshold_trigger_value",
				fmt.Sprintf("Must be between %g and %.0f.", minPositiveSetting, maxThresholdSetting))
		}
	}
	if known(m.TrendBasis) && !slices.Contains(trendBases, m.TrendBasis.ValueString()) {
		diags.AddAttributeError(path.Root("trend_basis"), "Invalid trend_basis",
			fmt.Sprintf("Expected one of: %s, got: %s", strings.Join(trendBases, ", "), m.TrendBasis.ValueString()))
	}
	if known(m.TrendGrowthPct) {
		if v := m.TrendGrowthPct.ValueFloat64(); v < 0 || (v > 0 && v < minPositiveSetting) || v > maxThresholdSetting {
			diags.AddAttributeError(path.Root("trend_growth_pct"), "Invalid trend_growth_pct",
				fmt.Sprintf("Must be 0, or between %g and %.0f.", minPositiveSetting, maxThresholdSetting))
		}
	}
	if known(m.ForecastRecoveryBufferPct) {
		if v := m.ForecastRecoveryBufferPct.ValueFloat64(); v < 0 || v > 100 {
			diags.AddAttributeError(path.Root("forecast_recovery_buffer_pct"), "Invalid forecast_recovery_buffer_pct", "Must be between 0 and 100.")
		}
	}
	if known(m.WarningLevels) {
		diags.Append(validateWarningLevels(ctx, m)...)
	}
	if isThreshold {
		diags.Append(validatePeriod(m)...)
	}
	if isForecast && known(m.GroupBy) && len(m.GroupBy.Elements()) > 0 {
		diags.AddAttributeError(path.Root("group_by"), "Unexpected group_by",
			"Forecast monitors run on the monitor's total spend and cannot be grouped.")
	}

	switch {
	case isTrend:
		diags.Append(validateTrendThreshold(m)...)
	case isThreshold || isForecast:
		if m.Threshold != nil {
			diags.AddAttributeError(path.Root("threshold"), "Unexpected threshold",
				fmt.Sprintf("The threshold block applies to anomaly and trend monitors. On a %s monitor, set threshold_trigger_value.", detectionType))
		}
	case m.Threshold != nil:
		diags.Append(validateThreshold(m.Threshold)...)
	}

	return diags
}

func validateWarningLevels(ctx context.Context, m MonitorResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics
	p := path.Root("warning_levels")

	if known(m.ComparisonOperator) && m.ComparisonOperator.ValueString() != "above" {
		diags.AddAttributeError(p, "Unexpected warning_levels",
			"Warning levels apply only when comparison_operator is \"above\".")
	}

	var levels []types.Int64
	diags.Append(m.WarningLevels.ElementsAs(ctx, &levels, false)...)
	if diags.HasError() {
		return diags
	}
	if len(levels) == 0 || len(levels) > maxWarningLevels {
		diags.AddAttributeError(p, "Invalid warning_levels",
			fmt.Sprintf("Provide 1 to %d levels, or remove the attribute for no warnings.", maxWarningLevels))
	}
	for _, l := range levels {
		if l.IsNull() {
			diags.AddAttributeError(p, "Invalid warning_levels", "A level cannot be null.")
			continue
		}
		if known(l) && (l.ValueInt64() < 1 || l.ValueInt64() > 99) {
			diags.AddAttributeError(p, "Invalid warning_levels",
				fmt.Sprintf("Each level must be a whole percentage from 1 to 99, got: %d. The monitor always alerts at 100.", l.ValueInt64()))
		}
	}
	return diags
}

func validatePeriod(m MonitorResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics

	if !known(m.EvaluationBasis) {
		return diags
	}
	period := []struct {
		name  string
		value attr.Value
	}{
		{"period_start_date", m.PeriodStartDate},
		{"period_end_date", m.PeriodEndDate},
		{"period_repeats", m.PeriodRepeats},
	}
	if m.EvaluationBasis.ValueString() != basisCustomPeriod {
		for _, f := range period {
			if known(f.value) {
				diags.AddAttributeError(path.Root(f.name), "Unexpected "+f.name,
					fmt.Sprintf("%s applies only when evaluation_basis is %q. month_to_date and year_to_date already restart each month and year, and rolling windows have no period.", f.name, basisCustomPeriod))
			}
		}
		return diags
	}

	parse := func(name string, v types.String) (time.Time, bool) {
		if !known(v) {
			return time.Time{}, false
		}
		day, err := time.Parse(calendarDayLayout, v.ValueString())
		if err != nil {
			diags.AddAttributeError(path.Root(name), "Invalid "+name,
				fmt.Sprintf("Expected a calendar date as YYYY-MM-DD, got: %q", v.ValueString()))
			return time.Time{}, false
		}
		return day, true
	}
	start, hasStart := parse("period_start_date", m.PeriodStartDate)
	end, hasEnd := parse("period_end_date", m.PeriodEndDate)

	if m.PeriodStartDate.IsNull() {
		diags.AddAttributeError(path.Root("period_start_date"), "Missing period_start_date",
			fmt.Sprintf("period_start_date is required when evaluation_basis is %q.", basisCustomPeriod))
	}
	if hasStart && hasEnd && end.Before(start) {
		diags.AddAttributeError(path.Root("period_end_date"), "Invalid period_end_date", "Must be on or after period_start_date.")
	}
	if m.PeriodEndDate.IsNull() {
		if known(m.ComparisonOperator) && m.ComparisonOperator.ValueString() == "below" {
			diags.AddAttributeError(path.Root("period_end_date"), "Missing period_end_date",
				"period_end_date is required when comparison_operator is \"below\".")
		}
		if known(m.PeriodRepeats) && m.PeriodRepeats.ValueBool() {
			diags.AddAttributeError(path.Root("period_end_date"), "Missing period_end_date",
				"period_end_date is required when period_repeats is true.")
		}
	}
	return diags
}

// A trend monitor's threshold is a dollar minimum only, and the one thing it alerts on when the growth rate is 0.
func validateTrendThreshold(m MonitorResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics
	p := path.Root("threshold")

	t := m.Threshold
	zeroGrowth := known(m.TrendGrowthPct) && m.TrendGrowthPct.ValueFloat64() == 0
	if t == nil {
		if zeroGrowth {
			diags.AddAttributeError(p, "Missing threshold",
				fmt.Sprintf("A trend_growth_pct of 0 needs a threshold block with a min_cost_impact of at least %g.", minPositiveSetting))
		}
		return diags
	}

	if known(t.Percentage) || known(t.Operator) {
		diags.AddAttributeError(p, "Unexpected threshold setting",
			"A trend monitor's threshold takes only min_cost_impact. Set the growth rate with trend_growth_pct.")
	}
	switch {
	case t.MinCostImpact.IsUnknown():
	case t.MinCostImpact.IsNull():
		diags.AddAttributeError(p, "Empty threshold",
			"Set min_cost_impact. To alert on the growth percentage alone, remove the threshold block.")
	default:
		v := t.MinCostImpact.ValueFloat64()
		if v < 0 || v > maxThresholdSetting {
			diags.AddAttributeError(p.AtName("min_cost_impact"), "Invalid min_cost_impact",
				fmt.Sprintf("Must be between 0 and %.0f.", maxThresholdSetting))
		} else if zeroGrowth && v < minPositiveSetting {
			diags.AddAttributeError(p.AtName("min_cost_impact"), "Invalid min_cost_impact",
				fmt.Sprintf("Must be at least %g when trend_growth_pct is 0.", minPositiveSetting))
		}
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
		if v := t.Percentage.ValueFloat64(); v < minPositiveSetting || v > maxThresholdSetting {
			diags.AddAttributeError(p.AtName("percentage"), "Invalid percentage",
				fmt.Sprintf("Must be between %g and %.0f.", minPositiveSetting, maxThresholdSetting))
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
