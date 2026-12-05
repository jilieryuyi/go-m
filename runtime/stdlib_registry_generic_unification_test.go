package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

type builtinTypePair struct {
	left, right *semantic.Type
}

type builtinTypeVariableKey struct {
	side byte
	name string
}

// compareBuiltinTypeWithBindings compares one complete type graph while
// sharing generic-variable bindings across every nested occurrence.
func compareBuiltinTypeWithBindings(expected, actual semantic.Type) (bool, bool) {
	bindings := make(map[builtinTypeVariableKey]semantic.Type)
	active := make(map[builtinTypePair]bool)
	return compareBuiltinTypeNode(&expected, &actual, bindings, active)
}

func compareBuiltinTypeNode(expected, actual *semantic.Type, bindings map[builtinTypeVariableKey]semantic.Type, active map[builtinTypePair]bool) (bool, bool) {
	if expected == nil || actual == nil {
		return true, expected == nil && actual == nil
	}
	pair := builtinTypePair{expected, actual}
	if active[pair] {
		return false, true
	}
	active[pair] = true
	defer delete(active, pair)

	if expected.Kind == semantic.TypeUnknown || actual.Kind == semantic.TypeUnknown {
		return false, true
	}
	if expected.Kind == semantic.TypeVariable {
		if actual.Kind == semantic.TypeVariable && expected.Name == actual.Name {
			return false, true
		}
		if bound, ok := bindings[builtinTypeVariableKey{side: 0, name: expected.Name}]; ok {
			return compareBuiltinTypeNode(&bound, actual, bindings, active)
		}
		if builtinTypeContainsVariable(actual, expected.Name, make(map[*semantic.Type]bool)) {
			return true, false
		}
		bindings[builtinTypeVariableKey{side: 0, name: expected.Name}] = *actual
		return true, true
	}
	if actual.Kind == semantic.TypeVariable {
		if bound, ok := bindings[builtinTypeVariableKey{side: 1, name: actual.Name}]; ok {
			return compareBuiltinTypeNode(expected, &bound, bindings, active)
		}
		if builtinTypeContainsVariable(expected, actual.Name, make(map[*semantic.Type]bool)) {
			return true, false
		}
		bindings[builtinTypeVariableKey{side: 1, name: actual.Name}] = *expected
		return true, true
	}
	if expected.Kind != actual.Kind {
		return true, false
	}
	merge := func(c1, m1, c2, m2 bool) (bool, bool) { return c1 || c2, m1 && m2 }
	switch expected.Kind {
	case semantic.TypePrimitive:
		return true, expected.Name == actual.Name
	case semantic.TypeAny, semantic.TypeNull, semantic.TypeNever:
		return true, true
	case semantic.TypeNullable, semantic.TypeList:
		return compareBuiltinTypeNode(expected.Item, actual.Item, bindings, active)
	case semantic.TypeTable:
		return compareBuiltinTypeNode(expected.Row, actual.Row, bindings, active)
	case semantic.TypeRecord:
		if expected.Open != actual.Open || len(expected.Fields) != len(actual.Fields) { return true, false }
		right := make(map[string]*semantic.TypeField, len(actual.Fields))
		for i := range actual.Fields { right[actual.Fields[i].Name] = &actual.Fields[i] }
		comparable, matches := false, true
		for i := range expected.Fields {
			left := &expected.Fields[i]
			other, ok := right[left.Name]
			if !ok || left.Optional != other.Optional { return true, false }
			c, m := compareBuiltinTypeNode(&left.Type, &other.Type, bindings, active)
			comparable, matches = merge(comparable, matches, c, m)
		}
		return comparable, matches
	case semantic.TypeFunction:
		if len(expected.Parameters) != len(actual.Parameters) { return true, false }
		comparable, matches := false, true
		for i := range expected.Parameters {
			left, right := &expected.Parameters[i], &actual.Parameters[i]
			if left.Name != right.Name || left.Optional != right.Optional { return true, false }
			c, m := compareBuiltinTypeNode(&left.Type, &right.Type, bindings, active)
			comparable, matches = merge(comparable, matches, c, m)
		}
		c, m := compareBuiltinTypeNode(expected.Return, actual.Return, bindings, active)
		return merge(comparable, matches, c, m)
	default:
		return true, false
	}
}

func TestBuiltinTypeComparisonUsesConsistentGenericBindings(t *testing.T) {
	primitive := func(name string) semantic.Type { return semantic.Type{Kind: semantic.TypePrimitive, Name: name} }
	variable := func(name string) semantic.Type { return semantic.Type{Kind: semantic.TypeVariable, Name: name} }
	list := func(item semantic.Type) semantic.Type { return semantic.Type{Kind: semantic.TypeList, Item: &item} }
	function := func(parameters []semantic.FunctionTypeParameter, result semantic.Type) semantic.Type {
		return semantic.Type{Kind: semantic.TypeFunction, Parameters: parameters, Return: &result}
	}
	tests := []struct {
		name string
		left, right semantic.Type
		wantComparable, wantMatch bool
	}{
		{
			name: "same variable binds consistently across parameters and return",
			left: function([]semantic.FunctionTypeParameter{{Name:"x", Type:variable("T")}, {Name:"y", Type:list(variable("T"))}}, variable("T")),
			right: function([]semantic.FunctionTypeParameter{{Name:"x", Type:primitive("number")}, {Name:"y", Type:list(primitive("number"))}}, primitive("number")),
			wantComparable:true, wantMatch:true,
		},
		{
			name: "conflicting binding is rejected",
			left: function([]semantic.FunctionTypeParameter{{Name:"x", Type:variable("T")}, {Name:"y", Type:list(variable("T"))}}, variable("T")),
			right: function([]semantic.FunctionTypeParameter{{Name:"x", Type:primitive("number")}, {Name:"y", Type:list(primitive("text"))}}, primitive("number")),
			wantComparable:true, wantMatch:false,
		},
		{
			name: "independent variables bind independently",
			left: function([]semantic.FunctionTypeParameter{{Name:"x", Type:variable("T")}, {Name:"y", Type:variable("U")}}, variable("T")),
			right: function([]semantic.FunctionTypeParameter{{Name:"x", Type:primitive("number")}, {Name:"y", Type:primitive("text")}}, primitive("number")),
			wantComparable:true, wantMatch:true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			comparable, matches := compareBuiltinTypeWithBindings(test.left, test.right)
			if comparable != test.wantComparable || matches != test.wantMatch {
				t.Fatalf("comparison = (%t, %t), want (%t, %t)", comparable, matches, test.wantComparable, test.wantMatch)
			}
		})
	}
}


// builtinTypeContainsVariable performs an occurs-check over a possibly
// recursive type graph. The visited set prevents cycles from recursing forever.
func builtinTypeContainsVariable(node *semantic.Type, name string, visited map[*semantic.Type]bool) bool {
	if node == nil || visited[node] {
		return false
	}
	visited[node] = true
	if node.Kind == semantic.TypeVariable {
		return node.Name == name
	}
	if builtinTypeContainsVariable(node.Item, name, visited) ||
		builtinTypeContainsVariable(node.Row, name, visited) ||
		builtinTypeContainsVariable(node.Return, name, visited) {
		return true
	}
	for i := range node.Fields {
		if builtinTypeContainsVariable(&node.Fields[i].Type, name, visited) {
			return true
		}
	}
	for i := range node.Parameters {
		if builtinTypeContainsVariable(&node.Parameters[i].Type, name, visited) {
			return true
		}
	}
	return false
}

func TestBuiltinTypeComparisonRejectsInfiniteGenericBindings(t *testing.T) {
	variable := semantic.Type{Kind: semantic.TypeVariable, Name: "T"}
	infinite := semantic.Type{Kind: semantic.TypeList, Item: &variable}
	comparable, matches := compareBuiltinTypeWithBindings(variable, infinite)
	if !comparable || matches {
		t.Fatalf("infinite generic binding comparison = (%t, %t), want (true, false)", comparable, matches)
	}
}


func TestBuiltinTypeComparisonKeepsGenericNamespacesSeparate(t *testing.T) {
	primitive := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	leftT := semantic.Type{Kind: semantic.TypeVariable, Name: "T"}
	leftU := semantic.Type{Kind: semantic.TypeVariable, Name: "U"}
	rightT := semantic.Type{Kind: semantic.TypeVariable, Name: "T"}
	rightU := semantic.Type{Kind: semantic.TypeVariable, Name: "U"}
	left := semantic.Type{Kind: semantic.TypeFunction,
		Parameters: []semantic.FunctionTypeParameter{
			{Name:"a", Type:leftT},
			{Name:"b", Type:leftU},
		},
		Return: &leftT,
	}
	right := semantic.Type{Kind: semantic.TypeFunction,
		Parameters: []semantic.FunctionTypeParameter{
			{Name:"a", Type:rightU},
			{Name:"b", Type:primitive},
		},
		Return: &rightU,
	}
	comparable, matches := compareBuiltinTypeWithBindings(left, right)
	if !comparable || !matches {
		t.Fatalf("side-qualified generic comparison = (%t, %t), want (true, true)", comparable, matches)
	}
}
