//  SPDX-FileCopyrightText: Copyright (c) CloudZero, Inc. or its affiliates. All Rights Reserved.
//  SPDX-License-Identifier: Apache-2.0

package costformation_definition

import (
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"go.yaml.in/yaml/v3"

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

func describeNamespace(namespace string) string {
	if namespace == "" {
		return "the default definition"
	}
	return fmt.Sprintf("namespace %q", namespace)
}

func resourceID(namespace string) string {
	if namespace == "" {
		return defaultResourceID
	}
	return namespace
}

// parseYAMLDocuments decodes every document in a YAML stream.
func parseYAMLDocuments(s string) ([]any, error) {
	dec := yaml.NewDecoder(strings.NewReader(s))
	var docs []any
	for {
		var doc any
		err := dec.Decode(&doc)
		if errors.Is(err, io.EOF) {
			return docs, nil
		}
		if err != nil {
			return nil, err
		}
		docs = append(docs, doc)
	}
}

// definitionsEqual reports whether two CostFormation YAML streams have the same parsed content in
// every document. Formatting, comments and line endings are ignored, while scalar values (including
// whitespace inside block scalars) are compared exactly. If either side does not parse, the raw text
// is compared after normalising line endings.
func definitionsEqual(a, b string) bool {
	da, errA := parseYAMLDocuments(a)
	db, errB := parseYAMLDocuments(b)
	if errA != nil || errB != nil {
		return strings.ReplaceAll(a, "\r\n", "\n") == strings.ReplaceAll(b, "\r\n", "\n")
	}
	return reflect.DeepEqual(da, db)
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
		return diags
	}
	if docs, err := parseYAMLDocuments(def); err == nil && len(docs) > 1 {
		diags.AddAttributeError(
			path.Root("definition"),
			"Multiple YAML documents in CostFormation definition",
			fmt.Sprintf("definition contains %d YAML documents separated by \"---\"; provide a single document.", len(docs)),
		)
	}
	return diags
}
