//  SPDX-FileCopyrightText: Copyright (c) CloudZero, Inc. or its affiliates. All Rights Reserved.
//  SPDX-License-Identifier: Apache-2.0

package view

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// slackNameFromState keeps the stored channel name while the channel ID at the same position is
// unchanged. Plain UseStateForUnknown would carry a stale name over to a different channel.
type slackNameFromState struct{}

func (slackNameFromState) Description(context.Context) string {
	return "Keeps the stored channel name while the channel ID is unchanged."
}

func (m slackNameFromState) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (slackNameFromState) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() || req.ConfigValue.IsUnknown() || req.StateValue.IsNull() {
		return
	}
	idPath := req.Path.ParentPath().AtName("id")
	var planID, stateID types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, idPath, &planID)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, idPath, &stateID)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !planID.IsUnknown() && planID.Equal(stateID) {
		resp.PlanValue = req.StateValue
	}
}

// knownObjectFromState and knownBoolFromState keep a stored value only when it is fully set. The
// framework's UseStateForUnknown would also plan a stored null, and the apply then fails as
// inconsistent once the API reports the real setting.
//
// Like slackNameFromState, they leave the plan unknown when the configured value is unknown: it
// comes from another resource and may differ from the stored one once known.
type knownObjectFromState struct{}

func (knownObjectFromState) Description(context.Context) string {
	return "Keeps the stored value when every setting in it is set."
}

func (m knownObjectFromState) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (knownObjectFromState) PlanModifyObject(_ context.Context, req planmodifier.ObjectRequest, resp *planmodifier.ObjectResponse) {
	if !req.PlanValue.IsUnknown() || req.ConfigValue.IsUnknown() || req.StateValue.IsNull() {
		return
	}
	for _, v := range req.StateValue.Attributes() {
		if v.IsNull() {
			return
		}
	}
	resp.PlanValue = req.StateValue
}

type knownBoolFromState struct{}

func (knownBoolFromState) Description(context.Context) string {
	return "Keeps the stored value when it is set."
}

func (m knownBoolFromState) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (knownBoolFromState) PlanModifyBool(_ context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	if req.PlanValue.IsUnknown() && !req.ConfigValue.IsUnknown() && !req.StateValue.IsNull() {
		resp.PlanValue = req.StateValue
	}
}
