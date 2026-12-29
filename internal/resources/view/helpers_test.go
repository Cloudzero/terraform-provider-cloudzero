//  SPDX-FileCopyrightText: Copyright (c) CloudZero, Inc. or its affiliates. All Rights Reserved.
//  SPDX-License-Identifier: Apache-2.0

package view

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"terraform-provider-cloudzero/internal/client"
)

func TestFlattenView_WithoutAnomalies(t *testing.T) {
	ctx := context.Background()
	apiView := &client.View{
		ID:                 "view-123",
		Name:               "Engineering",
		PrincipalDimension: "CZ:Account",
		Filter:             map[string][]string{"CZ:Account": {"123456789012"}},
		Connections: client.ViewConnections{
			Email: &client.ViewConnectionsEmail{
				Addresses:            []string{"team@example.com"},
				IncludeAllOrganizers: false,
			},
		},
		LastUpdated: "1700000000",
	}

	// Case 1: no anomalies block configured
	var model ViewResourceModel
	var diags diag.Diagnostics
	flattenView(ctx, apiView, &model, &diags)
	if diags.HasError() {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
	if model.Anomalies != nil {
		t.Fatalf("expected nil Anomalies, got %+v", model.Anomalies)
	}
	if model.ID.ValueString() != "view-123" || model.Name.ValueString() != "Engineering" {
		t.Fatalf("unexpected model fields: id=%q name=%q", model.ID.ValueString(), model.Name.ValueString())
	}

	// Case 2: deprecated anomalies block present in state/plan is preserved without drift
	legacy := &ViewAnomaliesModel{
		Enabled:        types.BoolValue(true),
		ThresholdType:  types.StringValue("Percent"),
		ThresholdValue: types.Int64Value(20),
	}
	modelWithLegacy := ViewResourceModel{Anomalies: legacy}
	flattenView(ctx, apiView, &modelWithLegacy, &diags)
	if diags.HasError() {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
	if modelWithLegacy.Anomalies != legacy || !modelWithLegacy.Anomalies.Enabled.ValueBool() {
		t.Fatalf("expected deprecated Anomalies block to be preserved, got %+v", modelWithLegacy.Anomalies)
	}
}

func TestViewRequests_OmitAnomaliesJSON(t *testing.T) {
	createReq := client.CreateViewRequest{
		Name:               "Engineering",
		PrincipalDimension: "CZ:Account",
		Filter:             map[string][]string{},
	}
	raw, err := json.Marshal(createReq)
	if err != nil {
		t.Fatalf("marshal CreateViewRequest: %v", err)
	}
	if strings.Contains(string(raw), "anomalies") {
		t.Fatalf("CreateViewRequest should not serialize anomalies: %s", string(raw))
	}

	name := "Engineering"
	updateReq := client.UpdateViewRequest{Name: &name}
	raw, err = json.Marshal(updateReq)
	if err != nil {
		t.Fatalf("marshal UpdateViewRequest: %v", err)
	}
	if strings.Contains(string(raw), "anomalies") {
		t.Fatalf("UpdateViewRequest should not serialize anomalies: %s", string(raw))
	}
}
