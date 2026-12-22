//  SPDX-FileCopyrightText: Copyright (c) CloudZero, Inc. or its affiliates. All Rights Reserved.
//  SPDX-License-Identifier: Apache-2.0

package costformation_definition

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"terraform-provider-cloudzero/internal/client"
)

var (
	_ resource.Resource                   = &CostFormationDefinitionResource{}
	_ resource.ResourceWithConfigure      = &CostFormationDefinitionResource{}
	_ resource.ResourceWithImportState    = &CostFormationDefinitionResource{}
	_ resource.ResourceWithValidateConfig = &CostFormationDefinitionResource{}
)

type CostFormationDefinitionResource struct {
	client *client.Client
}

type CostFormationDefinitionResourceModel struct {
	ID            types.String `tfsdk:"id"`
	Definition    types.String `tfsdk:"definition"`
	Namespace     types.String `tfsdk:"namespace"`
	Version       types.String `tfsdk:"version"`
	LastUpdated   types.String `tfsdk:"last_updated"`
	LastUpdatedBy types.String `tfsdk:"last_updated_by"`
}

func NewCostFormationDefinitionResource() resource.Resource {
	return &CostFormationDefinitionResource{}
}

func (r *CostFormationDefinitionResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_costformation_definition"
}

func (r *CostFormationDefinitionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Publishes a CloudZero CostFormation YAML definition. CostFormation versions are append-only: each create or update validates the YAML and publishes a new version.\n\n" +
			"CloudZero does not provide an API to delete CostFormation definition versions. Destroying this resource removes it from Terraform state only and leaves published versions intact in CloudZero.\n\n" +
			"Creating this resource fails if a definition already exists for the namespace, so it never publishes over one managed elsewhere. Bring an existing definition under management with `terraform import`, which fetches the latest published version and populates `definition`, `version`, `last_updated` and `last_updated_by`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Resource identifier (the namespace name, or \"default\" for the default definition).",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"definition": schema.StringAttribute{
				Required:    true,
				Description: "CostFormation definition as a single YAML document (up to 10 MB). When built with `yamlencode`, map keys are sorted alphabetically while list order, which is what matters for rules and transforms, is preserved.",
			},
			"namespace": schema.StringAttribute{
				Optional:    true,
				Description: "CostFormation namespace for multi-file definitions. Omit to manage the default definition; the value \"default\" is reserved. Changing this forces replacement.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"version": schema.StringAttribute{
				Computed:    true,
				Description: "Published CostFormation definition version number.",
			},
			"last_updated": schema.StringAttribute{
				Computed:    true,
				Description: "UTC epoch timestamp of the last update.",
			},
			"last_updated_by": schema.StringAttribute{
				Computed:    true,
				Description: "User or API key that published the version.",
			},
		},
	}
}

func (r *CostFormationDefinitionResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *CostFormationDefinitionResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config CostFormationDefinitionResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(validateCostFormationDefinition(config)...)
	if !config.Namespace.IsNull() && !config.Namespace.IsUnknown() && config.Namespace.ValueString() == defaultResourceID {
		resp.Diagnostics.AddAttributeError(
			path.Root("namespace"),
			"Reserved CostFormation namespace",
			fmt.Sprintf("%q identifies the default definition; omit namespace to manage it.", defaultResourceID),
		)
	}
}

func (r *CostFormationDefinitionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan CostFormationDefinitionResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	namespace := namespaceValue(plan.Namespace)
	opts := client.CreateCostFormationDefinitionVersionOptions{
		Namespace: namespace,
	}

	existing, err := r.client.GetLatestCostFormationDefinitionVersion(ctx, namespace)
	switch {
	case err == nil:
		resp.Diagnostics.AddError(
			"CostFormation definition already exists",
			fmt.Sprintf("A CostFormation definition already exists for %s (version %s). Creating it would publish over it. "+
				"Bring it under Terraform management first with `terraform import`, using %q as the import ID.",
				describeNamespace(namespace), existing.Version, resourceID(namespace)),
		)
		return
	case !client.IsNotFound(err):
		resp.Diagnostics.AddError("Error checking for an existing CostFormation definition", err.Error())
		return
	}

	if err := r.client.ValidateCostFormationDefinition(ctx, plan.Definition.ValueString(), opts); err != nil {
		resp.Diagnostics.AddError("Error validating CostFormation definition", err.Error())
		return
	}

	version, err := r.client.CreateCostFormationDefinitionVersion(ctx, plan.Definition.ValueString(), opts)
	if err != nil {
		resp.Diagnostics.AddError("Error publishing CostFormation definition", err.Error())
		return
	}

	plan.ID = types.StringValue(resourceID(namespace))
	flattenVersion(version, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *CostFormationDefinitionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state CostFormationDefinitionResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	namespace := namespaceValue(state.Namespace)
	version, err := r.client.GetLatestCostFormationDefinitionVersion(ctx, namespace)
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading CostFormation definition", err.Error())
		return
	}

	if version.URI == "" {
		resp.Diagnostics.AddError(
			"Error reading CostFormation definition",
			fmt.Sprintf("CostFormation version %q response did not include a definition URI.", version.Version),
		)
		return
	}

	remoteDefinition, err := r.client.DownloadCostFormationDefinition(ctx, version.URI)
	if err != nil {
		resp.Diagnostics.AddError("Error downloading CostFormation definition", err.Error())
		return
	}

	if state.Definition.IsNull() || state.Definition.IsUnknown() || !definitionsEqual(state.Definition.ValueString(), remoteDefinition) {
		state.Definition = types.StringValue(remoteDefinition)
	}

	state.ID = types.StringValue(resourceID(namespace))
	flattenVersion(version, &state)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *CostFormationDefinitionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan CostFormationDefinitionResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	namespace := namespaceValue(plan.Namespace)
	opts := client.CreateCostFormationDefinitionVersionOptions{
		Namespace: namespace,
	}

	if err := r.client.ValidateCostFormationDefinition(ctx, plan.Definition.ValueString(), opts); err != nil {
		resp.Diagnostics.AddError("Error validating CostFormation definition", err.Error())
		return
	}

	version, err := r.client.CreateCostFormationDefinitionVersion(ctx, plan.Definition.ValueString(), opts)
	if err != nil {
		resp.Diagnostics.AddError("Error publishing CostFormation definition", err.Error())
		return
	}

	plan.ID = types.StringValue(resourceID(namespace))
	flattenVersion(version, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *CostFormationDefinitionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state CostFormationDefinitionResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.AddWarning(
		"CostFormation definition versions are not deleted",
		"CloudZero CostFormation versions are append-only and cannot be deleted via the API. "+
			"This resource has been removed from Terraform state only; published versions remain in CloudZero.",
	)
}

func (r *CostFormationDefinitionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID == "" || req.ID == defaultResourceID {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), defaultResourceID)...)
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("namespace"), types.StringNull())...)
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("namespace"), req.ID)...)
}
