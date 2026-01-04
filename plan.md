# Implementation Plan: Mode/Member Validation Tags

## Overview

This plan outlines the implementation of the `+k8s:mode` and `+k8s:member` validation tags for declarative validation in Kubernetes. These tags enable "State-Based Validity" where a discriminator field (mode) controls the validation behavior of other fields.

## Design Summary

### Tag Syntax

1. **Mode Tag** (`+k8s:mode`): Marks a scalar field as the mode discriminator
   - Optional `name` argument for multiple discriminators: `+k8s:mode(name="Net")`

2. **Member Tag** (`+k8s:member`): Defines field behavior based on mode values
   - Syntax: `+k8s:member(<value>)=+k8s:<validation_tag>`
   - For named modes: `+k8s:member(mode="Net", value="IPv6")=+k8s:required`
   - Payload is required and must be another validation tag (e.g., `+k8s:required`, `+k8s:optional`, `+k8s:forbidden`)

### Runtime Behavior

When a mode has value X:
- Fields with `+k8s:member(X)=+k8s:required` must be set
- Fields with `+k8s:member(X)=+k8s:optional` may be set
- Fields with `+k8s:member(X)=+k8s:forbidden` must NOT be set
- Fields without a matching `+k8s:member(X)` are implicitly forbidden

---

## Implementation Phases

### Phase 1: Core Infrastructure
- [x] 1.1 Create `mode.go` in validators package with mode tag validator
- [x] 1.2 Both +k8s:mode and +k8s:member validators are in mode.go
- [x] 1.3 Define shared state structure for mode definitions
- [x] 1.4 Register TypeValidator/FieldValidator to emit validations after collection

### Phase 2: Runtime Validation Functions
- [x] 2.1 Create `mode.go` in validate package with runtime functions
- [x] 2.2 Implement `ModeValidation` function that handles the state machine
- [x] 2.3 Add support for mode membership configuration

### Phase 3: Code Generation
- [x] 3.1 Implement code generation for mode switch validation
- [x] 3.2 Generate validation code using ModeValidation function
- [x] 3.3 Handle the chained tag payloads (required/optional/forbidden)

### Phase 4: Testing
- [x] 4.1 Add basic mode/member test cases
- [x] 4.2 Add shared field pattern tests (Pattern A from design doc)
- [ ] 4.3 Add feature toggle pattern tests (Pattern B from design doc)
- [ ] 4.4 Add classic union pattern tests (Pattern C from design doc)
- [ ] 4.5 Add multiple discriminator tests (Pattern D from design doc)
- [ ] 4.6 Add error case tests (invalid configurations)

### Phase 5: Documentation & Polish
- [ ] 5.1 Add documentation to validation_tags.md
- [x] 5.2 Run codegen and verify output
- [x] 5.3 Run all tests and fix any issues

---

## Detailed Implementation

### File Structure

```
staging/src/k8s.io/code-generator/cmd/validation-gen/
├── validators/
│   ├── mode.go          # NEW: +k8s:mode and +k8s:member tag validators
│   └── ...

staging/src/k8s.io/apimachinery/pkg/api/validate/
├── mode.go              # NEW: Runtime validation functions
├── mode_test.go         # NEW: Unit tests
└── ...

staging/src/k8s.io/code-generator/cmd/validation-gen/output_tests/tags/mode/
├── simple/              # NEW: Basic mode/member test
│   ├── doc.go
│   ├── doc_test.go
│   └── zz_generated.validations.go
├── shared_field/        # NEW: Pattern A test
├── feature_toggle/      # NEW: Pattern B test
├── multiple_modes/      # NEW: Pattern D test
└── ...
```

### Phase 1 Details: Core Infrastructure

#### 1.1 mode.go - Tag Validators

```go
// Key types and functions:
type modeDefinition struct {
    modeName      string              // The name of the mode (for multi-mode support)
    modeField     *types.Member       // The field marked with +k8s:mode
    modeFieldJSON string              // JSON name of the mode field
    members       []modeMember        // All members tied to this mode
}

type modeMember struct {
    field          *types.Member
    fieldJSON      string
    modeValue      string            // The mode value this applies to
    validationTag  codetags.Tag      // The chained validation tag
}

// Shared state between mode and member tag validators
var modeDefinitions = map[string]modeDefinitions{} // keyed by struct path

// modeTagValidator handles +k8s:mode
type modeTagValidator struct {
    shared map[string]modeDefinitions
}

// memberTagValidator handles +k8s:member
type memberTagValidator struct {
    shared    map[string]modeDefinitions
    validator Validator // For extracting chained validations
}

// modeTypeOrFieldValidator generates validations after all tags are collected
type modeTypeOrFieldValidator struct {
    shared map[string]modeDefinitions
}
```

#### 1.2-1.4 Tag Processing Logic

The mode tag validator:
1. Validates the field is a string/enum type
2. Records the mode field in shared state
3. Optionally takes a `name` argument for multiple modes

The member tag validator:
1. Validates scope is a field
2. Parses the mode value from the positional argument
3. Extracts the chained validation tag using `Config.Validator.ExtractValidations`
4. Records the member definition in shared state

The type/field validator:
1. Runs after all tags are processed
2. Groups members by mode value
3. Generates validation calls for each mode value

### Phase 2 Details: Runtime Validation

#### 2.1-2.3 mode.go (validate package)

```go
// ModeMember represents a field's behavior in a specific mode
type ModeMember struct {
    FieldName string
    ModeValue string
    Rule      ModeRule
}

type ModeRule string
const (
    ModeRuleRequired  ModeRule = "required"
    ModeRuleOptional  ModeRule = "optional"
    ModeRuleForbidden ModeRule = "forbidden"
)

// ModeMembership defines all field behaviors for a mode-based struct
type ModeMembership struct {
    ModeFieldName string
    Members       []ModeMember
}

// ModeValidation validates fields based on the current mode value
func ModeValidation[T any, M ~string](
    ctx context.Context,
    op operation.Operation,
    fldPath *field.Path,
    obj, oldObj T,
    membership *ModeMembership,
    modeExtractor ExtractorFn[T, M],
    fieldValidators ...ModeFieldValidator[T],
) field.ErrorList {
    // Implementation:
    // 1. Get current mode value
    // 2. For each field, find matching member rule
    // 3. Apply the rule (required/optional/forbidden)
    // 4. If no matching rule, treat as forbidden
}
```

### Phase 3 Details: Code Generation

The generated code should look something like:

```go
var modeMembershipFor_ServiceSpec = validate.NewModeMembership("type",
    validate.NewModeMember("clusterIPs", "ClusterIP", validate.ModeRuleOptional),
    validate.NewModeMember("clusterIPs", "NodePort", validate.ModeRuleOptional),
    validate.NewModeMember("clusterIPs", "LoadBalancer", validate.ModeRuleOptional),
    validate.NewModeMember("clusterIPs", "ExternalName", validate.ModeRuleForbidden),
    validate.NewModeMember("externalName", "ExternalName", validate.ModeRuleRequired),
    // ... etc
)

func Validate_ServiceSpec(ctx context.Context, op operation.Operation, fldPath *field.Path, obj, oldObj *ServiceSpec) (errs field.ErrorList) {
    errs = append(errs, validate.ModeValidation(ctx, op, fldPath, obj, oldObj,
        modeMembershipFor_ServiceSpec,
        func(obj *ServiceSpec) ServiceType { return obj.Type },
        // Field validators follow...
    )...)
    // ... rest of validation
}
```

### Phase 4 Details: Test Structure

Each test directory follows this pattern:

```go
// doc.go - Type definitions with tags
type ServiceSpec struct {
    // +k8s:mode
    Type ServiceType `json:"type"`

    // +k8s:member("ClusterIP")=+k8s:optional
    // +k8s:member("NodePort")=+k8s:optional
    // +k8s:member("LoadBalancer")=+k8s:optional
    // +k8s:member("ExternalName")=+k8s:forbidden
    ClusterIPs []string `json:"clusterIPs,omitempty"`

    // +k8s:member("ExternalName")=+k8s:required
    // +k8s:member("ClusterIP")=+k8s:forbidden
    // +k8s:member("NodePort")=+k8s:forbidden
    // +k8s:member("LoadBalancer")=+k8s:forbidden
    ExternalName string `json:"externalName,omitempty"`
}

// doc_test.go - Test cases
func Test(t *testing.T) {
    st := localSchemeBuilder.Test(t)

    // Valid: ClusterIP mode with clusterIPs set
    st.Value(&ServiceSpec{Type: ServiceTypeClusterIP, ClusterIPs: []string{"10.0.0.1"}}).ExpectValid()

    // Invalid: ExternalName mode with clusterIPs set
    st.Value(&ServiceSpec{Type: ServiceTypeExternalName, ClusterIPs: []string{"10.0.0.1"}}).
        ExpectMatches(...)

    // ... more test cases
}
```

---

## Architecture Decisions

### Decision 1: Chained Tag Processing

The `+k8s:member` tag chains to other validation tags. We will:
- Use `Config.Validator.ExtractValidations` to process the chained tag
- Store the resulting `Validations` for each member
- At generation time, emit conditional validation calls based on mode

### Decision 2: Generated Code Structure

We have two main options:

**Option A: Single ModeValidation call (similar to DiscriminatedUnion)**
- Pros: Clean, centralized validation
- Cons: Requires new runtime function, less flexible

**Option B: Conditional validation per field**
- Pros: Uses existing validation infrastructure, more flexible
- Cons: More generated code, potentially less efficient

We will use **Option A** with the ability to delegate to existing validation functions for the actual rule enforcement. This provides clean generated code while leveraging existing infrastructure.

### Decision 3: Default Behavior

When a mode value is not explicitly listed for a field:
- Default is **forbidden** (as per design doc)
- This ensures explicit declaration of field validity
- We will emit a warning during generation if a field has no rules for a known mode value (optional, for strictness)

### Decision 4: Relationship to Existing Union Tags

Per the design doc:
- `+k8s:unionDiscriminator` / `+k8s:unionMember` will eventually be superseded by mode/member for discriminated unions
- Non-discriminated unions (`+k8s:union` / `+k8s:unionMember`) are retained
- For now, both systems coexist; migration will be gradual

---

## Key Considerations

1. **Minimal changes to existing generated code**: The implementation should not alter variable names or structure of existing validations unless absolutely necessary.

2. **Efficiency**: Consider aggregating mode-related validations into switch statements in generated code for efficiency.

3. **Error messages**: Ensure clear, actionable error messages that reference the mode field and expected behavior.

4. **Ratcheting**: Mode validation should support ratcheting - if the mode and member values haven't changed, skip re-validation.

5. **Multiple modes**: Support the `name` argument for structs with multiple independent mode fields.

---

## Current Status

- [x] Codebase exploration and understanding complete
- [x] Phase 1: Core Infrastructure - Created `mode.go` in validators package with both `+k8s:mode` and `+k8s:member` tag validators
- [x] Phase 2: Runtime Validation Functions - Created `mode.go` in validate package with `ModeValidation` function
- [x] Phase 3: Code Generation - Implemented and verified working code generation
- [x] Phase 4: Testing - Added basic mode/member test case (Pattern A: shared fields)
- [x] Phase 5: All validation-gen tests pass

## Files Created

1. `staging/src/k8s.io/code-generator/cmd/validation-gen/validators/mode.go` - Tag validators for +k8s:mode and +k8s:member
2. `staging/src/k8s.io/apimachinery/pkg/api/validate/mode.go` - Runtime validation function ModeValidation
3. `staging/src/k8s.io/code-generator/cmd/validation-gen/output_tests/tags/mode/simple/doc.go` - Test type definitions
4. `staging/src/k8s.io/code-generator/cmd/validation-gen/output_tests/tags/mode/simple/doc_test.go` - Test cases
5. `staging/src/k8s.io/code-generator/cmd/validation-gen/output_tests/tags/mode/simple/zz_generated.validations.go` - Generated validation code

## Future Work

- Add more test patterns (feature toggle, multiple modes, etc.)
- Add documentation to validation_tags.md
- Add mode_test.go for unit tests of the runtime validation function
