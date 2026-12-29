//  SPDX-FileCopyrightText: Copyright (c) CloudZero, Inc. or its affiliates. All Rights Reserved.
//  SPDX-License-Identifier: Apache-2.0

package view_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"terraform-provider-cloudzero/internal/provider"
	"terraform-provider-cloudzero/internal/resources/view"
)

const legacyViewType = "cloudzero_view"

func TestLegacyAnomaliesProviderLifecycle(t *testing.T) {
	ctx := context.Background()

	var mu sync.Mutex
	var stored map[string]interface{}
	writes := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch req.Method + " " + req.URL.Path {
		case "POST /v2/views", "PATCH /v2/views/view-123":
			data, err := io.ReadAll(req.Body)
			if err != nil {
				t.Errorf("read request: %v", err)
				http.Error(w, "read request", http.StatusBadRequest)
				return
			}
			var body map[string]interface{}
			if err := json.Unmarshal(data, &body); err != nil {
				t.Errorf("decode request: %v", err)
				http.Error(w, "decode request", http.StatusBadRequest)
				return
			}
			if _, ok := body["anomalies"]; ok {
				t.Errorf("%s sent deprecated anomalies field: %s", req.Method, data)
			}
			writes[req.Method]++
			stored = body
			stored["id"] = "view-123"
			stored["last_updated"] = "1700000000"
			_ = json.NewEncoder(w).Encode(stored)
		case "GET /v2/views/view-123":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"view": stored})
		default:
			t.Errorf("unexpected request: %s %s", req.Method, req.URL.Path)
			http.Error(w, "unexpected request", http.StatusNotFound)
		}
	}))
	defer srv.Close()

	server, err := providerserver.NewProtocol6WithError(provider.New("test")())()
	if err != nil {
		t.Fatal(err)
	}

	check := func(err error, diags []*tfprotov6.Diagnostic) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range diags {
			if d.Severity == tfprotov6.DiagnosticSeverityError {
				t.Fatalf("provider error: %s: %s", d.Summary, d.Detail)
			}
		}
	}

	schemas, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	check(err, schemas.Diagnostics)
	deprecated := false
	for _, b := range schemas.ResourceSchemas[legacyViewType].Block.BlockTypes {
		if b.TypeName == "anomalies" && b.Block.Deprecated {
			deprecated = true
		}
	}
	if !deprecated {
		t.Fatal("anomalies block should remain in the schema and be marked deprecated")
	}

	str := func(s string) tftypes.Value { return tftypes.NewValue(tftypes.String, s) }
	null := func(typ tftypes.Type) tftypes.Value { return tftypes.NewValue(typ, nil) }

	providerType := tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"api_key": tftypes.String, "host": tftypes.String, "test_key": tftypes.String,
	}}
	providerConfig, err := tfprotov6.NewDynamicValue(providerType, tftypes.NewValue(providerType, map[string]tftypes.Value{
		"api_key": str("local-test-key"), "host": str(srv.URL), "test_key": str("local-test"),
	}))
	if err != nil {
		t.Fatal(err)
	}
	configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: &providerConfig, TerraformVersion: "1.9.0"})
	check(err, configured.Diagnostics)

	var sr resource.SchemaResponse
	view.NewViewResource().Schema(ctx, resource.SchemaRequest{}, &sr)
	typ := sr.Schema.Type().TerraformType(ctx)

	encode := func(v tftypes.Value) *tfprotov6.DynamicValue {
		t.Helper()
		d, err := tfprotov6.NewDynamicValue(typ, v)
		if err != nil {
			t.Fatal(err)
		}
		return &d
	}
	decode := func(d *tfprotov6.DynamicValue) tftypes.Value {
		t.Helper()
		if d == nil {
			t.Fatal("missing provider value")
		}
		v, err := d.Unmarshal(typ)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	attrs := func(v tftypes.Value) map[string]tftypes.Value {
		t.Helper()
		var m map[string]tftypes.Value
		if err := v.As(&m); err != nil {
			t.Fatal(err)
		}
		return m
	}

	objectType := typ.(tftypes.Object).AttributeTypes
	anomaliesType := objectType["anomalies"].(tftypes.Object)

	config := func(name string, legacy bool) tftypes.Value {
		m := map[string]tftypes.Value{}
		for k, v := range objectType {
			m[k] = null(v)
		}
		m["name"] = str(name)
		m["principal_dimension"] = str("CZ:Account")
		m["filter"] = tftypes.NewValue(objectType["filter"], map[string]tftypes.Value{})
		m["connections"] = tftypes.NewValue(objectType["connections"], map[string]tftypes.Value{
			"email": null(objectType["connections"].(tftypes.Object).AttributeTypes["email"]),
			"slack": null(objectType["connections"].(tftypes.Object).AttributeTypes["slack"]),
		})
		if legacy {
			a := anomaliesType.AttributeTypes
			m["anomalies"] = tftypes.NewValue(anomaliesType, map[string]tftypes.Value{
				"enabled":         tftypes.NewValue(a["enabled"], true),
				"threshold_type":  str("Percent"),
				"threshold_value": tftypes.NewValue(a["threshold_value"], 20),
				"min_cost_impact": null(a["min_cost_impact"]),
			})
		}
		return tftypes.NewValue(typ, m)
	}

	plan := func(prior *tfprotov6.DynamicValue, cfg tftypes.Value) *tfprotov6.DynamicValue {
		t.Helper()
		proposed := map[string]tftypes.Value{}
		for k, v := range attrs(cfg) {
			proposed[k] = v
		}
		for _, k := range []string{"id", "last_updated"} {
			proposed[k] = null(tftypes.String)
			if !decode(prior).IsNull() {
				proposed[k] = attrs(decode(prior))[k]
			}
		}
		res, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
			TypeName:         legacyViewType,
			PriorState:       prior,
			ProposedNewState: encode(tftypes.NewValue(typ, proposed)),
			Config:           encode(cfg),
		})
		check(err, res.Diagnostics)
		return res.PlannedState
	}

	refresh := func(state *tfprotov6.DynamicValue) *tfprotov6.DynamicValue {
		t.Helper()
		res, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: legacyViewType, CurrentState: state})
		check(err, res.Diagnostics)
		return res.NewState
	}

	state := encode(null(typ))
	steps := []struct {
		label  string
		name   string
		legacy bool
	}{
		{"create with deprecated block", "Engineering", true},
		{"update name with deprecated block", "Engineering renamed", true},
		{"remove deprecated block", "Engineering renamed", false},
	}
	for _, step := range steps {
		cfg := config(step.name, step.legacy)
		validated, err := server.ValidateResourceConfig(ctx, &tfprotov6.ValidateResourceConfigRequest{TypeName: legacyViewType, Config: encode(cfg)})
		check(err, validated.Diagnostics)

		planned := plan(state, cfg)
		applied, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{
			TypeName: legacyViewType, PriorState: state, PlannedState: planned, Config: encode(cfg),
		})
		check(err, applied.Diagnostics)
		state = refresh(applied.NewState)

		got := attrs(decode(state))
		if !got["name"].Equal(str(step.name)) {
			t.Fatalf("%s: unexpected name %v", step.label, got["name"])
		}
		if !got["anomalies"].Equal(attrs(cfg)["anomalies"]) {
			t.Fatalf("%s: unexpected anomalies %v, want %v", step.label, got["anomalies"], attrs(cfg)["anomalies"])
		}
		next := plan(state, cfg)
		if !decode(next).Equal(decode(state)) {
			t.Fatalf("%s: expected empty plan, planned %v, state %v", step.label, decode(next), decode(state))
		}
	}

	mu.Lock()
	defer mu.Unlock()
	if writes["POST"] != 1 || writes["PATCH"] != 2 {
		t.Fatalf("unexpected writes: %v", writes)
	}
}
