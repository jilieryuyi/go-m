package runtime

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

// compareDeclaredBuiltinType recursively compares declarations that are
// concrete on both sides. Generic variables and unknown nodes are uncovered,
// not mismatches; concrete descendants are still checked.
func compareDeclaredBuiltinType(expected, actual semantic.Type) (comparable bool, matches bool) {
	if expected.Kind == semantic.TypeUnknown || expected.Kind == semantic.TypeVariable ||
		actual.Kind == semantic.TypeUnknown || actual.Kind == semantic.TypeVariable {
		return false, true
	}
	if expected.Kind != actual.Kind {
		return true, false
	}
	compare := func(left, right semantic.Type) (bool, bool) {
		return compareDeclaredBuiltinType(left, right)
	}
	merge := func(c1, m1, c2, m2 bool) (bool, bool) {
		return c1 || c2, m1 && m2
	}
	switch expected.Kind {
	case semantic.TypePrimitive:
		return true, expected.Name == actual.Name
	case semantic.TypeAny, semantic.TypeNull, semantic.TypeNever:
		return true, true
	case semantic.TypeNullable, semantic.TypeList:
		if expected.Item == nil || actual.Item == nil {
			return true, expected.Item == nil && actual.Item == nil
		}
		return compare(*expected.Item, *actual.Item)
	case semantic.TypeTable:
		if expected.Row == nil || actual.Row == nil {
			return true, expected.Row == nil && actual.Row == nil
		}
		return compare(*expected.Row, *actual.Row)
	case semantic.TypeRecord:
		if expected.Open != actual.Open || len(expected.Fields) != len(actual.Fields) {
			return true, false
		}
		actualFields := make(map[string]semantic.TypeField, len(actual.Fields))
		for _, field := range actual.Fields {
			actualFields[field.Name] = field
		}
		comparable, matches := false, true
		for _, field := range expected.Fields {
			other, ok := actualFields[field.Name]
			if !ok || field.Optional != other.Optional {
				return true, false
			}
			childComparable, childMatches := compare(field.Type, other.Type)
			comparable, matches = merge(comparable, matches, childComparable, childMatches)
		}
		return comparable, matches
	case semantic.TypeFunction:
		if len(expected.Parameters) != len(actual.Parameters) {
			return true, false
		}
		comparable, matches := false, true
		for index, parameter := range expected.Parameters {
			other := actual.Parameters[index]
			if parameter.Name != other.Name || parameter.Optional != other.Optional {
				return true, false
			}
			childComparable, childMatches := compare(parameter.Type, other.Type)
			comparable, matches = merge(comparable, matches, childComparable, childMatches)
		}
		if expected.Return == nil || actual.Return == nil {
			if expected.Return != nil || actual.Return != nil {
				return true, false
			}
			return comparable, matches
		}
		childComparable, childMatches := compare(*expected.Return, *actual.Return)
		return merge(comparable, matches, childComparable, childMatches)
	default:
		return true, expected.Kind == actual.Kind
	}
}

// TestBuiltinTypeComparatorExercisesNestedShapes guards the structural
// comparator independently from the current standard-library coverage.
func TestBuiltinTypeComparatorExercisesNestedShapes(t *testing.T) {
	primitive := func(name string) semantic.Type {
		return semantic.Type{Kind: semantic.TypePrimitive, Name: name}
	}
	list := func(item semantic.Type) semantic.Type {
		return semantic.Type{Kind: semantic.TypeList, Item: &item}
	}
	table := func(row semantic.Type) semantic.Type {
		return semantic.Type{Kind: semantic.TypeTable, Row: &row}
	}
	record := func(fields ...semantic.TypeField) semantic.Type {
		return semantic.Type{Kind: semantic.TypeRecord, Fields: fields}
	}
	function := func(parameters []semantic.FunctionTypeParameter, result semantic.Type) semantic.Type {
		return semantic.Type{Kind: semantic.TypeFunction, Parameters: parameters, Return: &result}
	}
	tests := []struct {
		name                      string
		expected, actual          semantic.Type
		wantComparable, wantMatch bool
	}{
		{"nested list match", list(list(primitive("number"))), list(list(primitive("number"))), true, true},
		{"nullable mismatch", semantic.NullableType(primitive("text")), semantic.NullableType(primitive("number")), true, false},
		{"table row mismatch", table(record(semantic.TypeField{Name: "id", Type: primitive("number")})), table(record(semantic.TypeField{Name: "id", Type: primitive("text")})), true, false},
		{"record optional mismatch", record(semantic.TypeField{Name: "x", Type: primitive("number"), Optional: true}), record(semantic.TypeField{Name: "x", Type: primitive("number")}), true, false},
		{"nested function mismatch", function([]semantic.FunctionTypeParameter{{Name: "f", Type: function([]semantic.FunctionTypeParameter{{Name: "x", Type: primitive("number")}}, primitive("text"))}}, primitive("logical")), function([]semantic.FunctionTypeParameter{{Name: "f", Type: function([]semantic.FunctionTypeParameter{{Name: "x", Type: primitive("number")}}, primitive("number"))}}, primitive("logical")), true, false},
		{"generic node deferred", list(semantic.Type{Kind: semantic.TypeVariable, Name: "T"}), list(primitive("number")), false, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			comparable, matches := compareDeclaredBuiltinType(test.expected, test.actual)
			if comparable != test.wantComparable || matches != test.wantMatch {
				t.Fatalf("compareDeclaredBuiltinType() = (%t, %t), want (%t, %t)", comparable, matches, test.wantComparable, test.wantMatch)
			}
		})
	}
}

func TestBuiltinConformanceRejectsArityNamesAndOptionalityDrift(t *testing.T) {
	primitive := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	function := func(parameters ...semantic.FunctionTypeParameter) semantic.Type {
		result := semantic.Type{Kind: semantic.TypeFunction, Parameters: parameters, Return: &primitive}
		return result
	}
	required := semantic.FunctionTypeParameter{Name: "value", Type: primitive}
	optional := semantic.FunctionTypeParameter{Name: "value", Type: primitive, Optional: true}
	otherName := semantic.FunctionTypeParameter{Name: "item", Type: primitive}
	tests := []struct {
		name             string
		expected, actual semantic.Type
	}{
		{"parameter arity", function(required), function(required, optional)},
		{"parameter name", function(required), function(otherName)},
		{"optional parameter", function(required), function(optional)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			comparable, matches := compareBuiltinTypeWithBindings(test.expected, test.actual)
			if !comparable || matches {
				t.Fatalf("comparison = (%t, %t), want (true, false)", comparable, matches)
			}
		})
	}
}

// validateSemanticBuiltinTypeShape checks structural invariants that a
// semantic signature must satisfy before inference can safely consume it.
func validateSemanticBuiltinTypeShape(value semantic.Type, path string, active map[*semantic.Type]bool) error {
	check := func(child *semantic.Type, childPath string) error {
		if child == nil {
			return fmt.Errorf("%s is missing", childPath)
		}
		if active[child] {
			return nil
		}
		active[child] = true
		defer delete(active, child)
		return validateSemanticBuiltinTypeShape(*child, childPath, active)
	}
	switch value.Kind {
	case semantic.TypePrimitive, semantic.TypeVariable:
		if value.Name == "" {
			return fmt.Errorf("%s has an empty type name", path)
		}
	case semantic.TypeNullable, semantic.TypeList:
		return check(value.Item, path+".item")
	case semantic.TypeTable:
		return check(value.Row, path+".row")
	case semantic.TypeRecord:
		seen := make(map[string]struct{}, len(value.Fields))
		for index := range value.Fields {
			field := value.Fields[index]
			if field.Name == "" {
				return fmt.Errorf("%s.fields[%d] has an empty name", path, index)
			}
			if _, exists := seen[field.Name]; exists {
				return fmt.Errorf("%s has duplicate field %q", path, field.Name)
			}
			seen[field.Name] = struct{}{}
			if err := validateSemanticBuiltinTypeShape(field.Type, path+".field."+field.Name, active); err != nil {
				return err
			}
		}
	case semantic.TypeFunction:
		seen := make(map[string]struct{}, len(value.Parameters))
		for index, parameter := range value.Parameters {
			if parameter.Name == "" {
				return fmt.Errorf("%s.parameters[%d] has an empty name", path, index)
			}
			if _, exists := seen[parameter.Name]; exists {
				return fmt.Errorf("%s has duplicate parameter %q", path, parameter.Name)
			}
			seen[parameter.Name] = struct{}{}
			if err := validateSemanticBuiltinTypeShape(parameter.Type, path+".parameter."+parameter.Name, active); err != nil {
				return err
			}
		}
		if err := check(value.Return, path+".return"); err != nil {
			return err
		}
	}
	return nil
}

// List and Table builtin signatures participate in collection and row-shape
// inference. Both registries must have structurally complete type graphs.
func TestCollectionBuiltinSignaturesHaveWellFormedTypeGraphs(t *testing.T) {
	registry, err := semantic.StandardLibraryRegistry()
	if err != nil {
		t.Fatalf("build semantic standard-library registry: %v", err)
	}
	counts := map[string]int{"List": 0, "Table": 0}
	for _, descriptor := range registry.Descriptors() {
		if _, wanted := counts[descriptor.Category]; !wanted {
			continue
		}
		counts[descriptor.Category]++
		if descriptor.Signature == nil {
			t.Errorf("%s has no signature", descriptor.Name)
			continue
		}
		if descriptor.Signature.Kind != semantic.TypeFunction {
			t.Errorf("%s signature kind = %v, want function", descriptor.Name, descriptor.Signature.Kind)
			continue
		}
		if err := validateSemanticBuiltinTypeShape(*descriptor.Signature, descriptor.Name, make(map[*semantic.Type]bool)); err != nil {
			t.Errorf("%s has malformed signature: %v", descriptor.Name, err)
		}
	}
	for category, count := range counts {
		if count == 0 {
			t.Errorf("semantic standard-library registry contains no %s descriptors", category)
		}
	}
}

func TestSemanticBuiltinTypeShapeRejectsMalformedGraphs(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	tests := []struct {
		name string
		typ  semantic.Type
	}{
		{"missing list item", semantic.Type{Kind: semantic.TypeList}},
		{"missing nullable item", semantic.Type{Kind: semantic.TypeNullable}},
		{"missing table row", semantic.Type{Kind: semantic.TypeTable}},
		{"missing function return", semantic.Type{Kind: semantic.TypeFunction}},
		{"unnamed primitive", semantic.Type{Kind: semantic.TypePrimitive}},
		{"unnamed variable", semantic.Type{Kind: semantic.TypeVariable}},
		{"empty record field", semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{{Type: number}}}},
		{"duplicate record field", semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{{Name: "x", Type: number}, {Name: "x", Type: number}}}},
		{"empty function parameter", semantic.Type{Kind: semantic.TypeFunction, Parameters: []semantic.FunctionTypeParameter{{Type: number}}, Return: &number}},
		{"duplicate function parameter", semantic.Type{Kind: semantic.TypeFunction, Parameters: []semantic.FunctionTypeParameter{{Name: "x", Type: number}, {Name: "x", Type: number}}, Return: &number}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := validateSemanticBuiltinTypeShape(test.typ, "test", make(map[*semantic.Type]bool)); err == nil {
				t.Fatal("expected malformed type graph to be rejected")
			}
		})
	}
}

func TestSemanticBuiltinTypeShapeAllowsRequiredParameterAfterOptional(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	signature := semantic.Type{
		Kind: semantic.TypeFunction,
		Parameters: []semantic.FunctionTypeParameter{
			{Name: "optionalValue", Type: number, Optional: true},
			{Name: "requiredValue", Type: number},
		},
		Return: &number,
	}
	if err := validateSemanticBuiltinTypeShape(signature, "test", make(map[*semantic.Type]bool)); err != nil {
		t.Fatalf("valid named-argument signature rejected: %v", err)
	}
}

func TestTableSignatureOptionalParametersMatchRuntimeContracts(t *testing.T) {
	registry, err := semantic.StandardLibraryRegistry()
	if err != nil {
		t.Fatalf("build semantic standard-library registry: %v", err)
	}
	modules, err := NewStandardLibrary()
	if err != nil {
		t.Fatalf("build runtime standard library: %v", err)
	}
	cases := []struct {
		name       string
		parameters []struct {
			name     string
			optional bool
		}
	}{
		{
			name: "List.Distinct",
			parameters: []struct {
				name     string
				optional bool
			}{
				{"list", false},
			},
		},
		{
			name: "Table.TransformColumnTypes",
			parameters: []struct {
				name     string
				optional bool
			}{
				{"table", false}, {"transformOperations", false}, {"culture", true}, {"missingField", true},
			},
		},
		{
			name: "Table.AddIndexColumn",
			parameters: []struct {
				name     string
				optional bool
			}{
				{"table", false}, {"newColumnName", false}, {"initialValue", true}, {"increment", true}, {"columnType", true},
			},
		},
		{
			name: "Table.NestedJoin",
			parameters: []struct {
				name     string
				optional bool
			}{
				{"table1", false}, {"key1", false}, {"table2", false}, {"key2", false},
				{"newColumnName", false}, {"joinKind", true}, {"keyEqualityComparers", true},
			},
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			descriptor, ok := registry.Lookup(test.name)
			if !ok || descriptor.Signature == nil {
				t.Fatalf("semantic descriptor %q is missing", test.name)
			}
			moduleName, memberName, _ := strings.Cut(test.name, ".")
			module, ok := modules[moduleName]
			if !ok {
				t.Fatalf("runtime module %q is missing", moduleName)
			}
			value, ok := module.Field(memberName)
			if !ok {
				t.Fatalf("runtime builtin %q is missing", test.name)
			}
			callable, ok := value.Function()
			if !ok {
				t.Fatalf("runtime builtin %q is not callable", test.name)
			}
			native, ok := callable.(*NativeFunction)
			if !ok {
				t.Fatalf("runtime builtin %q has type %T, want *NativeFunction", test.name, callable)
			}
			actual := native.FunctionType()
			if len(actual.Parameters) != len(test.parameters) {
				t.Fatalf("runtime parameter count = %d, want %d", len(actual.Parameters), len(test.parameters))
			}
			if len(descriptor.Signature.Parameters) != len(test.parameters) {
				t.Fatalf("semantic parameter count = %d, want %d", len(descriptor.Signature.Parameters), len(test.parameters))
			}
			for index, want := range test.parameters {
				for source, got := range map[string]semantic.FunctionTypeParameter{
					"runtime":  actual.Parameters[index],
					"semantic": descriptor.Signature.Parameters[index],
				} {
					if got.Name != want.name || got.Optional != want.optional {
						t.Errorf("%s parameter %d = (%q, optional=%t), want (%q, optional=%t)", source, index, got.Name, got.Optional, want.name, want.optional)
					}
				}
			}
		})
	}
}

func TestSemanticStandardLibraryBuiltinsHaveRuntimeImplementations(t *testing.T) {
	registry, err := semantic.StandardLibraryRegistry()
	if err != nil {
		t.Fatalf("build semantic standard-library registry: %v", err)
	}
	modules, err := NewStandardLibrary()
	if err != nil {
		t.Fatalf("build runtime standard library: %v", err)
	}

	for _, descriptor := range registry.Descriptors() {
		moduleName, memberName, found := strings.Cut(descriptor.Name, ".")
		if !found {
			t.Errorf("semantic builtin %q has no module separator", descriptor.Name)
			continue
		}
		module, ok := modules[moduleName]
		if !ok {
			t.Errorf("semantic builtin %q: runtime module %q is missing", descriptor.Name, moduleName)
			continue
		}
		value, ok := module.Field(memberName)
		if !ok {
			t.Errorf("semantic builtin %q: runtime member is missing", descriptor.Name)
			continue
		}
		if value.Kind() != KindFunction {
			t.Errorf("semantic builtin %q: runtime member kind = %v, want function", descriptor.Name, value.Kind())
			continue
		}
		callable, ok := value.Function()
		if !ok {
			t.Errorf("semantic builtin %q: runtime callable metadata is missing", descriptor.Name)
			continue
		}
		native, ok := callable.(*NativeFunction)
		if !ok {
			t.Errorf("semantic builtin %q: runtime callable type = %T, want *NativeFunction", descriptor.Name, callable)
			continue
		}
		if descriptor.Signature == nil {
			t.Errorf("semantic builtin %q: semantic signature is missing", descriptor.Name)
			continue
		}
		if descriptor.Category != moduleName {
			t.Errorf("semantic builtin %q: category = %q, runtime module = %q", descriptor.Name, descriptor.Category, moduleName)
		}
		if err := native.validateSignature(); err != nil {
			t.Errorf("semantic builtin %q: invalid runtime signature: %v", descriptor.Name, err)
			continue
		}
		runtimeSignature := native.FunctionType()
		if runtimeSignature.Kind != semantic.TypeFunction {
			t.Errorf("semantic builtin %q: runtime signature kind = %v, want function", descriptor.Name, runtimeSignature.Kind)
			continue
		}
		if len(runtimeSignature.Parameters) != len(descriptor.Signature.Parameters) {
			t.Errorf("semantic builtin %q: runtime parameter count = %d, semantic parameter count = %d", descriptor.Name, len(runtimeSignature.Parameters), len(descriptor.Signature.Parameters))
			continue
		}
		if comparable, matches := compareBuiltinTypeWithBindings(*descriptor.Signature, runtimeSignature); comparable && !matches {
			t.Errorf("semantic builtin %q: runtime signature=%s, semantic signature=%s",
				descriptor.Name, runtimeSignature.String(), descriptor.Signature.String())
		}
	}
}
