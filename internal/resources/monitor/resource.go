//  SPDX-FileCopyrightText: Copyright (c) CloudZero, Inc. or its affiliates. All Rights Reserved.
//  SPDX-License-Identifier: Apache-2.0

package monitor

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"terraform-provider-cloudzero/internal/client"
)

var (
	_ resource.Resource                   = &MonitorResource{}
	_ resource.ResourceWithConfigure      = &MonitorResource{}
	_ resource.ResourceWithImportState    = &MonitorResource{}
	_ resource.ResourceWithModifyPlan     = &MonitorResource{}
	_ resource.ResourceWithValidateConfig = &MonitorResource{}
)

type MonitorResource struct {
	client *client.Client
}

type MonitorResourceModel struct {
	ID            types.String               `tfsdk:"id"`
	Name          types.String               `tfsdk:"name"`
	Description   types.String               `tfsdk:"description"`
	DetectionType types.String               `tfsdk:"detection_type"`
	Filter        types.Map                  `tfsdk:"filter"`
	GroupBy       types.List                 `tfsdk:"group_by"`
	CostType      types.String               `tfsdk:"cost_type"`
	Enabled       types.Bool                 `tfsdk:"enabled"`
	Threshold     *MonitorThresholdModel     `tfsdk:"threshold"`
	Notifications *MonitorNotificationsModel `tfsdk:"notifications"`

	ComparisonOperator        types.String  `tfsdk:"comparison_operator"`
	EvaluationBasis           types.String  `tfsdk:"evaluation_basis"`
	ThresholdTriggerValue     types.Float64 `tfsdk:"threshold_trigger_value"`
	WarningLevels             types.Set     `tfsdk:"warning_levels"`
	PeriodStartDate           types.String  `tfsdk:"period_start_date"`
	PeriodEndDate             types.String  `tfsdk:"period_end_date"`
	PeriodRepeats             types.Bool    `tfsdk:"period_repeats"`
	TrendBasis                types.String  `tfsdk:"trend_basis"`
	TrendGrowthPct            types.Float64 `tfsdk:"trend_growth_pct"`
	ForecastRecoveryBufferPct types.Float64 `tfsdk:"forecast_recovery_buffer_pct"`

	OwnerID   types.String `tfsdk:"owner_id"`
	CreatedAt types.String `tfsdk:"created_at"`
	UpdatedAt types.String `tfsdk:"updated_at"`
}

type MonitorThresholdModel struct {
	MinCostImpact types.Float64 `tfsdk:"min_cost_impact"`
	Percentage    types.Float64 `tfsdk:"percentage"`
	Operator      types.String  `tfsdk:"operator"`
}

type MonitorNotificationsModel struct {
	Email          types.Set    `tfsdk:"email"`
	SlackChannelID types.String `tfsdk:"slack_channel_id"`
}

func NewMonitorResource() resource.Resource {
	return &MonitorResource{}
}

func (r *MonitorResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_monitor"
}

func (r *MonitorResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a CloudZero monitor. detection_type chooses how the monitor raises incidents, and each type takes its own settings: " +
			"anomaly (spend unusual for its own history), threshold (total spend over a window crosses a dollar amount), " +
			"trend (spend grows by more than a percentage), or forecast (month-end spend is projected above a dollar amount). " +
			"Monitors created by CloudZero (system monitors) cannot be managed with Terraform.\n\n" +
			"CloudZero rejects a monitor whose filter matches no cost data, a monitor whose detection settings (detection type and its settings, filter, grouping, cost type, and threshold) match an existing monitor, " +
			"and a detection type that is not available to your organization. To manage an existing monitor, import it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Monitor identifier.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "Monitor name, 1-255 characters.",
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Description: "Monitor description, up to 1000 characters.",
			},
			"detection_type": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(detectionAnomaly),
				Description: "How the monitor raises incidents: " + strings.Join(detectionTypes, ", ") + ". Defaults to anomaly. Changing it replaces the monitor.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplaceIf(detectionTypeRequiresReplace,
						"Changing the detection type replaces the monitor.",
						"Changing the detection type replaces the monitor.",
					),
				},
			},
			"comparison_operator": schema.StringAttribute{
				Optional:    true,
				Description: "Threshold monitors only, and required there: raise an incident when spend goes above or below threshold_trigger_value.",
			},
			"evaluation_basis": schema.StringAttribute{
				Optional: true,
				Description: "Threshold monitors only, and required there. The window whose total spend is compared to threshold_trigger_value: " + strings.Join(evaluationBases, ", ") + ". " +
					basisCustomPeriod + " compares spend over the dates in period_start_date and period_end_date.",
			},
			"period_start_date": schema.StringAttribute{
				Optional:    true,
				Description: "Threshold monitors with evaluation_basis \"" + basisCustomPeriod + "\" only, and required there. First day of the period, as YYYY-MM-DD. It may be in the past.",
			},
			"period_end_date": schema.StringAttribute{
				Optional: true,
				Description: "Threshold monitors with evaluation_basis \"" + basisCustomPeriod + "\" only. Last day of the period, as YYYY-MM-DD, on or after period_start_date. Omit for a period with no end. " +
					"Required when comparison_operator is \"below\" or period_repeats is true. CloudZero rejects a period that has already ended unless it repeats.",
			},
			"period_repeats": schema.BoolAttribute{
				Optional:    true,
				Description: "Threshold monitors with evaluation_basis \"" + basisCustomPeriod + "\" only. When true, the period starts again the day after it ends, for the same length: in calendar months when the period is a whole number of months, otherwise in days. Requires period_end_date.",
			},
			"threshold_trigger_value": schema.Float64Attribute{
				Optional:    true,
				Description: "Threshold and forecast monitors only, and required there. The dollar amount spend is compared to.",
			},
			"warning_levels": schema.SetAttribute{
				Optional:    true,
				Description: "Threshold monitors with comparison_operator \"above\" only. Up to five whole percentages of threshold_trigger_value, each from 1 to 99, at which to notify before spend reaches the amount. Omit for no warnings.",
				ElementType: types.Int64Type,
			},
			"trend_basis": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Trend monitors only. The spend compared: " + strings.Join(trendBases, ", ") + ". Defaults to " + defaultTrendBasis + ".",
				PlanModifiers: []planmodifier.String{
					stringDefaultForDetectionType{detectionType: detectionTrend, value: defaultTrendBasis},
				},
			},
			"trend_growth_pct": schema.Float64Attribute{
				Optional:    true,
				Description: "Trend monitors only, and required there. Growth in spend over trend_basis, in percent, that raises an incident. 0 alerts on threshold.min_cost_impact alone.",
			},
			"forecast_recovery_buffer_pct": schema.Float64Attribute{
				Optional:    true,
				Computed:    true,
				Description: fmt.Sprintf("Forecast monitors only. How far the projection must fall back below threshold_trigger_value, in percent from 0 to 100, before an open incident counts as recovered. Defaults to %g.", defaultForecastRecoveryBufferPct),
				PlanModifiers: []planmodifier.Float64{
					float64DefaultForDetectionType{detectionType: detectionForecast, value: defaultForecastRecoveryBufferPct},
				},
			},
			"filter": schema.MapAttribute{
				Optional:    true,
				Description: "Spend to watch. Map of dimension ID (e.g. \"services\", \"accounts\", or \"costcontext:Team\") to the values to match. Prefix a dimension ID with \"!\" to exclude its values, \"&\" for case-insensitive partial matching, or both. Omit to watch all spend.",
				ElementType: types.ListType{ElemType: types.StringType},
			},
			"group_by": schema.ListAttribute{
				Optional:    true,
				Description: "Dimension ID (e.g. \"accounts\") to group by, evaluating each value of that dimension on its own. At most one dimension. Not supported on forecast monitors.",
				ElementType: types.StringType,
			},
			"cost_type": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString("REAL_COST"),
				Description: "Cost type to monitor: " + strings.Join(costTypes, ", ") + ". Defaults to REAL_COST.",
			},
			"enabled": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(true),
				Description: "Whether the monitor runs. Defaults to true.",
			},
			"owner_id": schema.StringAttribute{
				Computed:    true,
				Description: "Who created the monitor. Monitors created with an API key show \"Set via API\".",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"created_at": schema.StringAttribute{
				Computed:    true,
				Description: "ISO 8601 UTC timestamp of creation.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"updated_at": schema.StringAttribute{
				Computed:    true,
				Description: "ISO 8601 UTC timestamp of last update.",
			},
		},
		Blocks: map[string]schema.Block{
			"threshold": schema.SingleNestedBlock{
				Description: "Anomaly and trend monitors only. On an anomaly monitor, the minimum impact for a detected anomaly to raise an incident; omit to raise one for every anomaly. " +
					"On a trend monitor, the minimum growth in dollars that must be met along with trend_growth_pct; omit to alert on the growth percentage alone " +
					"(CloudZero's own default for a new trend monitor is a 1000 minimum, which this resource does not apply).",
				Attributes: map[string]schema.Attribute{
					"min_cost_impact": schema.Float64Attribute{
						Optional:    true,
						Description: "Anomaly monitors: minimum daily spend above the expected range, in dollars. Trend monitors: minimum growth in spend over the compared period, in dollars.",
					},
					"percentage": schema.Float64Attribute{
						Optional:    true,
						Description: "Anomaly monitors only. Minimum daily spend above the expected range, as a percentage of its upper end.",
					},
					"operator": schema.StringAttribute{
						Optional:    true,
						Description: "Anomaly monitors only. How to combine min_cost_impact and percentage: AND or OR. Required when both are set, and not allowed otherwise.",
					},
				},
			},
			"notifications": schema.SingleNestedBlock{
				Description: "Where incident notifications are sent. Omit to send none.",
				Attributes: map[string]schema.Attribute{
					"email": schema.SetAttribute{
						Optional:    true,
						Description: "Email addresses to notify, in lowercase.",
						ElementType: types.StringType,
					},
					"slack_channel_id": schema.StringAttribute{
						Optional:    true,
						Description: "Slack channel ID to notify (e.g. \"C0123ABCD9\"), not the channel name. The CloudZero Slack integration must be connected.",
					},
				},
			},
		},
	}
}

// State written before detection_type existed has no value for it, and every monitor from then is an
// anomaly monitor. Planning "anomaly" over that null is not a change of type; planning anything else is.
func detectionTypeRequiresReplace(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
	resp.RequiresReplace = !req.StateValue.IsNull() || req.PlanValue.ValueString() != detectionAnomaly
}

func (r *MonitorResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *MonitorResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config MonitorResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(validateMonitor(ctx, config)...)
}

// The framework marks updated_at unknown only when the config itself differs from state. A default
// planned by an attribute plan modifier (removing trend_basis from config, say) is also an update.
func (r *MonitorResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() || req.Plan.Raw.Equal(req.State.Raw) {
		return
	}
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("updated_at"), types.StringUnknown())...)
}

func (r *MonitorResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan MonitorResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	apiReq := buildCreateRequest(ctx, plan, &resp.Diagnostics)
	notifications := plan.Notifications
	channels := expandNotifications(ctx, notifications, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	monitor, err := r.client.CreateMonitor(ctx, apiReq)
	if err != nil {
		resp.Diagnostics.AddError("Error creating monitor", err.Error())
		return
	}

	// Save the monitor before setting notifications so a failure there leaves it tracked (and tainted) rather than orphaned.
	flattenMonitor(ctx, monitor, &plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	if resp.Diagnostics.HasError() || notifications == nil {
		return
	}

	monitor, err = r.client.UpdateMonitorNotifications(ctx, monitor.ID, channels)
	if err != nil {
		resp.Diagnostics.AddError("Error setting monitor notifications", err.Error())
		return
	}

	flattenMonitor(ctx, monitor, &plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *MonitorResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state MonitorResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	monitor, err := r.client.GetMonitor(ctx, state.ID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading monitor", err.Error())
		return
	}

	resp.Diagnostics.Append(checkManageable(monitor)...)
	if resp.Diagnostics.HasError() {
		return
	}

	flattenMonitor(ctx, monitor, &state, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *MonitorResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan MonitorResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state MonitorResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := state.ID.ValueString()
	apiReq, changed := buildUpdateRequest(ctx, plan, state, &resp.Diagnostics)
	notificationsChanged := !notificationsEqual(plan.Notifications, state.Notifications)
	channels := expandNotifications(ctx, plan.Notifications, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	var monitor *client.Monitor
	var err error
	if changed {
		monitor, err = r.client.UpdateMonitor(ctx, id, apiReq)
		if err != nil {
			resp.Diagnostics.AddError("Error updating monitor", err.Error())
			return
		}
	}
	if notificationsChanged {
		monitor, err = r.client.UpdateMonitorNotifications(ctx, id, channels)
		if err != nil {
			resp.Diagnostics.AddError("Error updating monitor notifications", err.Error())
			return
		}
	}
	if monitor == nil {
		monitor, err = r.client.GetMonitor(ctx, id)
		if err != nil {
			resp.Diagnostics.AddError("Error reading monitor", err.Error())
			return
		}
	}

	flattenMonitor(ctx, monitor, &plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *MonitorResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state MonitorResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteMonitor(ctx, state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting monitor", err.Error())
	}
}

func (r *MonitorResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
