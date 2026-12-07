//  SPDX-FileCopyrightText: Copyright (c) CloudZero, Inc. or its affiliates. All Rights Reserved.
//  SPDX-License-Identifier: Apache-2.0

package view

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"terraform-provider-cloudzero/internal/client"
)

func expandFilter(ctx context.Context, m types.Map, diags *diag.Diagnostics) map[string][]string {
	if m.IsNull() || m.IsUnknown() {
		return nil
	}

	var raw map[string][]string
	diags.Append(m.ElementsAs(ctx, &raw, false)...)
	return raw
}

func expandConnections(ctx context.Context, c *ViewConnectionsModel, diags *diag.Diagnostics) client.ViewConnections {
	if c == nil {
		return client.ViewConnections{}
	}

	result := client.ViewConnections{}

	if c.Email != nil {
		email := &client.ViewConnectionsEmail{
			IncludeAllOrganizers: c.Email.IncludeAllOrganizers.ValueBool(),
		}
		if !c.Email.Addresses.IsNull() && !c.Email.Addresses.IsUnknown() {
			var addrs []string
			diags.Append(c.Email.Addresses.ElementsAs(ctx, &addrs, false)...)
			email.Addresses = addrs
		}
		result.Email = email
	}

	for _, s := range c.Slack {
		result.Slack = append(result.Slack, client.ViewConnectionsSlack{
			ID:   s.ID.ValueString(),
			Name: s.Name.ValueString(),
		})
	}

	return result
}

var notificationsAttrTypes = map[string]attr.Type{
	"weekly":  types.BoolType,
	"monthly": types.BoolType,
}

func expandStrings(ctx context.Context, l types.List, diags *diag.Diagnostics) []string {
	if l.IsNull() || l.IsUnknown() {
		return nil
	}
	var out []string
	diags.Append(l.ElementsAs(ctx, &out, false)...)
	return out
}

func expandTimeRange(t *ViewTimeRangeModel) *client.ViewTimeRange {
	if t == nil {
		return nil
	}
	return &client.ViewTimeRange{
		Unit:   t.Unit.ValueStringPointer(),
		Value:  t.Value.ValueInt64Pointer(),
		Start:  t.Start.ValueStringPointer(),
		End:    t.End.ValueStringPointer(),
		Anchor: t.Anchor.ValueStringPointer(),
	}
}

// expandNotifications returns the flags the plan knows, or nil when it knows none. On create that
// leaves an unset flag to the API default; on update an unset flag carries its stored value.
func expandNotifications(o types.Object) *client.ViewNotifications {
	if o.IsNull() || o.IsUnknown() {
		return nil
	}
	n := &client.ViewNotifications{}
	if v, ok := o.Attributes()["weekly"].(types.Bool); ok && !v.IsUnknown() {
		n.Weekly = v.ValueBoolPointer()
	}
	if v, ok := o.Attributes()["monthly"].(types.Bool); ok && !v.IsUnknown() {
		n.Monthly = v.ValueBoolPointer()
	}
	if n.Weekly == nil && n.Monthly == nil {
		return nil
	}
	return n
}

func buildCreateRequest(ctx context.Context, m ViewResourceModel, diags *diag.Diagnostics) client.CreateViewRequest {
	return client.CreateViewRequest{
		Name:                        m.Name.ValueString(),
		Description:                 m.Description.ValueStringPointer(),
		PrincipalDimension:          m.PrincipalDimension.ValueString(),
		SecondaryDimension:          m.SecondaryDimension.ValueStringPointer(),
		AdditionalGroupByDimensions: expandStrings(ctx, m.AdditionalGroupByDimensions, diags),
		Filter:                      expandFilter(ctx, m.Filter, diags),
		Dimensions:                  expandStrings(ctx, m.Dimensions, diags),
		ExcludedDimensions:          expandStrings(ctx, m.ExcludedDimensions, diags),
		CostTypes:                   expandStrings(ctx, m.CostTypes, diags),
		PrimaryCostType:             m.PrimaryCostType.ValueStringPointer(),
		Granularity:                 m.Granularity.ValueStringPointer(),
		TimeRange:                   expandTimeRange(m.TimeRange),
		ChartType:                   m.ChartType.ValueStringPointer(),
		SeriesCount:                 m.SeriesCount.ValueInt64Pointer(),
		Connections:                 expandConnections(ctx, m.Connections, diags),
		Notifications:               expandNotifications(m.Notifications),
	}
}

func buildUpdateRequest(ctx context.Context, m ViewResourceModel, diags *diag.Diagnostics) client.UpdateViewRequest {
	return client.UpdateViewRequest{
		Name:                        m.Name.ValueString(),
		Description:                 m.Description.ValueStringPointer(),
		PrincipalDimension:          m.PrincipalDimension.ValueString(),
		SecondaryDimension:          m.SecondaryDimension.ValueStringPointer(),
		AdditionalGroupByDimensions: expandStrings(ctx, m.AdditionalGroupByDimensions, diags),
		Filter:                      expandFilter(ctx, m.Filter, diags),
		Dimensions:                  expandStrings(ctx, m.Dimensions, diags),
		ExcludedDimensions:          expandStrings(ctx, m.ExcludedDimensions, diags),
		CostTypes:                   expandStrings(ctx, m.CostTypes, diags),
		PrimaryCostType:             m.PrimaryCostType.ValueStringPointer(),
		Granularity:                 m.Granularity.ValueStringPointer(),
		TimeRange:                   expandTimeRange(m.TimeRange),
		ChartType:                   m.ChartType.ValueStringPointer(),
		SeriesCount:                 m.SeriesCount.ValueInt64Pointer(),
		Connections:                 expandConnections(ctx, m.Connections, diags),
		Notifications:               expandNotifications(m.Notifications),
	}
}

func flattenStrings(ctx context.Context, in []string, diags *diag.Diagnostics) types.List {
	if len(in) == 0 {
		return types.ListNull(types.StringType)
	}
	l, d := types.ListValueFrom(ctx, types.StringType, in)
	diags.Append(d...)
	return l
}

func flattenTimeRange(t *client.ViewTimeRange) *ViewTimeRangeModel {
	// An empty object, or a form this provider does not model, is treated as unset: a block of nulls
	// could never match a configuration.
	if t == nil || *t == (client.ViewTimeRange{}) {
		return nil
	}
	return &ViewTimeRangeModel{
		Unit:   types.StringPointerValue(t.Unit),
		Value:  types.Int64PointerValue(t.Value),
		Start:  types.StringPointerValue(t.Start),
		End:    types.StringPointerValue(t.End),
		Anchor: types.StringPointerValue(t.Anchor),
	}
}

// flattenNotifications prefers what the API reported. An update response carries the settings only
// when the request set them, and a read can omit them, so otherwise the planned or prior value stands.
func flattenNotifications(n *client.ViewNotifications, prior types.Object, diags *diag.Diagnostics) types.Object {
	values := map[string]attr.Value{
		"weekly":  types.BoolNull(),
		"monthly": types.BoolNull(),
	}
	if !prior.IsNull() && !prior.IsUnknown() {
		for k, v := range prior.Attributes() {
			if !v.IsUnknown() {
				values[k] = v
			}
		}
	}
	if n != nil {
		if n.Weekly != nil {
			values["weekly"] = types.BoolValue(*n.Weekly)
		}
		if n.Monthly != nil {
			values["monthly"] = types.BoolValue(*n.Monthly)
		}
	}
	o, d := types.ObjectValue(notificationsAttrTypes, values)
	diags.Append(d...)
	return o
}

func flattenView(ctx context.Context, view *client.View, model *ViewResourceModel, diags *diag.Diagnostics) {
	model.ID = types.StringValue(view.ID)
	model.Name = types.StringValue(view.Name)
	model.Description = types.StringPointerValue(view.Description)
	model.PrincipalDimension = types.StringValue(view.PrincipalDimension)
	model.SecondaryDimension = types.StringPointerValue(view.SecondaryDimension)
	model.AdditionalGroupByDimensions = flattenStrings(ctx, view.AdditionalGroupByDimensions, diags)
	model.Dimensions = flattenStrings(ctx, view.Dimensions, diags)
	model.ExcludedDimensions = flattenStrings(ctx, view.ExcludedDimensions, diags)
	model.CostTypes = flattenStrings(ctx, view.CostTypes, diags)
	model.PrimaryCostType = types.StringPointerValue(view.PrimaryCostType)
	model.Granularity = types.StringPointerValue(view.Granularity)
	model.TimeRange = flattenTimeRange(view.TimeRange)
	model.ChartType = types.StringPointerValue(view.ChartType)
	model.SeriesCount = types.Int64PointerValue(view.SeriesCount)
	model.Notifications = flattenNotifications(view.Notifications, model.Notifications, diags)
	model.LastUpdated = types.StringValue(view.LastUpdated)

	if view.Filter != nil {
		m, d := types.MapValueFrom(ctx, types.ListType{ElemType: types.StringType}, view.Filter)
		diags.Append(d...)
		model.Filter = m
	}

	flattenConnections(ctx, view.Connections, model, diags)
}

func flattenConnections(ctx context.Context, c client.ViewConnections, model *ViewResourceModel, diags *diag.Diagnostics) {
	email := c.Email
	emailIsDefault := email == nil || (len(email.Addresses) == 0 && !email.IncludeAllOrganizers)
	// An omitted block stays omitted while the API reports nothing but its defaults; otherwise
	// Terraform would see a block appear that the configuration never declared.
	if model.Connections == nil {
		if emailIsDefault && len(c.Slack) == 0 {
			return
		}
		model.Connections = &ViewConnectionsModel{}
	}
	if model.Connections.Email != nil || !emailIsDefault {
		if email == nil {
			email = &client.ViewConnectionsEmail{}
		}
		addresses := flattenStrings(ctx, email.Addresses, diags)
		// The API reports no addresses the same way whether the list was empty or never set.
		if prior := model.Connections.Email; len(email.Addresses) == 0 && prior != nil && !prior.Addresses.IsNull() && !prior.Addresses.IsUnknown() && len(prior.Addresses.Elements()) == 0 {
			addresses = prior.Addresses
		}
		model.Connections.Email = &ViewConnectionsEmailModel{
			Addresses:            addresses,
			IncludeAllOrganizers: types.BoolValue(email.IncludeAllOrganizers),
		}
	}
	model.Connections.Slack = nil
	for _, s := range c.Slack {
		name := types.StringNull()
		if s.Name != "" {
			name = types.StringValue(s.Name)
		}
		model.Connections.Slack = append(model.Connections.Slack, ViewConnectionsSlackModel{ID: types.StringValue(s.ID), Name: name})
	}
}
