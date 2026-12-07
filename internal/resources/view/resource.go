//  SPDX-FileCopyrightText: Copyright (c) CloudZero, Inc. or its affiliates. All Rights Reserved.
//  SPDX-License-Identifier: Apache-2.0

package view

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"terraform-provider-cloudzero/internal/client"
)

var (
	_ resource.Resource                   = &ViewResource{}
	_ resource.ResourceWithConfigure      = &ViewResource{}
	_ resource.ResourceWithImportState    = &ViewResource{}
	_ resource.ResourceWithValidateConfig = &ViewResource{}
)

type ViewResource struct {
	client *client.Client
}

type viewAttributes struct {
	ID                          types.String `tfsdk:"id"`
	Name                        types.String `tfsdk:"name"`
	Description                 types.String `tfsdk:"description"`
	PrincipalDimension          types.String `tfsdk:"principal_dimension"`
	SecondaryDimension          types.String `tfsdk:"secondary_dimension"`
	AdditionalGroupByDimensions types.List   `tfsdk:"additional_group_by_dimensions"`
	Filter                      types.Map    `tfsdk:"filter"`
	Dimensions                  types.List   `tfsdk:"dimensions"`
	ExcludedDimensions          types.List   `tfsdk:"excluded_dimensions"`
	CostTypes                   types.List   `tfsdk:"cost_types"`
	PrimaryCostType             types.String `tfsdk:"primary_cost_type"`
	Granularity                 types.String `tfsdk:"granularity"`
	ChartType                   types.String `tfsdk:"chart_type"`
	SeriesCount                 types.Int64  `tfsdk:"series_count"`
	Notifications               types.Object `tfsdk:"notifications"`
	LastUpdated                 types.String `tfsdk:"last_updated"`
}

// ViewResourceModel maps the Terraform schema to Go types. Its blocks cannot hold unknown values,
// so use it for plan and state at apply time and viewConfigModel for configuration.
type ViewResourceModel struct {
	viewAttributes
	TimeRange   *ViewTimeRangeModel   `tfsdk:"time_range"`
	Connections *ViewConnectionsModel `tfsdk:"connections"`
}

type viewConfigModel struct {
	viewAttributes
	TimeRange   types.Object `tfsdk:"time_range"`
	Connections types.Object `tfsdk:"connections"`
}

type ViewTimeRangeModel struct {
	Unit   types.String `tfsdk:"unit"`
	Value  types.Int64  `tfsdk:"value"`
	Start  types.String `tfsdk:"start"`
	End    types.String `tfsdk:"end"`
	Anchor types.String `tfsdk:"anchor"`
}

type ViewConnectionsModel struct {
	Email *ViewConnectionsEmailModel  `tfsdk:"email"`
	Slack []ViewConnectionsSlackModel `tfsdk:"slack"`
}

type ViewConnectionsEmailModel struct {
	Addresses            types.List `tfsdk:"addresses"`
	IncludeAllOrganizers types.Bool `tfsdk:"include_all_organizers"`
}

type ViewConnectionsSlackModel struct {
	ID   types.String `tfsdk:"id"`
	Name types.String `tfsdk:"name"`
}

func NewViewResource() resource.Resource {
	return &ViewResource{}
}

func (r *ViewResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_view"
}

func (r *ViewResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a CloudZero View.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "View identifier.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "View name.",
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Description: "Free-form description, 1 to 1024 characters.",
			},
			"principal_dimension": schema.StringAttribute{
				Required:    true,
				Description: "Primary group-by dimension for the view, as a dimension ID such as `CZ:Account`.",
			},
			"secondary_dimension": schema.StringAttribute{
				Optional:    true,
				Description: "Second group-by dimension, as a dimension ID.",
			},
			"additional_group_by_dimensions": schema.ListAttribute{
				Optional:    true,
				Description: "Group-by dimensions after the second, in drill-down order. At most 8. Requires `secondary_dimension`.",
				ElementType: types.StringType,
			},
			"filter": schema.MapAttribute{
				Required: true,
				Description: "Filter mapping of dimension ID to values. Prefix the key to change the match: " +
					"`!` excludes the values, `&` matches values that contain the text, and `!&` excludes values that contain it.",
				ElementType: types.ListType{ElemType: types.StringType},
			},
			"dimensions": schema.ListAttribute{
				Optional:    true,
				Description: "Dimension IDs available in the view. Omit to allow every dimension. Cannot be combined with `excluded_dimensions`.",
				ElementType: types.StringType,
			},
			"excluded_dimensions": schema.ListAttribute{
				Optional:    true,
				Description: "Dimension IDs hidden in the view. Cannot be combined with `dimensions`.",
				ElementType: types.StringType,
			},
			"cost_types": schema.ListAttribute{
				Optional:    true,
				Description: "Cost types available in the view. Omit to allow every cost type. One or more of: " + quotedList(costTypes) + ".",
				ElementType: types.StringType,
			},
			"primary_cost_type": schema.StringAttribute{
				Optional:    true,
				Description: "Cost type the view opens with. One of: " + quotedList(costTypes) + ".",
			},
			"granularity": schema.StringAttribute{
				Optional:    true,
				Description: "Granularity the view opens with. One of: " + quotedList(granularities) + ".",
			},
			"chart_type": schema.StringAttribute{
				Optional:    true,
				Description: "Chart the view opens with. One of: " + quotedList(chartTypes) + ".",
			},
			"series_count": schema.Int64Attribute{
				Optional:    true,
				Description: "Number of series shown in the chart. At least 1.",
			},
			"notifications": schema.SingleNestedAttribute{
				Optional: true,
				Computed: true,
				Description: "Spend trend notifications sent to the view's connections. CloudZero turns both on when a view " +
					"is created unless set here. A setting left out keeps its current value, including one changed in the CloudZero app.",
				PlanModifiers: []planmodifier.Object{
					knownObjectFromState{},
				},
				Attributes: map[string]schema.Attribute{
					"weekly": schema.BoolAttribute{
						Optional:    true,
						Computed:    true,
						Description: "Whether the weekly spend trend notification is sent.",
						PlanModifiers: []planmodifier.Bool{
							knownBoolFromState{},
						},
					},
					"monthly": schema.BoolAttribute{
						Optional:    true,
						Computed:    true,
						Description: "Whether the monthly spend trend notification is sent.",
						PlanModifiers: []planmodifier.Bool{
							knownBoolFromState{},
						},
					},
				},
			},
			"last_updated": schema.StringAttribute{
				Computed:    true,
				Description: "UTC epoch timestamp of last update.",
			},
		},
		Blocks: map[string]schema.Block{
			"connections": schema.SingleNestedBlock{
				Description: "Notification recipients for this view.",
				Blocks: map[string]schema.Block{
					"email": schema.SingleNestedBlock{
						Description: "Email notification settings.",
						Attributes: map[string]schema.Attribute{
							"addresses": schema.ListAttribute{
								Optional:    true,
								Description: "Email addresses to notify.",
								ElementType: types.StringType,
							},
							"include_all_organizers": schema.BoolAttribute{
								Optional:    true,
								Computed:    true,
								Default:     booldefault.StaticBool(false),
								Description: "Whether to notify all organizers in the organization.",
							},
						},
					},
					"slack": schema.ListNestedBlock{
						Description: "Slack channel notifications.",
						NestedObject: schema.NestedBlockObject{
							Attributes: map[string]schema.Attribute{
								"id": schema.StringAttribute{
									Required:    true,
									Description: "Slack channel ID.",
								},
								"name": schema.StringAttribute{
									Optional: true,
									Computed: true,
									Description: "Slack channel name. CloudZero looks up the first channel's name from its ID, so leave " +
										"it unset there; a value that differs from the real name reports an error after the view is saved. " +
										"Set the name for any further channel.",
									PlanModifiers: []planmodifier.String{
										slackNameFromState{},
									},
								},
							},
						},
					},
				},
			},
			"time_range": schema.SingleNestedBlock{
				Description: "Time range the view opens with. Set exactly one form: `unit` and `value` for a rolling range, " +
					"`start` (and optionally `end`) for fixed dates, or `anchor` for a calendar range.",
				Attributes: map[string]schema.Attribute{
					"unit": schema.StringAttribute{
						Optional:    true,
						Description: "Unit of a rolling range. One of: " + quotedList(timeRangeUnits) + ".",
					},
					"value": schema.Int64Attribute{
						Optional:    true,
						Description: "Number of units in a rolling range. At least 1.",
					},
					"start": schema.StringAttribute{
						Optional:    true,
						Description: "Start of a fixed range, as an ISO 8601 datetime.",
					},
					"end": schema.StringAttribute{
						Optional:    true,
						Description: "End of a fixed range, as an ISO 8601 datetime. Omit for a range that runs to the present.",
					},
					"anchor": schema.StringAttribute{
						Optional:    true,
						Description: "Calendar range. One of: " + quotedList(timeRangeAnchors) + ".",
					},
				},
			},
		},
	}
}

func (r *ViewResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config viewConfigModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var timeRange *ViewTimeRangeModel
	if !config.TimeRange.IsNull() && !config.TimeRange.IsUnknown() {
		timeRange = &ViewTimeRangeModel{}
		resp.Diagnostics.Append(config.TimeRange.As(ctx, timeRange, basetypes.ObjectAsOptions{})...)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	resp.Diagnostics.Append(validateView(ctx, config.viewAttributes, timeRange)...)
}

func (r *ViewResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *client.Client, got: %T", req.ProviderData),
		)
		return
	}
	r.client = c
}

const notificationsUnconfirmed = "The view was saved, but CloudZero did not return its notification settings. " +
	"State holds the configured values, which may not match the view. If CloudZero returns the settings on the next " +
	"terraform plan, it shows a change when they were not applied. If it does not, that plan warns that the settings " +
	"could not be read; check the view's notification settings in CloudZero."

func (r *ViewResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ViewResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	apiReq := buildCreateRequest(ctx, plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	view, err := r.client.CreateView(ctx, apiReq)
	if err != nil {
		resp.Diagnostics.AddError("Error creating view",
			err.Error()+"\n\nIf the request reached CloudZero the view may exist. Check for it before applying again, and import it if it does.")
		return
	}

	if view.Notifications == nil {
		resp.Diagnostics.AddWarning("Notification settings not confirmed", notificationsUnconfirmed)
	}
	flattenView(ctx, view, &plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *ViewResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ViewResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	view, err := r.client.GetView(ctx, state.ID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading view", err.Error())
		return
	}

	if view.Notifications == nil {
		resp.Diagnostics.AddWarning("Notification settings not read",
			"CloudZero did not return this view's notification settings, so the values in state were kept and a change made outside Terraform would not be shown.")
	}
	flattenView(ctx, view, &state, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *ViewResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan ViewResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state ViewResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	apiReq := buildUpdateRequest(ctx, plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	view, err := r.client.UpdateView(ctx, state.ID.ValueString(), apiReq)
	if err != nil {
		resp.Diagnostics.AddError("Error updating view", err.Error())
		return
	}

	if apiReq.Notifications != nil && view.Notifications == nil {
		resp.Diagnostics.AddWarning("Notification settings not confirmed", notificationsUnconfirmed)
	}
	if plan.Notifications.IsUnknown() {
		plan.Notifications = state.Notifications
	}
	flattenView(ctx, view, &plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *ViewResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ViewResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteView(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error deleting view", err.Error())
		return
	}
}

func (r *ViewResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
