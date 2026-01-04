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

package validators

import (
	"fmt"
	"slices"
	"strings"

	"k8s.io/apimachinery/pkg/util/sets"
	"k8s.io/code-generator/cmd/validation-gen/util"
	"k8s.io/gengo/v2/codetags"
	"k8s.io/gengo/v2/parser/tags"
	"k8s.io/gengo/v2/types"
)

const (
	modeTagName   = "k8s:mode"
	memberTagName = "k8s:member"
)

var (
	modeValidationFunc       = types.Name{Package: libValidationPkg, Name: "ModeValidation"}
	newModeMembershipFunc    = types.Name{Package: libValidationPkg, Name: "NewModeMembership"}
	newModeMemberFunc        = types.Name{Package: libValidationPkg, Name: "NewModeMember"}
	modeRuleRequired         = types.Name{Package: libValidationPkg, Name: "ModeRuleRequired"}
	modeRuleOptional         = types.Name{Package: libValidationPkg, Name: "ModeRuleOptional"}
	modeRuleForbidden        = types.Name{Package: libValidationPkg, Name: "ModeRuleForbidden"}
	modeMembershipVarPrefix  = "modeMembershipFor"
)

// modeDefinitions stores all mode definitions found by tag validators.
// Key is the struct path.
var modeDefinitions = map[string]modes{}

func init() {
	// Mode validation is comprised of multiple tags that need to share information.
	// The +k8s:mode tag marks the discriminator field, and +k8s:member tags mark
	// fields that have mode-dependent validation.
	RegisterTypeValidator(modeTypeOrFieldValidator{modeDefinitions})
	RegisterFieldValidator(modeTypeOrFieldValidator{modeDefinitions})
	RegisterTagValidator(&modeTagValidator{modeDefinitions})
	RegisterTagValidator(&memberTagValidator{shared: modeDefinitions})
}

// modes represents all mode definitions for a go struct.
// Key is the mode name (empty string for unnamed modes).
type modes map[string]*modeDefinition

// getOrCreate gets a mode by name, or initializes a new mode by the given name.
func (ms modes) getOrCreate(name string) *modeDefinition {
	if m, ok := ms[name]; ok {
		return m
	}
	m := &modeDefinition{
		modeName:       name,
		membersByField: make(map[string][]modeMember),
	}
	ms[name] = m
	return m
}

// modeDefinition stores the complete definition of a mode-based validation.
type modeDefinition struct {
	modeName           string                    // The name for this mode (empty for unnamed)
	modeField          *types.Member             // The field marked with +k8s:mode
	modeFieldJSON      string                    // JSON name of the mode field
	membersByField     map[string][]modeMember   // Field JSON name -> members for that field
	allModeValues      sets.Set[string]          // All mode values seen across members
}

// modeMember represents a single mode/value -> validation mapping for a field.
type modeMember struct {
	field         *types.Member     // The field this applies to
	fieldJSON     string            // JSON name of the field
	modeValue     string            // The mode value this rule applies to
	validationTag codetags.Tag      // The chained validation tag
	validations   Validations       // The extracted validations from the chained tag
	ruleType      string            // "required", "optional", or "forbidden"
}

// modeTagValidator handles the +k8s:mode tag.
type modeTagValidator struct {
	shared map[string]modes
}

func (*modeTagValidator) Init(_ Config) {}

func (*modeTagValidator) TagName() string {
	return modeTagName
}

var modeTagValidScopes = sets.New(ScopeField)

func (*modeTagValidator) ValidScopes() sets.Set[Scope] {
	return modeTagValidScopes
}

func (mtv *modeTagValidator) GetValidations(context Context, tag codetags.Tag) (Validations, error) {
	// Verify the field type is a string or string-based alias
	if t := util.NonPointer(util.NativeType(context.Type)); t != types.String {
		return Validations{}, fmt.Errorf("can only be used on string types (%s)", rootTypeString(context.Type, t))
	}

	if mtv.shared[context.ParentPath.String()] == nil {
		mtv.shared[context.ParentPath.String()] = modes{}
	}

	// Get the optional mode name
	modeName := ""
	if nameArg, ok := tag.NamedArg("name"); ok {
		modeName = nameArg.Value
	}

	m := mtv.shared[context.ParentPath.String()].getOrCreate(modeName)

	// Get the JSON field name
	if jsonAnnotation, ok := tags.LookupJSON(*context.Member); ok {
		m.modeFieldJSON = jsonAnnotation.Name
		m.modeField = context.Member
	} else {
		return Validations{}, fmt.Errorf("mode field must have a JSON tag")
	}

	// This tag does not emit validations directly; the modeTypeOrFieldValidator does.
	return Validations{}, nil
}

func (mtv *modeTagValidator) Docs() TagDoc {
	return TagDoc{
		Tag:            mtv.TagName(),
		StabilityLevel: Alpha,
		Scopes:         mtv.ValidScopes().UnsortedList(),
		Description:    "Marks a field as the mode discriminator for mode-based validation.",
		Docs: `A mode field controls the validity of sibling fields. When a mode has a
certain value, fields can be required, optional, or forbidden based on their
+k8s:member tags.`,
		Args: []TagArgDoc{{
			Name:        "name",
			Description: "<string>",
			Docs:        "the name of this mode, if the struct has multiple mode fields",
			Type:        codetags.ArgTypeString,
		}},
	}
}

// memberTagValidator handles the +k8s:member tag.
type memberTagValidator struct {
	shared    map[string]modes
	validator Validator
}

func (mtv *memberTagValidator) Init(cfg Config) {
	mtv.validator = cfg.Validator
}

func (*memberTagValidator) TagName() string {
	return memberTagName
}

var memberTagValidScopes = sets.New(ScopeField)

func (*memberTagValidator) ValidScopes() sets.Set[Scope] {
	return memberTagValidScopes
}

func (mtv *memberTagValidator) GetValidations(context Context, tag codetags.Tag) (Validations, error) {
	// Validate the field type supports requiredness semantics
	nt := util.NativeType(context.Member.Type)
	switch nt.Kind {
	case types.Pointer, types.Map, types.Slice, types.Builtin:
		// OK
	default:
		return Validations{}, fmt.Errorf("can only be used on nilable and primitive types (%s)", nt.Kind)
	}

	// Get the mode value from the positional argument
	valueArg, ok := tag.PositionalArg()
	if !ok {
		return Validations{}, fmt.Errorf("missing required mode value positional argument")
	}
	modeValue := valueArg.Value

	// Verify we have a chained validation tag
	if tag.ValueTag == nil {
		return Validations{}, fmt.Errorf("missing required validation tag payload (e.g., +k8s:required, +k8s:optional, +k8s:forbidden)")
	}

	// Get the JSON field name
	jsonTag, ok := tags.LookupJSON(*context.Member)
	if !ok {
		return Validations{}, fmt.Errorf("member field must have a JSON tag")
	}
	fieldJSON := jsonTag.Name

	// Get the optional mode name
	modeName := ""
	if modeArg, ok := tag.NamedArg("mode"); ok {
		modeName = modeArg.Value
	}

	if mtv.shared[context.ParentPath.String()] == nil {
		mtv.shared[context.ParentPath.String()] = modes{}
	}

	m := mtv.shared[context.ParentPath.String()].getOrCreate(modeName)

	// Extract the chained validation
	chainedValidations, err := mtv.validator.ExtractValidations(context, *tag.ValueTag)
	if err != nil {
		return Validations{}, fmt.Errorf("invalid chained validation tag: %w", err)
	}

	// Determine the rule type from the chained tag name
	ruleType := tag.ValueTag.Name
	switch ruleType {
	case requiredTagName, optionalTagName, forbiddenTagName:
		// OK - these are the primary supported rules
	default:
		// Allow other tags as well - they will be executed conditionally
	}

	member := modeMember{
		field:         context.Member,
		fieldJSON:     fieldJSON,
		modeValue:     modeValue,
		validationTag: *tag.ValueTag,
		validations:   chainedValidations,
		ruleType:      ruleType,
	}

	m.membersByField[fieldJSON] = append(m.membersByField[fieldJSON], member)
	if m.allModeValues == nil {
		m.allModeValues = sets.New[string]()
	}
	m.allModeValues.Insert(modeValue)

	// This tag does not emit validations directly; the modeTypeOrFieldValidator does.
	return Validations{}, nil
}

func (mtv *memberTagValidator) Docs() TagDoc {
	return TagDoc{
		Tag:            mtv.TagName(),
		StabilityLevel: Alpha,
		Scopes:         mtv.ValidScopes().UnsortedList(),
		Description:    "Defines field validation behavior for a specific mode value.",
		Docs: `When the mode field has the specified value, the chained validation tag
will be applied to this field. Common payloads are +k8s:required, +k8s:optional,
and +k8s:forbidden. Fields without a matching +k8s:member tag for the current
mode are implicitly forbidden.`,
		Args: []TagArgDoc{
			{
				Description: "<value>",
				Type:        codetags.ArgTypeString,
				Required:    true,
				Docs:        "the mode value this rule applies to",
			},
			{
				Name:        "mode",
				Description: "<string>",
				Type:        codetags.ArgTypeString,
				Docs:        "the name of the mode, if the struct has multiple mode fields",
			},
		},
		PayloadsType:     codetags.ValueTypeTag,
		PayloadsRequired: true,
		Payloads: []TagPayloadDoc{{
			Description: "<validation-tag>",
			Docs:        "The validation rule to apply when this mode is active (e.g., +k8s:required, +k8s:optional, +k8s:forbidden)",
		}},
	}
}

// modeTypeOrFieldValidator generates the actual validation code after all mode
// and member tags have been collected.
type modeTypeOrFieldValidator struct {
	shared map[string]modes
}

func (modeTypeOrFieldValidator) Init(_ Config) {}

func (modeTypeOrFieldValidator) Name() string {
	return "modeTypeOrFieldValidator"
}

func (mtfv modeTypeOrFieldValidator) GetValidations(context Context) (Validations, error) {
	// Only process structs
	if k := util.NonPointer(util.NativeType(context.Type)).Kind; k != types.Struct {
		return Validations{}, nil
	}

	modes := mtfv.shared[context.Path.String()]
	if len(modes) == 0 {
		return Validations{}, nil
	}

	return mtfv.processModesValidations(context, modes)
}

func (mtfv modeTypeOrFieldValidator) processModesValidations(context Context, modes modes) (Validations, error) {
	result := Validations{}

	// Sort mode names for stable output
	modeNames := make([]string, 0, len(modes))
	for name := range modes {
		modeNames = append(modeNames, name)
	}
	slices.Sort(modeNames)

	for _, modeName := range modeNames {
		m := modes[modeName]

		// Validate that we have a mode field
		if m.modeField == nil {
			return Validations{}, fmt.Errorf("mode %q has members but no +k8s:mode tag", modeName)
		}

		// Validate that we have at least one member
		if len(m.membersByField) == 0 {
			continue // No members, nothing to validate
		}

		validations, err := mtfv.generateModeValidations(context, m)
		if err != nil {
			return Validations{}, err
		}
		result.Add(validations)
	}

	return result, nil
}

func (mtfv modeTypeOrFieldValidator) generateModeValidations(context Context, m *modeDefinition) (Validations, error) {
	result := Validations{}

	// Generate a unique variable name for the mode membership
	varBaseName := sanitizeName(context.Path.String() + "_" + m.modeName)
	supportVarName := PrivateVar{Name: modeMembershipVarPrefix + "_" + varBaseName, Package: "local"}

	// Build the member arguments for NewModeMembership
	var memberArgs []any
	memberArgs = append(memberArgs, m.modeFieldJSON)

	// Sort field names for stable output
	fieldNames := make([]string, 0, len(m.membersByField))
	for fieldName := range m.membersByField {
		fieldNames = append(fieldNames, fieldName)
	}
	slices.Sort(fieldNames)

	for _, fieldJSON := range fieldNames {
		members := m.membersByField[fieldJSON]
		for _, member := range members {
			ruleIdentifier := mtfv.getRuleIdentifier(member.ruleType)
			memberArgs = append(memberArgs,
				Function("unused", 0, newModeMemberFunc,
					member.fieldJSON,
					member.modeValue,
					Identifier(ruleIdentifier)))
		}
	}

	// Create the membership variable
	supportVar := Variable(supportVarName,
		Function(memberTagName, DefaultFlags, newModeMembershipFunc, memberArgs...))
	result.Variables = append(result.Variables, supportVar)

	// Build the extractor functions
	ptrType := types.PointerTo(context.Type)

	// Mode value extractor
	modeExtractor := FunctionLiteral{
		Parameters: []ParamResult{{Name: "obj", Type: ptrType}},
		Results:    []ParamResult{{Type: types.String}},
		Body:       fmt.Sprintf("if obj == nil {return \"\"}; return string(obj.%s)", m.modeField.Name),
	}

	// Field extractors for checking if fields are set
	var fieldExtractors []any
	fieldExtractors = append(fieldExtractors, supportVarName, modeExtractor)

	for _, fieldJSON := range fieldNames {
		members := m.membersByField[fieldJSON]
		if len(members) == 0 {
			continue
		}
		// Use the first member to get the field info (they all have the same field)
		member := members[0]
		extractor := mtfv.createFieldExtractor(ptrType, member.field)
		fieldExtractors = append(fieldExtractors, extractor)
	}

	// Create the validation function call
	fn := Function(memberTagName, DefaultFlags, modeValidationFunc, fieldExtractors...)
	result.Functions = append(result.Functions, fn)

	return result, nil
}

func (mtfv modeTypeOrFieldValidator) getRuleIdentifier(ruleType string) types.Name {
	switch ruleType {
	case requiredTagName:
		return modeRuleRequired
	case optionalTagName:
		return modeRuleOptional
	case forbiddenTagName:
		return modeRuleForbidden
	default:
		// For other tags, treat as optional (they will add their own validation)
		return modeRuleOptional
	}
}

func (mtfv modeTypeOrFieldValidator) createFieldExtractor(ptrType *types.Type, member *types.Member) FunctionLiteral {
	extractor := FunctionLiteral{
		Parameters: []ParamResult{{Name: "obj", Type: ptrType}},
		Results:    []ParamResult{{Type: types.Bool}},
	}
	nt := util.NativeType(member.Type)
	switch nt.Kind {
	case types.Pointer, types.Map, types.Slice:
		extractor.Body = fmt.Sprintf("if obj == nil {return false}; return obj.%s != nil", member.Name)
	case types.Builtin:
		extractor.Body = fmt.Sprintf("if obj == nil {return false}; var z %s; return obj.%s != z", member.Type, member.Name)
	default:
		extractor.Body = fmt.Sprintf("if obj == nil {return false}; return false /* unsupported member kind: %s */", nt.Kind)
	}
	return extractor
}

// buildMatchConditions is a helper for matching list selector criteria
func buildModeMatchConditions(elemType *types.Type, criteria []keyValuePair, accessor string) (string, error) {
	var conditions []string
	for _, kv := range criteria {
		field := kv.key
		value := kv.value

		// Find the field in the element type
		var member *types.Member
		for i := range elemType.Members {
			if jsonTag, ok := tags.LookupJSON(elemType.Members[i]); ok {
				if jsonTag.Name == field {
					member = &elemType.Members[i]
					break
				}
			}
		}
		if member == nil {
			return "", fmt.Errorf("field %q not found in type %s", field, elemType)
		}

		condition := fmt.Sprintf("%s.%s == %q", accessor, member.Name, value)
		conditions = append(conditions, condition)
	}

	return strings.Join(conditions, " && "), nil
}
