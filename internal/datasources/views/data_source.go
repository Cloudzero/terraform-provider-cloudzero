//  SPDX-FileCopyrightText: Copyright (c) CloudZero, Inc. or its affiliates. All Rights Reserved.
//  SPDX-License-Identifier: Apache-2.0

package views

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"terraform-provider-cloudzero/internal/client"
)

var (
	_ datasource.DataSource              = &ViewsDataSource{}
	_ datasource.DataSourceWithConfigure = &ViewsDataSource{}
)

type ViewsDataSource struct {
	client *client.Client
}

type ViewsDataSourceModel struct {
	Views []ViewModel `tfsdk:"views"`
}

type ViewModel struct {
	ID                          types.String        `tfsdk:"id"`
	Name                        types.String        `tfsdk:"name"`
	Description                 types.String        `tfsdk:"description"`
	PrincipalDimension          types.String        `tfsdk:"principal_dimension"`
	SecondaryDimension          types.String        `tfsdk:"secondary_dimension"`
	AdditionalGroupByDimensions []types.String      `tfsdk:"additional_group_by_dimensions"`
	Filter                      map[string][]string `tfsdk:"filter"`
	Dimensions                  []types.String      `tfsdk:"dimensions"`
	ExcludedDimensions          []types.String      `tfsdk:"excluded_dimensions"`
	CostTypes                   []types.String      `tfsdk:"cost_types"`
	PrimaryCostType             types.String        `tfsdk:"primary_cost_type"`
	Granularity                 types.String        `tfsdk:"granularity"`
	ChartType                   types.String        `tfsdk:"chart_type"`
	SeriesCount                 types.Int64         `tfsdk:"series_count"`
	TimeRange                   *TimeRangeModel     `tfsdk:"time_range"`
	Connections                 ConnectionsModel    `tfsdk:"connections"`
	Notifications               *NotificationsModel `tfsdk:"notifications"`
	LastUpdated                 types.String        `tfsdk:"last_updated"`
}

type TimeRangeModel struct {
	Unit   types.String `tfsdk:"unit"`
	Value  types.Int64  `tfsdk:"value"`
	Start  types.String `tfsdk:"start"`
	End    types.String `tfsdk:"end"`
	Anchor types.String `tfsdk:"anchor"`
}

type ConnectionsModel struct {
	Email *EmailModel  `tfsdk:"email"`
	Slack []SlackModel `tfsdk:"slack"`
}

type EmailModel struct {
	Addresses            []types.String `tfsdk:"addresses"`
	IncludeAllOrganizers types.Bool     `tfsdk:"include_all_organizers"`
}

type SlackModel struct {
	ID   types.String `tfsdk:"id"`
	Name types.String `tfsdk:"name"`
}

type NotificationsModel struct {
	Weekly  types.Bool `tfsdk:"weekly"`
	Monthly types.Bool `tfsdk:"monthly"`
}

func NewViewsDataSource() datasource.DataSource {
	return &ViewsDataSource{}
}

func (d *ViewsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_views"
}

func (d *ViewsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists all CloudZero Views.",
		Attributes: map[string]schema.Attribute{
			"views": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Every view in the organization, with its full configuration.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":                  schema.StringAttribute{Computed: true, Description: "View identifier."},
						"name":                schema.StringAttribute{Computed: true, Description: "View name."},
						"description":         schema.StringAttribute{Computed: true, Description: "Free-form description."},
						"principal_dimension": schema.StringAttribute{Computed: true, Description: "Primary group-by dimension."},
						"secondary_dimension": schema.StringAttribute{Computed: true, Description: "Second group-by dimension."},
						"additional_group_by_dimensions": schema.ListAttribute{
							Computed: true, ElementType: types.StringType,
							Description: "Group-by dimensions after the second, in drill-down order. Null when none are set.",
						},
						"filter": schema.MapAttribute{
							Computed: true, ElementType: types.ListType{ElemType: types.StringType},
							Description: "Filter mapping of dimension ID to values. A `!`, `&`, or `!&` key prefix means exclude, contains, or does not contain.",
						},
						"dimensions": schema.ListAttribute{
							Computed: true, ElementType: types.StringType,
							Description: "Dimension IDs available in the view. Null when every dimension is available.",
						},
						"excluded_dimensions": schema.ListAttribute{
							Computed: true, ElementType: types.StringType,
							Description: "Dimension IDs hidden in the view. Null when none are set.",
						},
						"cost_types": schema.ListAttribute{
							Computed: true, ElementType: types.StringType,
							Description: "Cost types available in the view. Null when every cost type is available.",
						},
						"primary_cost_type": schema.StringAttribute{Computed: true, Description: "Cost type the view opens with."},
						"granularity":       schema.StringAttribute{Computed: true, Description: "Granularity the view opens with."},
						"chart_type":        schema.StringAttribute{Computed: true, Description: "Chart the view opens with."},
						"series_count":      schema.Int64Attribute{Computed: true, Description: "Number of series shown in the chart."},
						"time_range": schema.SingleNestedAttribute{
							Computed:    true,
							Description: "Time range the view opens with: a rolling range (`unit` and `value`), fixed dates (`start`, `end`), or a calendar range (`anchor`).",
							Attributes: map[string]schema.Attribute{
								"unit":   schema.StringAttribute{Computed: true, Description: "Unit of a rolling range."},
								"value":  schema.Int64Attribute{Computed: true, Description: "Number of units in a rolling range."},
								"start":  schema.StringAttribute{Computed: true, Description: "Start of a fixed range."},
								"end":    schema.StringAttribute{Computed: true, Description: "End of a fixed range."},
								"anchor": schema.StringAttribute{Computed: true, Description: "Calendar range."},
							},
						},
						"connections": schema.SingleNestedAttribute{
							Computed:    true,
							Description: "Notification recipients for the view.",
							Attributes: map[string]schema.Attribute{
								"email": schema.SingleNestedAttribute{
									Computed:    true,
									Description: "Email notification settings.",
									Attributes: map[string]schema.Attribute{
										"addresses": schema.ListAttribute{
											Computed: true, ElementType: types.StringType,
											Description: "Email addresses to notify.",
										},
										"include_all_organizers": schema.BoolAttribute{
											Computed: true, Description: "Whether all organizers in the organization are notified.",
										},
									},
								},
								"slack": schema.ListNestedAttribute{
									Computed:    true,
									Description: "Slack channels to notify.",
									NestedObject: schema.NestedAttributeObject{
										Attributes: map[string]schema.Attribute{
											"id":   schema.StringAttribute{Computed: true, Description: "Slack channel ID."},
											"name": schema.StringAttribute{Computed: true, Description: "Slack channel name."},
										},
									},
								},
							},
						},
						"notifications": schema.SingleNestedAttribute{
							Computed:    true,
							Description: "Spend trend notification settings. Null when they could not be read.",
							Attributes: map[string]schema.Attribute{
								"weekly":  schema.BoolAttribute{Computed: true, Description: "Whether the weekly spend trend notification is sent."},
								"monthly": schema.BoolAttribute{Computed: true, Description: "Whether the monthly spend trend notification is sent."},
							},
						},
						"last_updated": schema.StringAttribute{Computed: true, Description: "UTC epoch timestamp of last update."},
					},
				},
			},
		},
	}
}

func (d *ViewsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Data Source Configure Type",
			fmt.Sprintf("Expected *client.Client, got: %T", req.ProviderData),
		)
		return
	}
	d.client = c
}

func (d *ViewsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	views, err := d.client.ListViews(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error listing views", err.Error())
		return
	}

	state := ViewsDataSourceModel{Views: []ViewModel{}}
	for _, v := range views {
		state.Views = append(state.Views, flattenView(v))
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func stringValues(in []string) []types.String {
	if len(in) == 0 {
		return nil
	}
	out := make([]types.String, len(in))
	for i, s := range in {
		out[i] = types.StringValue(s)
	}
	return out
}

func stringOrNull(s string) types.String {
	if s == "" {
		return types.StringNull()
	}
	return types.StringValue(s)
}

func flattenView(v client.View) ViewModel {
	m := ViewModel{
		ID:                          types.StringValue(v.ID),
		Name:                        types.StringValue(v.Name),
		Description:                 types.StringPointerValue(v.Description),
		PrincipalDimension:          types.StringValue(v.PrincipalDimension),
		SecondaryDimension:          types.StringPointerValue(v.SecondaryDimension),
		AdditionalGroupByDimensions: stringValues(v.AdditionalGroupByDimensions),
		Filter:                      v.Filter,
		Dimensions:                  stringValues(v.Dimensions),
		ExcludedDimensions:          stringValues(v.ExcludedDimensions),
		CostTypes:                   stringValues(v.CostTypes),
		PrimaryCostType:             types.StringPointerValue(v.PrimaryCostType),
		Granularity:                 types.StringPointerValue(v.Granularity),
		ChartType:                   types.StringPointerValue(v.ChartType),
		SeriesCount:                 types.Int64PointerValue(v.SeriesCount),
		LastUpdated:                 types.StringValue(v.LastUpdated),
	}
	if m.Filter == nil {
		m.Filter = map[string][]string{}
	}
	if t := v.TimeRange; t != nil && *t != (client.ViewTimeRange{}) {
		m.TimeRange = &TimeRangeModel{
			Unit:   types.StringPointerValue(t.Unit),
			Value:  types.Int64PointerValue(t.Value),
			Start:  types.StringPointerValue(t.Start),
			End:    types.StringPointerValue(t.End),
			Anchor: types.StringPointerValue(t.Anchor),
		}
	}
	if e := v.Connections.Email; e != nil {
		m.Connections.Email = &EmailModel{
			Addresses:            stringValues(e.Addresses),
			IncludeAllOrganizers: types.BoolValue(e.IncludeAllOrganizers),
		}
	}
	m.Connections.Slack = []SlackModel{}
	for _, s := range v.Connections.Slack {
		m.Connections.Slack = append(m.Connections.Slack, SlackModel{ID: types.StringValue(s.ID), Name: stringOrNull(s.Name)})
	}
	if n := v.Notifications; n != nil {
		m.Notifications = &NotificationsModel{Weekly: types.BoolPointerValue(n.Weekly), Monthly: types.BoolPointerValue(n.Monthly)}
	}
	return m
}
