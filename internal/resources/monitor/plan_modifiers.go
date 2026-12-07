//  SPDX-FileCopyrightText: Copyright (c) CloudZero, Inc. or its affiliates. All Rights Reserved.
//  SPDX-License-Identifier: Apache-2.0

package monitor

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// A schema Default would give the setting to monitors of every detection type, and the API returns it
// only for its own. These plan the default on that one type and null on the rest.
type stringDefaultForDetectionType struct {
	detectionType string
	value         string
}

type float64DefaultForDetectionType struct {
	detectionType string
	value         float64
}

var (
	_ planmodifier.String  = stringDefaultForDetectionType{}
	_ planmodifier.Float64 = float64DefaultForDetectionType{}
)

func (m stringDefaultForDetectionType) Description(context.Context) string {
	return fmt.Sprintf("Defaults to %q on %s monitors.", m.value, m.detectionType)
}

func (m stringDefaultForDetectionType) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m stringDefaultForDetectionType) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.ConfigValue.IsNull() {
		return
	}
	switch plannedDetectionType(ctx, req.Plan, &resp.Diagnostics) {
	case types.StringUnknown():
		resp.PlanValue = types.StringUnknown()
	case types.StringValue(m.detectionType):
		resp.PlanValue = types.StringValue(m.value)
	default:
		resp.PlanValue = types.StringNull()
	}
}

func (m float64DefaultForDetectionType) Description(context.Context) string {
	return fmt.Sprintf("Defaults to %g on %s monitors.", m.value, m.detectionType)
}

func (m float64DefaultForDetectionType) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m float64DefaultForDetectionType) PlanModifyFloat64(ctx context.Context, req planmodifier.Float64Request, resp *planmodifier.Float64Response) {
	if !req.ConfigValue.IsNull() {
		return
	}
	switch plannedDetectionType(ctx, req.Plan, &resp.Diagnostics) {
	case types.StringUnknown():
		resp.PlanValue = types.Float64Unknown()
	case types.StringValue(m.detectionType):
		resp.PlanValue = types.Float64Value(m.value)
	default:
		resp.PlanValue = types.Float64Null()
	}
}

func plannedDetectionType(ctx context.Context, plan tfsdk.Plan, diags *diag.Diagnostics) types.String {
	var detectionType types.String
	diags.Append(plan.GetAttribute(ctx, path.Root("detection_type"), &detectionType)...)
	return detectionType
}
