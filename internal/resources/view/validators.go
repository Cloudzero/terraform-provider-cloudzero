//  SPDX-FileCopyrightText: Copyright (c) CloudZero, Inc. or its affiliates. All Rights Reserved.
//  SPDX-License-Identifier: Apache-2.0

package view

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	costTypes = []string{
		"billed_cost",
		"discounted_cost",
		"amortized_cost",
		"discounted_amortized_cost",
		"real_cost",
		"on_demand_cost",
		"invoiced_amortized_cost",
		"usage_amount",
		"custom_cost",
	}
	granularities    = []string{"hourly", "daily", "weekly", "30days", "monthly"}
	chartTypes       = []string{"bar", "line", "area", "treemap"}
	timeRangeUnits   = []string{"hours", "days", "weeks", "months", "years"}
	timeRangeAnchors = []string{"month_to_date", "year_to_date", "last_month"}
)

const (
	maxDescriptionLength   = 1024
	maxDimensionLength     = 1024
	maxAdditionalGroupBy   = 8
	emptyListNotRoundTrips = "The API stores an empty list as unset, so the applied value would not match the configuration. Remove the attribute instead."
)

func quotedList(values []string) string {
	return "`" + strings.Join(values, "`, `") + "`"
}

// validateView rejects before apply what the API would otherwise reject or silently rewrite.
func validateView(ctx context.Context, m viewAttributes, timeRange *ViewTimeRangeModel) diag.Diagnostics {
	var diags diag.Diagnostics

	if !m.Description.IsNull() && !m.Description.IsUnknown() {
		if n := utf8.RuneCountInString(m.Description.ValueString()); n < 1 || n > maxDescriptionLength {
			diags.AddAttributeError(path.Root("description"), "Invalid description",
				fmt.Sprintf("Must be 1-%d characters. Remove the attribute for no description.", maxDescriptionLength))
		}
	}

	validateOneOf(&diags, path.Root("primary_cost_type"), m.PrimaryCostType, costTypes)
	validateOneOf(&diags, path.Root("granularity"), m.Granularity, granularities)
	validateOneOf(&diags, path.Root("chart_type"), m.ChartType, chartTypes)

	if !m.SeriesCount.IsNull() && !m.SeriesCount.IsUnknown() && m.SeriesCount.ValueInt64() < 1 {
		diags.AddAttributeError(path.Root("series_count"), "Invalid series_count", "Must be at least 1.")
	}

	dimensions := validateStringList(ctx, &diags, path.Root("dimensions"), m.Dimensions, nil)
	excluded := validateStringList(ctx, &diags, path.Root("excluded_dimensions"), m.ExcludedDimensions, nil)
	if len(dimensions) > 0 && len(excluded) > 0 {
		diags.AddAttributeError(path.Root("excluded_dimensions"), "Conflicting dimension lists",
			"Set dimensions or excluded_dimensions, not both.")
	}
	validateStringList(ctx, &diags, path.Root("cost_types"), m.CostTypes, costTypes)

	additional := validateStringList(ctx, &diags, path.Root("additional_group_by_dimensions"), m.AdditionalGroupByDimensions, nil)
	if len(additional) > maxAdditionalGroupBy {
		diags.AddAttributeError(path.Root("additional_group_by_dimensions"), "Too many group-by dimensions",
			fmt.Sprintf("At most %d are allowed.", maxAdditionalGroupBy))
	}
	if len(additional) > 0 && m.SecondaryDimension.IsNull() {
		diags.AddAttributeError(path.Root("additional_group_by_dimensions"), "Missing secondary_dimension",
			"additional_group_by_dimensions holds the group-by levels after the second, so secondary_dimension must be set.")
	}

	if timeRange != nil {
		diags.Append(validateTimeRange(timeRange)...)
	}

	return diags
}

func validateOneOf(diags *diag.Diagnostics, p path.Path, v types.String, allowed []string) {
	if v.IsNull() || v.IsUnknown() || slices.Contains(allowed, v.ValueString()) {
		return
	}
	diags.AddAttributeError(p, "Invalid value",
		fmt.Sprintf("Expected one of: %s, got: %s", strings.Join(allowed, ", "), v.ValueString()))
}

// validateStringList returns the list's values once every element is known, and nil otherwise.
// A nil allowed list accepts any dimension ID.
func validateStringList(ctx context.Context, diags *diag.Diagnostics, p path.Path, l types.List, allowed []string) []string {
	if l.IsNull() || l.IsUnknown() {
		return nil
	}
	var elems []types.String
	if d := l.ElementsAs(ctx, &elems, false); d.HasError() {
		diags.Append(d...)
		return nil
	}
	if len(elems) == 0 {
		diags.AddAttributeError(p, "Empty list", emptyListNotRoundTrips)
		return nil
	}

	values := make([]string, 0, len(elems))
	for i, e := range elems {
		if e.IsUnknown() {
			return nil
		}
		v := e.ValueString()
		switch {
		case e.IsNull() || v == "":
			diags.AddAttributeError(p.AtListIndex(i), "Empty value", "Each element must be a non-empty string.")
		case slices.Contains(values, v):
			diags.AddAttributeError(p.AtListIndex(i), "Duplicate value",
				fmt.Sprintf("%q is listed more than once. The API drops duplicates, so the applied value would not match the configuration.", v))
		case allowed != nil && !slices.Contains(allowed, v):
			diags.AddAttributeError(p.AtListIndex(i), "Invalid value",
				fmt.Sprintf("Expected one of: %s, got: %s", strings.Join(allowed, ", "), v))
		case allowed == nil && utf8.RuneCountInString(v) > maxDimensionLength:
			diags.AddAttributeError(p.AtListIndex(i), "Invalid value",
				fmt.Sprintf("Must be at most %d characters.", maxDimensionLength))
		}
		values = append(values, v)
	}
	return values
}

func validateTimeRange(t *ViewTimeRangeModel) diag.Diagnostics {
	var diags diag.Diagnostics
	p := path.Root("time_range")

	if t.Unit.IsUnknown() || t.Value.IsUnknown() || t.Start.IsUnknown() || t.End.IsUnknown() || t.Anchor.IsUnknown() {
		return diags
	}

	relative := !t.Unit.IsNull() || !t.Value.IsNull()
	absolute := !t.Start.IsNull() || !t.End.IsNull()
	anchored := !t.Anchor.IsNull()

	forms := 0
	for _, set := range []bool{relative, absolute, anchored} {
		if set {
			forms++
		}
	}
	if forms != 1 {
		diags.AddAttributeError(p, "Invalid time_range",
			"Set exactly one form: unit and value, start (with an optional end), or anchor.")
		return diags
	}

	switch {
	case relative:
		if t.Unit.IsNull() || t.Value.IsNull() {
			diags.AddAttributeError(p, "Invalid time_range", "A rolling range needs both unit and value.")
			return diags
		}
		validateOneOf(&diags, p.AtName("unit"), t.Unit, timeRangeUnits)
		if t.Value.ValueInt64() < 1 {
			diags.AddAttributeError(p.AtName("value"), "Invalid value", "Must be at least 1.")
		}
	case absolute:
		if t.Start.IsNull() {
			diags.AddAttributeError(p, "Invalid time_range", "A fixed range needs start.")
		}
	case anchored:
		validateOneOf(&diags, p.AtName("anchor"), t.Anchor, timeRangeAnchors)
	}
	return diags
}
