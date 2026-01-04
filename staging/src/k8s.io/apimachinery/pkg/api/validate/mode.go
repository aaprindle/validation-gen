/*
Copyright 2025 The Kubernetes Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package validate

import (
	"context"
	"fmt"
	"strings"

	"k8s.io/apimachinery/pkg/api/operation"
	"k8s.io/apimachinery/pkg/util/validation/field"
)

// ModeRule defines the validation rule for a field in a specific mode.
type ModeRule string

const (
	// ModeRuleRequired indicates the field must be set when the mode matches.
	ModeRuleRequired ModeRule = "required"
	// ModeRuleOptional indicates the field may be set when the mode matches.
	ModeRuleOptional ModeRule = "optional"
	// ModeRuleForbidden indicates the field must NOT be set when the mode matches.
	ModeRuleForbidden ModeRule = "forbidden"
)

// ModeMember represents a field's behavior for a specific mode value.
type ModeMember struct {
	fieldName string
	modeValue string
	rule      ModeRule
}

// NewModeMember creates a new ModeMember.
func NewModeMember(fieldName, modeValue string, rule ModeRule) ModeMember {
	return ModeMember{
		fieldName: fieldName,
		modeValue: modeValue,
		rule:      rule,
	}
}

// ModeMembership defines all field behaviors for a mode-based struct.
type ModeMembership struct {
	modeFieldName string
	members       []ModeMember
	// membersByMode maps mode values to field rules
	membersByMode map[string]map[string]ModeRule
	// fieldNames contains all unique field names
	fieldNames []string
}

// NewModeMembership creates a new ModeMembership configuration.
func NewModeMembership(modeFieldName string, members ...ModeMember) *ModeMembership {
	mm := &ModeMembership{
		modeFieldName: modeFieldName,
		members:       members,
		membersByMode: make(map[string]map[string]ModeRule),
	}

	fieldSet := make(map[string]struct{})
	for _, m := range members {
		if mm.membersByMode[m.modeValue] == nil {
			mm.membersByMode[m.modeValue] = make(map[string]ModeRule)
		}
		mm.membersByMode[m.modeValue][m.fieldName] = m.rule
		fieldSet[m.fieldName] = struct{}{}
	}

	// Collect unique field names in order they appear
	seen := make(map[string]bool)
	for _, m := range members {
		if !seen[m.fieldName] {
			mm.fieldNames = append(mm.fieldNames, m.fieldName)
			seen[m.fieldName] = true
		}
	}

	return mm
}

// ModeValidation validates fields based on the current mode value.
//
// The membership defines all field behaviors for each mode value. For each field,
// if a matching rule exists for the current mode, that rule is applied:
//   - ModeRuleRequired: field must be set
//   - ModeRuleOptional: field may be set (no validation)
//   - ModeRuleForbidden: field must NOT be set
//
// If no rule exists for a field in the current mode, the field is implicitly
// forbidden.
//
// Example:
//
//	var modeMembershipForService = validate.NewModeMembership("type",
//		validate.NewModeMember("clusterIPs", "ClusterIP", validate.ModeRuleOptional),
//		validate.NewModeMember("clusterIPs", "NodePort", validate.ModeRuleOptional),
//		validate.NewModeMember("clusterIPs", "ExternalName", validate.ModeRuleForbidden),
//		validate.NewModeMember("externalName", "ExternalName", validate.ModeRuleRequired),
//		validate.NewModeMember("externalName", "ClusterIP", validate.ModeRuleForbidden),
//	)
//
//	func ValidateService(...) {
//		errs = append(errs, validate.ModeValidation(ctx, op, fldPath, obj, oldObj,
//			modeMembershipForService,
//			func(obj *Service) string { return string(obj.Type) },
//			func(obj *Service) bool { return obj.ClusterIPs != nil },
//			func(obj *Service) bool { return obj.ExternalName != "" },
//		)...)
//	}
func ModeValidation[T any, M ~string](
	_ context.Context,
	op operation.Operation,
	fldPath *field.Path,
	obj, oldObj T,
	membership *ModeMembership,
	modeExtractor ExtractorFn[T, M],
	isSetFns ...ExtractorFn[T, bool],
) field.ErrorList {
	if len(membership.fieldNames) != len(isSetFns) {
		return field.ErrorList{
			field.InternalError(fldPath,
				fmt.Errorf("number of extractors (%d) does not match number of unique fields (%d)",
					len(isSetFns), len(membership.fieldNames))),
		}
	}

	var errs field.ErrorList
	var changed bool

	currentMode := string(modeExtractor(obj))
	if op.Type == operation.Update {
		oldMode := string(modeExtractor(oldObj))
		changed = currentMode != oldMode
	}

	// Get the rules for the current mode
	modeRules := membership.membersByMode[currentMode]

	for i, fieldName := range membership.fieldNames {
		isSet := isSetFns[i](obj)
		if op.Type == operation.Update && !changed {
			oldIsSet := isSetFns[i](oldObj)
			if isSet != oldIsSet {
				changed = true
			}
		}

		// Determine the rule for this field in the current mode
		rule := ModeRuleForbidden // default if not specified
		if modeRules != nil {
			if r, ok := modeRules[fieldName]; ok {
				rule = r
			}
		}

		switch rule {
		case ModeRuleRequired:
			if !isSet {
				errs = append(errs, field.Required(fldPath.Child(fieldName),
					fmt.Sprintf("must be specified when `%s` is %q", membership.modeFieldName, currentMode)))
			}
		case ModeRuleOptional:
			// No validation needed - field is allowed but not required
		case ModeRuleForbidden:
			if isSet {
				errs = append(errs, field.Forbidden(fldPath.Child(fieldName),
					fmt.Sprintf("may not be specified when `%s` is %q", membership.modeFieldName, currentMode)))
			}
		}
	}

	// If nothing changed during an update, skip validation (ratcheting)
	if op.Type == operation.Update && !changed {
		return nil
	}

	return errs.WithOrigin("mode")
}

// allFields returns a string listing all the field names for use in error reporting.
func (mm *ModeMembership) allFields() []string {
	result := make([]string, len(mm.fieldNames))
	for i, f := range mm.fieldNames {
		result[i] = fmt.Sprintf("`%s`", f)
	}
	return result
}

// modeValuesForField returns all mode values that have rules for a given field.
func (mm *ModeMembership) modeValuesForField(fieldName string) []string {
	var modes []string
	seen := make(map[string]bool)
	for _, m := range mm.members {
		if m.fieldName == fieldName && !seen[m.modeValue] {
			modes = append(modes, m.modeValue)
			seen[m.modeValue] = true
		}
	}
	return modes
}

// formatModeValues formats mode values for error messages.
func formatModeValues(values []string) string {
	if len(values) == 0 {
		return ""
	}
	quoted := make([]string, len(values))
	for i, v := range values {
		quoted[i] = fmt.Sprintf("%q", v)
	}
	return strings.Join(quoted, ", ")
}
