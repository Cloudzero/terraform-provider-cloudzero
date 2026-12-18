//  SPDX-FileCopyrightText: Copyright (c) CloudZero, Inc. or its affiliates. All Rights Reserved.
//  SPDX-License-Identifier: Apache-2.0

package costformation_definition

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"gopkg.in/yaml.v3"

	"terraform-provider-cloudzero/internal/client"
)

const (
	defaultResourceID  = "default"
	maxDefinitionBytes = 10 * 1024 * 1024
)

func namespaceValue(ns types.String) string {
	if ns.IsNull() || ns.IsUnknown() {
		return ""
	}
	return ns.ValueString()
}

func resourceID(namespace string) string {
	if namespace == "" {
		return defaultResourceID
	}
	return namespace
}

// definitionsEqual reports whether two CostFormation YAML documents have the same
// parsed content. Formatting, comments and line endings are ignored, while scalar
// values (including whitespace inside block scalars) are compared exactly. If either
// document does not parse, the raw text is compared after normalising line endings.
func definitionsEqual(a, b string) bool {
	var va, vb any
	errA := yaml.Unmarshal([]byte(a), &va)
	errB := yaml.Unmarshal([]byte(b), &vb)
	if errA != nil || errB != nil {
		return strings.ReplaceAll(a, "\r\n", "\n") == strings.ReplaceAll(b, "\r\n", "\n")
	}
	return reflect.DeepEqual(va, vb)
}

func flattenVersion(v *client.CostFormationDefinitionVersion, model *CostFormationDefinitionResourceModel) {
	model.Version = types.StringValue(v.Version)
	if v.LastUpdated != "" {
		model.LastUpdated = types.StringValue(v.LastUpdated)
	} else {
		model.LastUpdated = types.StringNull()
	}
	if v.LastUpdatedBy != "" {
		model.LastUpdatedBy = types.StringValue(v.LastUpdatedBy)
	} else {
		model.LastUpdatedBy = types.StringNull()
	}
}

func validateCostFormationDefinition(m CostFormationDefinitionResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics
	if m.Definition.IsNull() || m.Definition.IsUnknown() {
		return diags
	}

	def := m.Definition.ValueString()
	if strings.TrimSpace(def) == "" {
		diags.AddAttributeError(
			path.Root("definition"),
			"Empty CostFormation definition",
			"definition must contain a non-empty CostFormation YAML document.",
		)
	}
	if len(def) > maxDefinitionBytes {
		diags.AddAttributeError(
			path.Root("definition"),
			"CostFormation definition too large",
			fmt.Sprintf("definition exceeds the 10 MB CloudZero API limit (%d bytes).", len(def)),
		)
	}
	return diags
}
