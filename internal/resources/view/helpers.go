//  SPDX-FileCopyrightText: Copyright (c) CloudZero, Inc. or its affiliates. All Rights Reserved.
//  SPDX-License-Identifier: Apache-2.0

package view

import (
	"context"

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

func flattenView(ctx context.Context, view *client.View, model *ViewResourceModel, diags *diag.Diagnostics) {
	model.ID = types.StringValue(view.ID)
	model.Name = types.StringValue(view.Name)
	model.PrincipalDimension = types.StringValue(view.PrincipalDimension)
	model.LastUpdated = types.StringValue(view.LastUpdated)

	// Flatten filter
	if view.Filter != nil {
		filterMap := make(map[string][]string)
		for k, v := range view.Filter {
			filterMap[k] = v
		}
		m, d := types.MapValueFrom(ctx, types.ListType{ElemType: types.StringType}, filterMap)
		diags.Append(d...)
		model.Filter = m
	}

	// Flatten connections
	if model.Connections == nil {
		model.Connections = &ViewConnectionsModel{}
	}
	if view.Connections.Email != nil {
		if model.Connections.Email == nil {
			model.Connections.Email = &ViewConnectionsEmailModel{
				Addresses: types.ListNull(types.StringType),
			}
		}
		if len(view.Connections.Email.Addresses) > 0 {
			addrs, d := types.ListValueFrom(ctx, types.StringType, view.Connections.Email.Addresses)
			diags.Append(d...)
			model.Connections.Email.Addresses = addrs
		} else if !model.Connections.Email.Addresses.IsNull() {
			model.Connections.Email.Addresses = types.ListNull(types.StringType)
		}
		model.Connections.Email.IncludeAllOrganizers = types.BoolValue(view.Connections.Email.IncludeAllOrganizers)
	}
	model.Connections.Slack = nil
	for _, s := range view.Connections.Slack {
		model.Connections.Slack = append(model.Connections.Slack, ViewConnectionsSlackModel{
			ID:   types.StringValue(s.ID),
			Name: types.StringValue(s.Name),
		})
	}

	// Legacy view anomalies are retired effective Jan 1, 2027; leave any
	// deprecated model.Anomalies block untouched in state to avoid drift.
}
