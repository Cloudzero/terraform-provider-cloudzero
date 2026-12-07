//  SPDX-FileCopyrightText: Copyright (c) CloudZero, Inc. or its affiliates. All Rights Reserved.
//  SPDX-License-Identifier: Apache-2.0

package view

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"terraform-provider-cloudzero/internal/client"
)

func stringList(values ...string) types.List {
	elems := make([]attr.Value, len(values))
	for i, v := range values {
		elems[i] = types.StringValue(v)
	}
	return types.ListValueMust(types.StringType, elems)
}

func notifications(weekly, monthly types.Bool) types.Object {
	return types.ObjectValueMust(notificationsAttrTypes, map[string]attr.Value{"weekly": weekly, "monthly": monthly})
}

func minimalModel() ViewResourceModel {
	return ViewResourceModel{viewAttributes: viewAttributes{
		ID:                          types.StringNull(),
		Name:                        types.StringValue("Engineering"),
		Description:                 types.StringNull(),
		PrincipalDimension:          types.StringValue("CZ:Account"),
		SecondaryDimension:          types.StringNull(),
		AdditionalGroupByDimensions: types.ListNull(types.StringType),
		Filter:                      types.MapValueMust(types.ListType{ElemType: types.StringType}, map[string]attr.Value{}),
		Dimensions:                  types.ListNull(types.StringType),
		ExcludedDimensions:          types.ListNull(types.StringType),
		CostTypes:                   types.ListNull(types.StringType),
		PrimaryCostType:             types.StringNull(),
		Granularity:                 types.StringNull(),
		ChartType:                   types.StringNull(),
		SeriesCount:                 types.Int64Null(),
		Notifications:               types.ObjectUnknown(notificationsAttrTypes),
		LastUpdated:                 types.StringNull(),
	}}
}

func populatedModel() ViewResourceModel {
	m := minimalModel()
	m.Description = types.StringValue("Team spend")
	m.SecondaryDimension = types.StringValue("CZ:Service")
	m.AdditionalGroupByDimensions = stringList("CZ:Region")
	m.ExcludedDimensions = stringList("CZ:Account")
	m.CostTypes = stringList("real_cost", "billed_cost")
	m.PrimaryCostType = types.StringValue("real_cost")
	m.Granularity = types.StringValue("daily")
	m.ChartType = types.StringValue("bar")
	m.SeriesCount = types.Int64Value(10)
	m.TimeRange = &ViewTimeRangeModel{Unit: types.StringValue("days"), Value: types.Int64Value(30)}
	m.Notifications = notifications(types.BoolValue(false), types.BoolUnknown())
	m.Connections = &ViewConnectionsModel{
		Email: &ViewConnectionsEmailModel{Addresses: stringList("team@example.com"), IncludeAllOrganizers: types.BoolValue(true)},
		Slack: []ViewConnectionsSlackModel{
			{ID: types.StringValue("C0123456789"), Name: types.StringUnknown()},
			{ID: types.StringValue("C9876543210"), Name: types.StringValue("finops")},
		},
	}
	return m
}

const populatedBody = `{"name":"Engineering","description":"Team spend","principal_dimension":"CZ:Account","secondary_dimension":"CZ:Service",` +
	`"additional_group_by_dimensions":["CZ:Region"],"filter":{},%s"excluded_dimensions":["CZ:Account"],` +
	`"cost_types":["real_cost","billed_cost"],"primary_cost_type":"real_cost","granularity":"daily",` +
	`"time_range":{"unit":"days","value":30},"chart_type":"bar","series_count":10,` +
	`"connections":{"email":{"addresses":["team@example.com"],"include_all_organizers":true},` +
	`"slack":[{"id":"C0123456789"},{"id":"C9876543210","name":"finops"}]},"notifications":{"weekly":false}}`

func toMap(t *testing.T, v any) map[string]any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// An update must send null for each unset optional setting except notifications, or a value removed
// from the configuration (or added in the CloudZero app) would survive the apply.
func TestBuildUpdateRequest_SendsNullForUnsetSettings(t *testing.T) {
	var diags diag.Diagnostics
	body := toMap(t, buildUpdateRequest(context.Background(), minimalModel(), &diags))
	if diags.HasError() {
		t.Fatal(diags)
	}

	for _, key := range []string{
		"description", "secondary_dimension", "additional_group_by_dimensions", "dimensions", "excluded_dimensions",
		"cost_types", "primary_cost_type", "granularity", "time_range", "chart_type", "series_count",
	} {
		v, present := body[key]
		if !present || v != nil {
			t.Errorf("%s: want explicit null, got present=%v value=%v", key, present, v)
		}
	}
	if f, ok := body["filter"].(map[string]any); !ok || len(f) != 0 {
		t.Errorf("filter: want {}, got %v", body["filter"])
	}
	if body["name"] != "Engineering" || body["principal_dimension"] != "CZ:Account" {
		t.Errorf("name and principal_dimension must be sent, got %v", body)
	}
	if c, ok := body["connections"].(map[string]any); !ok || len(c) != 0 {
		t.Errorf("connections: want {} so the view's recipients are cleared, got %v", body["connections"])
	}
	if _, present := body["notifications"]; present {
		t.Errorf("notifications: must be omitted when the plan sets none, got %v", body["notifications"])
	}
	if _, present := body["anomalies"]; present {
		t.Error("anomalies must never be sent")
	}
}

func TestBuildCreateRequest_OmitsUnsetSettings(t *testing.T) {
	var diags diag.Diagnostics
	body := toMap(t, buildCreateRequest(context.Background(), minimalModel(), &diags))
	for _, key := range []string{"name", "principal_dimension", "filter", "connections"} {
		if _, ok := body[key]; !ok {
			t.Errorf("%s missing from %v", key, body)
		}
	}
	if len(body) != 4 {
		t.Errorf("unset settings must be omitted, got %v", body)
	}
}

func TestBuildRequests_SendSetSettings(t *testing.T) {
	var diags diag.Diagnostics
	create, err := json.Marshal(buildCreateRequest(context.Background(), populatedModel(), &diags))
	if err != nil || diags.HasError() {
		t.Fatal(err, diags)
	}
	if want := fmt.Sprintf(populatedBody, ""); string(create) != want {
		t.Errorf("create body\n got: %s\nwant: %s", create, want)
	}

	update, err := json.Marshal(buildUpdateRequest(context.Background(), populatedModel(), &diags))
	if err != nil || diags.HasError() {
		t.Fatal(err, diags)
	}
	if want := fmt.Sprintf(populatedBody, `"dimensions":null,`); string(update) != want {
		t.Errorf("update body\n got: %s\nwant: %s", update, want)
	}
}

func decodeView(t *testing.T, body string) *client.View {
	t.Helper()
	var v client.View
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		t.Fatal(err)
	}
	return &v
}

func TestFlattenView_Populated(t *testing.T) {
	v := decodeView(t, `{
		"id": "v1", "name": "Engineering", "description": "Team spend", "principal_dimension": "CZ:Account",
		"secondary_dimension": "CZ:Service", "additional_group_by_dimensions": ["CZ:Region"],
		"filter": {"!CZ:Service": ["AmazonS3"]}, "dimensions": ["CZ:Account"], "excluded_dimensions": ["CZ:Region"],
		"cost_types": ["real_cost"], "primary_cost_type": "real_cost", "granularity": "daily",
		"time_range": {"start": "2026-01-01T00:00:00Z", "end": "2026-02-01T00:00:00Z"}, "chart_type": "line", "series_count": 5,
		"connections": {"email": {"addresses": ["team@example.com"], "include_all_organizers": true},
			"slack": [{"id": "C0123456789", "name": "finops"}, {"id": "C9876543210"}]},
		"notifications": {"weekly": false, "monthly": true},
		"anomalies": {"threshold_type": "Automatic", "enabled": false}, "visibility": "shared", "last_updated": "1700000000"
	}`)

	m := minimalModel()
	var diags diag.Diagnostics
	flattenView(context.Background(), v, &m, &diags)
	if diags.HasError() {
		t.Fatal(diags)
	}

	want := minimalModel()
	want.ID = types.StringValue("v1")
	want.Description = types.StringValue("Team spend")
	want.SecondaryDimension = types.StringValue("CZ:Service")
	want.AdditionalGroupByDimensions = stringList("CZ:Region")
	want.Filter = types.MapValueMust(types.ListType{ElemType: types.StringType}, map[string]attr.Value{"!CZ:Service": stringList("AmazonS3")})
	want.Dimensions = stringList("CZ:Account")
	want.ExcludedDimensions = stringList("CZ:Region")
	want.CostTypes = stringList("real_cost")
	want.PrimaryCostType = types.StringValue("real_cost")
	want.Granularity = types.StringValue("daily")
	want.ChartType = types.StringValue("line")
	want.SeriesCount = types.Int64Value(5)
	want.Notifications = notifications(types.BoolValue(false), types.BoolValue(true))
	want.LastUpdated = types.StringValue("1700000000")
	want.TimeRange = &ViewTimeRangeModel{
		Unit: types.StringNull(), Value: types.Int64Null(), Anchor: types.StringNull(),
		Start: types.StringValue("2026-01-01T00:00:00Z"), End: types.StringValue("2026-02-01T00:00:00Z"),
	}
	want.Connections = &ViewConnectionsModel{
		Email: &ViewConnectionsEmailModel{Addresses: stringList("team@example.com"), IncludeAllOrganizers: types.BoolValue(true)},
		Slack: []ViewConnectionsSlackModel{
			{ID: types.StringValue("C0123456789"), Name: types.StringValue("finops")},
			{ID: types.StringValue("C9876543210"), Name: types.StringNull()},
		},
	}
	if !reflect.DeepEqual(m, want) {
		t.Errorf("flattened view\n got: %+v\nwant: %+v", m, want)
	}
}

// Read must clear what the view no longer has, or a setting removed outside Terraform never shows as drift.
func TestFlattenView_ClearsStaleValues(t *testing.T) {
	v := decodeView(t, `{"id": "v1", "name": "Engineering", "principal_dimension": "CZ:Account", "filter": {},
		"time_range": {}, "connections": {"email": {"addresses": [], "include_all_organizers": false}},
		"notifications": {"weekly": true, "monthly": true}, "last_updated": "2"}`)

	m := populatedModel()
	var diags diag.Diagnostics
	flattenView(context.Background(), v, &m, &diags)
	if diags.HasError() {
		t.Fatal(diags)
	}

	want := minimalModel()
	want.ID = types.StringValue("v1")
	want.Notifications = notifications(types.BoolValue(true), types.BoolValue(true))
	want.LastUpdated = types.StringValue("2")
	want.Connections = &ViewConnectionsModel{
		Email: &ViewConnectionsEmailModel{Addresses: types.ListNull(types.StringType), IncludeAllOrganizers: types.BoolValue(false)},
	}
	if !reflect.DeepEqual(m, want) {
		t.Errorf("flattened view\n got: %+v\nwant: %+v", m, want)
	}
}

func TestFlattenConnections(t *testing.T) {
	email := func(all bool, addrs ...string) *client.ViewConnectionsEmail {
		return &client.ViewConnectionsEmail{Addresses: addrs, IncludeAllOrganizers: all}
	}
	emailModel := func(all bool, addrs types.List) *ViewConnectionsEmailModel {
		return &ViewConnectionsEmailModel{Addresses: addrs, IncludeAllOrganizers: types.BoolValue(all)}
	}
	noAddrs := types.ListNull(types.StringType)
	slackModel := []ViewConnectionsSlackModel{{ID: types.StringValue("C0123456789"), Name: types.StringValue("finops")}}

	tests := map[string]struct {
		prior *ViewConnectionsModel
		api   client.ViewConnections
		want  *ViewConnectionsModel
	}{
		"no block, empty response":      {nil, client.ViewConnections{}, nil},
		"no block, default email":       {nil, client.ViewConnections{Email: email(false)}, nil},
		"no block, organizers notified": {nil, client.ViewConnections{Email: email(true)}, &ViewConnectionsModel{Email: emailModel(true, noAddrs)}},
		"no block, slack added": {nil, client.ViewConnections{Slack: []client.ViewConnectionsSlack{{ID: "C0123456789", Name: "finops"}}},
			&ViewConnectionsModel{Slack: slackModel}},
		"empty block, empty response": {&ViewConnectionsModel{}, client.ViewConnections{}, &ViewConnectionsModel{}},
		"email block, no email":       {&ViewConnectionsModel{Email: emailModel(true, stringList("a@example.com"))}, client.ViewConnections{}, &ViewConnectionsModel{Email: emailModel(false, noAddrs)}},
		"empty address list is kept":  {&ViewConnectionsModel{Email: emailModel(false, stringList())}, client.ViewConnections{Email: email(false)}, &ViewConnectionsModel{Email: emailModel(false, stringList())}},
		"slack only, replaced by email": {&ViewConnectionsModel{Slack: slackModel}, client.ViewConnections{Email: email(false, "a@example.com")},
			&ViewConnectionsModel{Email: emailModel(false, stringList("a@example.com"))}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			m := ViewResourceModel{Connections: tc.prior}
			var diags diag.Diagnostics
			flattenConnections(context.Background(), tc.api, &m, &diags)
			if !reflect.DeepEqual(m.Connections, tc.want) {
				t.Errorf("got %+v, want %+v", m.Connections, tc.want)
			}
		})
	}
}

func TestFlattenNotifications(t *testing.T) {
	yes, no := types.BoolValue(true), types.BoolValue(false)
	f := false
	tests := map[string]struct {
		api   *client.ViewNotifications
		prior types.Object
		want  types.Object
	}{
		"response wins over prior":           {&client.ViewNotifications{Weekly: &f, Monthly: &f}, notifications(yes, yes), notifications(no, no)},
		"absent response keeps prior":        {nil, notifications(no, yes), notifications(no, yes)},
		"absent response, unknown plan":      {nil, types.ObjectUnknown(notificationsAttrTypes), notifications(types.BoolNull(), types.BoolNull())},
		"absent response, partly known plan": {nil, notifications(no, types.BoolUnknown()), notifications(no, types.BoolNull())},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			var diags diag.Diagnostics
			if got := flattenNotifications(tc.api, tc.prior, &diags); !got.Equal(tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestValidateView(t *testing.T) {
	tests := map[string]struct {
		mutate  func(*ViewResourceModel)
		wantErr string
	}{
		"minimal":             {func(*ViewResourceModel) {}, ""},
		"empty description":   {func(m *ViewResourceModel) { m.Description = types.StringValue("") }, "Invalid description"},
		"long description":    {func(m *ViewResourceModel) { m.Description = types.StringValue(strings.Repeat("a", 1025)) }, "Invalid description"},
		"bad granularity":     {func(m *ViewResourceModel) { m.Granularity = types.StringValue("yearly") }, "Invalid value"},
		"bad chart type":      {func(m *ViewResourceModel) { m.ChartType = types.StringValue("pie") }, "Invalid value"},
		"bad primary cost":    {func(m *ViewResourceModel) { m.PrimaryCostType = types.StringValue("REAL_COST") }, "Invalid value"},
		"bad cost type":       {func(m *ViewResourceModel) { m.CostTypes = stringList("real_cost", "net") }, "Invalid value"},
		"duplicate cost type": {func(m *ViewResourceModel) { m.CostTypes = stringList("real_cost", "real_cost") }, "Duplicate value"},
		"zero series":         {func(m *ViewResourceModel) { m.SeriesCount = types.Int64Value(0) }, "Invalid series_count"},
		"empty dimensions":    {func(m *ViewResourceModel) { m.Dimensions = stringList() }, "Empty list"},
		"blank dimension":     {func(m *ViewResourceModel) { m.Dimensions = stringList("") }, "Empty value"},
		"include and exclude": {func(m *ViewResourceModel) {
			m.Dimensions = stringList("CZ:Account")
			m.ExcludedDimensions = stringList("CZ:Service")
		}, "Conflicting dimension lists"},
		"exclude only":      {func(m *ViewResourceModel) { m.ExcludedDimensions = stringList("CZ:Service") }, ""},
		"level 3 without 2": {func(m *ViewResourceModel) { m.AdditionalGroupByDimensions = stringList("CZ:Region") }, "Missing secondary_dimension"},
		"level 3 with 2": {func(m *ViewResourceModel) {
			m.SecondaryDimension = types.StringValue("CZ:Service")
			m.AdditionalGroupByDimensions = stringList("CZ:Region")
		}, ""},
		"too many levels": {func(m *ViewResourceModel) {
			m.SecondaryDimension = types.StringValue("s")
			m.AdditionalGroupByDimensions = stringList("1", "2", "3", "4", "5", "6", "7", "8", "9")
		}, "Too many group-by dimensions"},
		"unknown list skipped": {func(m *ViewResourceModel) { m.CostTypes = types.ListUnknown(types.StringType) }, ""},
		"relative range": {func(m *ViewResourceModel) {
			m.TimeRange = &ViewTimeRangeModel{Unit: types.StringValue("days"), Value: types.Int64Value(30)}
		}, ""},
		"relative needs value": {func(m *ViewResourceModel) { m.TimeRange = &ViewTimeRangeModel{Unit: types.StringValue("days")} }, "Invalid time_range"},
		"relative bad unit": {func(m *ViewResourceModel) {
			m.TimeRange = &ViewTimeRangeModel{Unit: types.StringValue("day"), Value: types.Int64Value(1)}
		}, "Invalid value"},
		"relative zero": {func(m *ViewResourceModel) {
			m.TimeRange = &ViewTimeRangeModel{Unit: types.StringValue("days"), Value: types.Int64Value(0)}
		}, "Invalid value"},
		"absolute open": {func(m *ViewResourceModel) {
			m.TimeRange = &ViewTimeRangeModel{Start: types.StringValue("2026-01-01T00:00:00Z")}
		}, ""},
		"absolute end only": {func(m *ViewResourceModel) {
			m.TimeRange = &ViewTimeRangeModel{End: types.StringValue("2026-01-01T00:00:00Z")}
		}, "Invalid time_range"},
		"anchored":   {func(m *ViewResourceModel) { m.TimeRange = &ViewTimeRangeModel{Anchor: types.StringValue("last_month")} }, ""},
		"bad anchor": {func(m *ViewResourceModel) { m.TimeRange = &ViewTimeRangeModel{Anchor: types.StringValue("last_year")} }, "Invalid value"},
		"two forms": {func(m *ViewResourceModel) {
			m.TimeRange = &ViewTimeRangeModel{Anchor: types.StringValue("last_month"), Start: types.StringValue("2026-01-01")}
		}, "Invalid time_range"},
		"empty block": {func(m *ViewResourceModel) { m.TimeRange = &ViewTimeRangeModel{} }, "Invalid time_range"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			m := minimalModel()
			tc.mutate(&m)
			diags := validateView(context.Background(), m.viewAttributes, m.TimeRange)
			switch {
			case tc.wantErr == "" && diags.HasError():
				t.Errorf("unexpected error: %v", diags)
			case tc.wantErr != "" && !diags.HasError():
				t.Errorf("want error %q, got none", tc.wantErr)
			case tc.wantErr != "" && diags.Errors()[0].Summary() != tc.wantErr:
				t.Errorf("want error %q, got %q", tc.wantErr, diags.Errors()[0].Summary())
			}
		})
	}
}
