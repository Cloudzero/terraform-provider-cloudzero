//  SPDX-FileCopyrightText: Copyright (c) CloudZero, Inc. or its affiliates. All Rights Reserved.
//  SPDX-License-Identifier: Apache-2.0

package costformation_definition

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"terraform-provider-cloudzero/internal/client"
)

func getTestSchema(t *testing.T) schema.Schema {
	t.Helper()
	r := NewCostFormationDefinitionResource()
	var resp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("schema diagnostics: %v", resp.Diagnostics)
	}
	return resp.Schema
}

func TestSchema(t *testing.T) {
	s := getTestSchema(t)

	if !strings.Contains(s.Description, "removes it from Terraform state only") {
		t.Errorf("schema description should document delete behavior, got: %q", s.Description)
	}

	defAttr, ok := s.Attributes["definition"].(schema.StringAttribute)
	if !ok || !defAttr.IsRequired() {
		t.Fatalf("definition attribute must be a required string, got %#v", s.Attributes["definition"])
	}

	nsAttr, ok := s.Attributes["namespace"].(schema.StringAttribute)
	if !ok || !nsAttr.IsOptional() {
		t.Fatalf("namespace attribute must be an optional string, got %#v", s.Attributes["namespace"])
	}
	var modResp planmodifier.StringResponse
	for _, m := range nsAttr.PlanModifiers {
		m.PlanModifyString(context.Background(), planmodifier.StringRequest{
			Path:       path.Root("namespace"),
			StateValue: types.StringValue("a"),
			PlanValue:  types.StringValue("b"),
			State:      stateFromModel(t, s, CostFormationDefinitionResourceModel{Namespace: types.StringValue("a")}),
			Plan:       planFromModel(t, s, CostFormationDefinitionResourceModel{Namespace: types.StringValue("b")}),
		}, &modResp)
	}
	if !modResp.RequiresReplace {
		t.Error("changing namespace must require replacement")
	}

	for _, name := range []string{"id", "version", "last_updated", "last_updated_by"} {
		attr, ok := s.Attributes[name].(schema.StringAttribute)
		if !ok || !attr.IsComputed() || attr.IsOptional() || attr.IsRequired() {
			t.Errorf("%s must be computed-only string, got %#v", name, s.Attributes[name])
		}
	}
}

func TestValidateCostFormationDefinition(t *testing.T) {
	cases := []struct {
		name    string
		model   CostFormationDefinitionResourceModel
		wantErr string
	}{
		{
			name:  "valid YAML",
			model: CostFormationDefinitionResourceModel{Definition: types.StringValue("Dimensions:\n  Env:\n    Name: Env\n")},
		},
		{
			name:    "empty definition",
			model:   CostFormationDefinitionResourceModel{Definition: types.StringValue("")},
			wantErr: "Empty CostFormation definition",
		},
		{
			name:    "whitespace only",
			model:   CostFormationDefinitionResourceModel{Definition: types.StringValue("   \n\t\n")},
			wantErr: "Empty CostFormation definition",
		},
		{
			name:    "exceeds 10 MB",
			model:   CostFormationDefinitionResourceModel{Definition: types.StringValue(strings.Repeat("a", maxDefinitionBytes+1))},
			wantErr: "CostFormation definition too large",
		},
		{
			name:    "oversized multi-document input reports only the size error",
			model:   CostFormationDefinitionResourceModel{Definition: types.StringValue("a: 1\n---\n" + strings.Repeat("b", maxDefinitionBytes))},
			wantErr: "CostFormation definition too large",
		},
		{
			name:    "multiple YAML documents",
			model:   CostFormationDefinitionResourceModel{Definition: types.StringValue("a: 1\n---\nb: 2\n")},
			wantErr: "Multiple YAML documents",
		},
		{
			name:  "leading document marker is a single document",
			model: CostFormationDefinitionResourceModel{Definition: types.StringValue("---\na: 1\n")},
		},
		{
			name:  "unknown definition skipped",
			model: CostFormationDefinitionResourceModel{Definition: types.StringUnknown()},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			diags := validateCostFormationDefinition(tc.model)
			if tc.wantErr == "" {
				if diags.HasError() {
					t.Fatalf("unexpected errors: %v", diags)
				}
				return
			}
			if !diags.HasError() || !strings.Contains(diags.Errors()[0].Summary(), tc.wantErr) {
				t.Fatalf("want error containing %q, got %v", tc.wantErr, diags)
			}
		})
	}
}

func TestDefinitionsEqual(t *testing.T) {
	cases := []struct {
		name string
		a, b string
		want bool
	}{
		{"identical", "a: 1\n", "a: 1\n", true},
		{"trailing newlines", "a: 1", "a: 1\n\n", true},
		{"trailing spaces on lines", "a: 1  \nb: 2\t\n", "a: 1\nb: 2\n", true},
		{"crlf vs lf", "a: 1\r\nb: 2\r\n", "a: 1\nb: 2\n", true},
		{"comments ignored", "a: 1 # note\n", "a: 1\n", true},
		{"content change", "a: 1\n", "a: 2\n", false},
		{"block scalar trailing space is significant", "Contains:\n  - |-\n    prod  \n", "Contains:\n  - |-\n    prod\n", false},
		{"quoted scalar space is significant", "a: \"prod \"\n", "a: \"prod\"\n", false},
		{"change in a later document is detected", "a: 1\n---\nb: 2\n", "a: 1\n---\nb: 3\n", false},
		{"identical multi-document", "a: 1\n---\nb: 2\n", "a: 1\n---\nb: 2\n", true},
		{"extra document is detected", "a: 1\n", "a: 1\n---\nb: 2\n", false},
		{"unparseable falls back to text", "a: [\n", "a: [\n", true},
		{"unparseable differing text", "a: [\n", "a: [ \n", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := definitionsEqual(tc.a, tc.b); got != tc.want {
				t.Errorf("definitionsEqual(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
			}
		})
	}
}

func stateFromModel(t *testing.T, s schema.Schema, m CostFormationDefinitionResourceModel) tfsdk.State {
	t.Helper()
	st := tfsdk.State{Schema: s}
	if diags := st.Set(context.Background(), m); diags.HasError() {
		t.Fatalf("setting state: %v", diags)
	}
	return st
}

func planFromModel(t *testing.T, s schema.Schema, m CostFormationDefinitionResourceModel) tfsdk.Plan {
	t.Helper()
	pl := tfsdk.Plan{Schema: s}
	if diags := pl.Set(context.Background(), m); diags.HasError() {
		t.Fatalf("setting plan: %v", diags)
	}
	return pl
}

// downloadHost is the DNS name used for signed-URL downloads in tests. It is valid for the
// httptest TLS certificate, and dialTo routes it to the test server.
const downloadHost = "https://example.com"

func dialTo(srv *httptest.Server) http.RoundTripper {
	tr := srv.Client().Transport.(*http.Transport).Clone()
	addr := srv.Listener.Addr().String()
	dialer := &net.Dialer{}
	tr.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if address == "example.com:443" {
			address = addr
		}
		return dialer.DialContext(ctx, network, address)
	}
	return tr
}

func newResourceWithTLSURI(apiURL string, uriSrv *httptest.Server) *CostFormationDefinitionResource {
	var opts []client.Option
	if uriSrv != nil {
		opts = append(opts, client.WithHTTPTransport(dialTo(uriSrv)))
	}
	return &CostFormationDefinitionResource{client: client.New(apiURL, "secret-api-key", "secret-test-key", "test", opts...)}
}

func TestCreate_ValidatesThenPublishes(t *testing.T) {
	const yamlBody = "Dimensions:\n  Environment:\n    Name: Environment\n"
	var calls []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		body, _ := io.ReadAll(r.Body)
		if string(body) != yamlBody {
			t.Errorf("body = %q, want %q", string(body), yamlBody)
		}
		if ct := r.Header.Get("Content-Type"); ct != "text/plain" {
			t.Errorf("Content-Type = %q, want text/plain", ct)
		}
		calls = append(calls, r.URL.RawQuery)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("validate_only") == "true" {
			w.WriteHeader(http.StatusOK)
			return
		}
		_, _ = w.Write([]byte(`{"version":{"version":"5","last_updated":"1710950400","last_updated_by":"api-key","uri":"https://example.s3.amazonaws.com/v5.cfdl"}}`))
	}))
	t.Cleanup(srv.Close)

	s := getTestSchema(t)
	r := &CostFormationDefinitionResource{client: client.New(srv.URL, "key", "", "test")}

	plan := planFromModel(t, s, CostFormationDefinitionResourceModel{
		Definition: types.StringValue(yamlBody),
		Namespace:  types.StringValue("team-a"),
	})
	resp := resource.CreateResponse{State: tfsdk.State{Schema: s}}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected errors: %v", resp.Diagnostics)
	}

	if len(calls) != 2 || calls[0] != "namespace=team-a&validate_only=true" || calls[1] != "namespace=team-a" {
		t.Fatalf("calls = %v, want validate_only then publish", calls)
	}

	var got CostFormationDefinitionResourceModel
	resp.State.Get(context.Background(), &got)
	if got.ID.ValueString() != "team-a" || got.Version.ValueString() != "5" ||
		got.LastUpdated.ValueString() != "1710950400" || got.LastUpdatedBy.ValueString() != "api-key" {
		t.Errorf("unexpected state: %+v", got)
	}
}

func TestCreate_StopsOnValidationDSLError(t *testing.T) {
	publishCalled := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.URL.Query().Get("validate_only") != "true" {
			publishCalled = true
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"errors":[{"error":"Unknown rule type","value":"Bad","path":["Dimensions","Env","Rules","0","Type"]}]}`))
	}))
	t.Cleanup(srv.Close)

	s := getTestSchema(t)
	r := &CostFormationDefinitionResource{client: client.New(srv.URL, "key", "", "test")}

	plan := planFromModel(t, s, CostFormationDefinitionResourceModel{
		Definition: types.StringValue("Dimensions: {}"),
		Namespace:  types.StringNull(),
	})
	resp := resource.CreateResponse{State: tfsdk.State{Schema: s}}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, &resp)

	if publishCalled {
		t.Fatal("publish should not be called when validate_only fails")
	}
	if !resp.Diagnostics.HasError() {
		t.Fatal("expected diagnostics error")
	}
	detail := resp.Diagnostics.Errors()[0].Detail()
	if !strings.Contains(detail, `[Dimensions.Env.Rules.0.Type] Unknown rule type (value: "Bad")`) {
		t.Errorf("error detail = %q, want formatted DSL error", detail)
	}
}

func TestRead_PopulatesDefinitionFromURI_WithoutAuthHeader(t *testing.T) {
	const remoteYAML = "Dimensions:\n  Environment:\n    Name: Environment\n"
	var uriAuthHeader, uriTestKeyHeader string

	uriSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uriAuthHeader = r.Header.Get("Authorization")
		uriTestKeyHeader = r.Header.Get("cloudzero-test-key")
		_, _ = w.Write([]byte(remoteYAML))
	}))
	t.Cleanup(uriSrv.Close)

	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/costformation/definition/versions/latest" || r.URL.Query().Get("namespace") != "platform" {
			t.Errorf("unexpected API request: %s", r.URL.RequestURI())
		}
		if r.Header.Get("Authorization") != "secret-api-key" {
			t.Errorf("API request missing Authorization header")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"version":{"version":"5","last_updated":"1710950400","last_updated_by":"api-key","uri":"%s/v5.cfdl?X-Amz-Signature=sig"}}`, downloadHost)
	}))
	t.Cleanup(apiSrv.Close)

	s := getTestSchema(t)
	r := newResourceWithTLSURI(apiSrv.URL, uriSrv)

	state := stateFromModel(t, s, CostFormationDefinitionResourceModel{
		ID:        types.StringValue("platform"),
		Namespace: types.StringValue("platform"),
	})
	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected errors: %v", resp.Diagnostics)
	}

	if uriAuthHeader != "" {
		t.Errorf("URI request must not carry Authorization header, got %q", uriAuthHeader)
	}
	if uriTestKeyHeader != "" {
		t.Errorf("URI request must not carry cloudzero-test-key header, got %q", uriTestKeyHeader)
	}

	var got CostFormationDefinitionResourceModel
	resp.State.Get(context.Background(), &got)
	if got.Definition.ValueString() != remoteYAML {
		t.Errorf("definition = %q, want %q", got.Definition.ValueString(), remoteYAML)
	}
	if got.Version.ValueString() != "5" || got.LastUpdated.ValueString() != "1710950400" || got.LastUpdatedBy.ValueString() != "api-key" {
		t.Errorf("unexpected state metadata: %+v", got)
	}
}

func TestRead_DetectsDriftWhenRemoteContentDiffers(t *testing.T) {
	const stateYAML = "Dimensions:\n  Environment:\n    Name: Environment\n"
	const remoteYAML = "Dimensions:\n  Environment:\n    Name: EditedOutsideTerraform\n"

	uriSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(remoteYAML))
	}))
	t.Cleanup(uriSrv.Close)

	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/costformation/definition/versions/latest" {
			t.Errorf("unexpected path: %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"version":{"version":"7","last_updated":"1710999999","last_updated_by":"ui-user","uri":"%s/v7.cfdl"}}`, downloadHost)
	}))
	t.Cleanup(apiSrv.Close)

	s := getTestSchema(t)
	r := newResourceWithTLSURI(apiSrv.URL, uriSrv)

	state := stateFromModel(t, s, CostFormationDefinitionResourceModel{
		ID:            types.StringValue(defaultResourceID),
		Definition:    types.StringValue(stateYAML),
		Namespace:     types.StringNull(),
		Version:       types.StringValue("5"),
		LastUpdated:   types.StringValue("1710950400"),
		LastUpdatedBy: types.StringValue("api-key"),
	})
	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected errors: %v", resp.Diagnostics)
	}

	var got CostFormationDefinitionResourceModel
	resp.State.Get(context.Background(), &got)
	if got.Version.ValueString() != "7" || got.LastUpdatedBy.ValueString() != "ui-user" {
		t.Errorf("expected version drift to 7, got %+v", got)
	}
	if got.Definition.ValueString() != remoteYAML {
		t.Errorf("definition = %q, want remote drifted YAML %q", got.Definition.ValueString(), remoteYAML)
	}
}

func TestRead_TrailingWhitespaceDifferenceProducesNoDrift(t *testing.T) {
	const stateYAML = "Dimensions:\n  Environment:\n    Name: Environment\n"
	const remoteYAML = "Dimensions:  \r\n  Environment:\t\r\n    Name: Environment  \r\n\n\n"

	uriSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(remoteYAML))
	}))
	t.Cleanup(uriSrv.Close)

	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"version":{"version":"5","last_updated":"1710950400","last_updated_by":"api-key","uri":"%s/v5.cfdl"}}`, downloadHost)
	}))
	t.Cleanup(apiSrv.Close)

	s := getTestSchema(t)
	r := newResourceWithTLSURI(apiSrv.URL, uriSrv)

	state := stateFromModel(t, s, CostFormationDefinitionResourceModel{
		ID:            types.StringValue(defaultResourceID),
		Definition:    types.StringValue(stateYAML),
		Namespace:     types.StringNull(),
		Version:       types.StringValue("5"),
		LastUpdated:   types.StringValue("1710950400"),
		LastUpdatedBy: types.StringValue("api-key"),
	})
	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected errors: %v", resp.Diagnostics)
	}

	var got CostFormationDefinitionResourceModel
	resp.State.Get(context.Background(), &got)
	if got.Definition.ValueString() != stateYAML {
		t.Errorf("expected state definition to be kept as %q, got %q", stateYAML, got.Definition.ValueString())
	}
}

func TestRead_EmptyVersionsRemovesResource(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v2/costformation/definition/versions/latest" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"versions":[]}`))
	}))
	t.Cleanup(srv.Close)

	s := getTestSchema(t)
	r := &CostFormationDefinitionResource{client: client.New(srv.URL, "key", "", "test")}

	state := stateFromModel(t, s, CostFormationDefinitionResourceModel{
		ID:         types.StringValue("team-a"),
		Definition: types.StringValue("Dimensions: {}"),
		Namespace:  types.StringValue("team-a"),
		Version:    types.StringValue("1"),
	})
	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected errors: %v", resp.Diagnostics)
	}
	if !resp.State.Raw.IsNull() {
		t.Fatal("expected resource to be removed from state when no versions exist")
	}
}

func TestRead_URIDownloadFailureAndValidation(t *testing.T) {
	t.Run("URI download HTTP error returns status code without leaking URL", func(t *testing.T) {
		uriSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusForbidden)
		}))
		t.Cleanup(uriSrv.Close)

		apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"version":{"version":"5","uri":"%s/v5.cfdl?X-Amz-Signature=super-secret"}}`, downloadHost)
		}))
		t.Cleanup(apiSrv.Close)

		s := getTestSchema(t)
		r := newResourceWithTLSURI(apiSrv.URL, uriSrv)

		state := stateFromModel(t, s, CostFormationDefinitionResourceModel{
			ID:         types.StringValue(defaultResourceID),
			Definition: types.StringValue("Dimensions: {}"),
			Namespace:  types.StringNull(),
		})
		resp := resource.ReadResponse{State: state}
		r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)
		if !resp.Diagnostics.HasError() {
			t.Fatal("expected diagnostics error")
		}
		detail := resp.Diagnostics.Errors()[0].Detail()
		if !strings.Contains(detail, "403") {
			t.Errorf("expected HTTP 403 in error detail, got %q", detail)
		}
		if strings.Contains(detail, "super-secret") || strings.Contains(detail, downloadHost) {
			t.Errorf("error detail must not leak URL or signature: %q", detail)
		}
	})

	t.Run("non-https URI is rejected", func(t *testing.T) {
		apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"version":{"version":"5","uri":"http://example.s3.amazonaws.com/v5.cfdl?sig=super-secret"}}`))
		}))
		t.Cleanup(apiSrv.Close)

		s := getTestSchema(t)
		r := &CostFormationDefinitionResource{client: client.New(apiSrv.URL, "key", "", "test")}

		state := stateFromModel(t, s, CostFormationDefinitionResourceModel{
			ID:         types.StringValue(defaultResourceID),
			Definition: types.StringValue("Dimensions: {}"),
			Namespace:  types.StringNull(),
		})
		resp := resource.ReadResponse{State: state}
		r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)
		if !resp.Diagnostics.HasError() {
			t.Fatal("expected diagnostics error for non-https URI")
		}
		detail := resp.Diagnostics.Errors()[0].Detail()
		if !strings.Contains(detail, "https") {
			t.Errorf("expected https error detail, got %q", detail)
		}
		if strings.Contains(detail, "super-secret") {
			t.Errorf("error detail leaked signature: %q", detail)
		}
	})

	t.Run("oversized URI body is rejected", func(t *testing.T) {
		uriSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(strings.Repeat("a", maxDefinitionBytes+1)))
		}))
		t.Cleanup(uriSrv.Close)

		apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"version":{"version":"5","uri":"%s/v5.cfdl"}}`, downloadHost)
		}))
		t.Cleanup(apiSrv.Close)

		s := getTestSchema(t)
		r := newResourceWithTLSURI(apiSrv.URL, uriSrv)

		state := stateFromModel(t, s, CostFormationDefinitionResourceModel{
			ID:         types.StringValue(defaultResourceID),
			Definition: types.StringValue("Dimensions: {}"),
			Namespace:  types.StringNull(),
		})
		resp := resource.ReadResponse{State: state}
		r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)
		if !resp.Diagnostics.HasError() {
			t.Fatal("expected diagnostics error for oversized body")
		}
		detail := resp.Diagnostics.Errors()[0].Detail()
		if !strings.Contains(detail, "10 MB") {
			t.Errorf("expected 10 MB limit error detail, got %q", detail)
		}
	})
}

func TestUpdate_ValidatesThenPublishesNewVersion(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.URL.RawQuery)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("validate_only") == "true" {
			w.WriteHeader(http.StatusOK)
			return
		}
		_, _ = w.Write([]byte(`{"version":{"version":"6","last_updated":"1710960000","last_updated_by":"api-key"}}`))
	}))
	t.Cleanup(srv.Close)

	s := getTestSchema(t)
	r := &CostFormationDefinitionResource{client: client.New(srv.URL, "key", "", "test")}

	plan := planFromModel(t, s, CostFormationDefinitionResourceModel{
		ID:         types.StringValue(defaultResourceID),
		Definition: types.StringValue("Dimensions:\n  Team:\n    Name: Team\n"),
		Namespace:  types.StringNull(),
	})
	resp := resource.UpdateResponse{State: tfsdk.State{Schema: s}}
	r.Update(context.Background(), resource.UpdateRequest{Plan: plan}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected errors: %v", resp.Diagnostics)
	}
	if len(calls) != 2 || calls[0] != "validate_only=true" || calls[1] != "" {
		t.Fatalf("calls = %v, want validate_only then publish", calls)
	}

	var got CostFormationDefinitionResourceModel
	resp.State.Get(context.Background(), &got)
	if got.ID.ValueString() != defaultResourceID || got.Version.ValueString() != "6" {
		t.Errorf("unexpected state: %+v", got)
	}
}

func TestDelete_WarnsAndMakesNoAPICalls(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)

	s := getTestSchema(t)
	r := &CostFormationDefinitionResource{client: client.New(srv.URL, "key", "", "test")}

	state := stateFromModel(t, s, CostFormationDefinitionResourceModel{
		ID:         types.StringValue(defaultResourceID),
		Definition: types.StringValue("Dimensions: {}"),
		Namespace:  types.StringNull(),
		Version:    types.StringValue("5"),
	})
	resp := resource.DeleteResponse{State: state}
	r.Delete(context.Background(), resource.DeleteRequest{State: state}, &resp)

	if called {
		t.Fatal("Delete must not call the CloudZero API")
	}
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected errors: %v", resp.Diagnostics)
	}
	if resp.Diagnostics.WarningsCount() == 0 {
		t.Fatal("expected a warning explaining that versions are not deleted")
	}
}

func TestImportState_ThenReadPopulatesDefinition(t *testing.T) {
	const importedYAML = "Dimensions:\n  Environment:\n    Name: Environment\n"

	uriSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(importedYAML))
	}))
	t.Cleanup(uriSrv.Close)

	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"version":{"version":"12","last_updated":"1711000000","last_updated_by":"ui-user","uri":"%s/v12.cfdl"}}`, downloadHost)
	}))
	t.Cleanup(apiSrv.Close)

	s := getTestSchema(t)
	r := newResourceWithTLSURI(apiSrv.URL, uriSrv)

	cases := []struct {
		name          string
		importID      string
		wantID        string
		wantNamespace types.String
	}{
		{"default definition (empty string)", "", defaultResourceID, types.StringNull()},
		{"default definition (default keyword)", "default", defaultResourceID, types.StringNull()},
		{"named namespace", "platform", "platform", types.StringValue("platform")},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			importResp := resource.ImportStateResponse{
				State: tfsdk.State{
					Schema: s,
					Raw:    tftypes.NewValue(s.Type().TerraformType(context.Background()), nil),
				},
			}
			r.ImportState(context.Background(), resource.ImportStateRequest{ID: tc.importID}, &importResp)
			if importResp.Diagnostics.HasError() {
				t.Fatalf("import errors: %v", importResp.Diagnostics)
			}

			readResp := resource.ReadResponse{State: importResp.State}
			r.Read(context.Background(), resource.ReadRequest{State: importResp.State}, &readResp)
			if readResp.Diagnostics.HasError() {
				t.Fatalf("read after import errors: %v", readResp.Diagnostics)
			}

			var got CostFormationDefinitionResourceModel
			readResp.State.Get(context.Background(), &got)
			if got.ID.ValueString() != tc.wantID || !got.Namespace.Equal(tc.wantNamespace) {
				t.Errorf("got id=%q namespace=%v, want id=%q namespace=%v", got.ID.ValueString(), got.Namespace, tc.wantID, tc.wantNamespace)
			}
			if got.Definition.ValueString() != importedYAML {
				t.Errorf("imported definition = %q, want %q", got.Definition.ValueString(), importedYAML)
			}
			if got.Version.ValueString() != "12" || got.LastUpdated.ValueString() != "1711000000" || got.LastUpdatedBy.ValueString() != "ui-user" {
				t.Errorf("unexpected imported metadata: %+v", got)
			}
		})
	}
}

func TestCreate_RefusesToOverwriteExistingDefinition(t *testing.T) {
	for name, namespace := range map[string]types.String{
		"default definition": types.StringNull(),
		"named namespace":    types.StringValue("team-a"),
	} {
		t.Run(name, func(t *testing.T) {
			published := false
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost {
					published = true
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"version":{"version":"9","uri":"https://example.com/v9.cfdl"}}`))
			}))
			t.Cleanup(srv.Close)

			s := getTestSchema(t)
			r := &CostFormationDefinitionResource{client: client.New(srv.URL, "key", "", "test")}
			plan := planFromModel(t, s, CostFormationDefinitionResourceModel{
				Definition: types.StringValue("Dimensions: {}"),
				Namespace:  namespace,
			})
			resp := resource.CreateResponse{State: tfsdk.State{Schema: s}}
			r.Create(context.Background(), resource.CreateRequest{Plan: plan}, &resp)

			if !resp.Diagnostics.HasError() || !strings.Contains(resp.Diagnostics.Errors()[0].Detail(), "terraform import") {
				t.Fatalf("expected an error pointing to terraform import, got %v", resp.Diagnostics)
			}
			if published {
				t.Fatal("create must not publish over an existing definition")
			}
		})
	}
}

func TestValidateConfig_RejectsReservedNamespace(t *testing.T) {
	s := getTestSchema(t)
	r := &CostFormationDefinitionResource{}
	cfg := planFromModel(t, s, CostFormationDefinitionResourceModel{
		Definition: types.StringValue("a: 1"),
		Namespace:  types.StringValue("default"),
	})
	resp := resource.ValidateConfigResponse{}
	r.ValidateConfig(context.Background(), resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: s, Raw: cfg.Raw}}, &resp)
	if !resp.Diagnostics.HasError() || !strings.Contains(resp.Diagnostics.Errors()[0].Summary(), "Reserved") {
		t.Fatalf("expected reserved namespace error, got %v", resp.Diagnostics)
	}
}
