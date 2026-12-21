package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

type builtinTypeVariableKey struct {
	side byte
	name string
}

type builtinTypeTerm struct {
	node *semantic.Type
	side byte
}

type builtinTypeTermPair struct {
	left, right builtinTypeTerm
}

type builtinTypeVisit struct {
	key  builtinTypeVariableKey
	term builtinTypeTerm
}

// compareBuiltinTypeWithBindings compares complete type graphs while sharing
// substitutions across the signature. Variables are identified by both name
// and declaration side; equal spelling on opposite sides does not imply identity.
func compareBuiltinTypeWithBindings(expected, actual semantic.Type) (bool, bool) {
	bindings := make(map[builtinTypeVariableKey]builtinTypeTerm)
	active := make(map[builtinTypeTermPair]bool)
	return compareBuiltinTypeTerms(
		builtinTypeTerm{node: &expected, side: 0},
		builtinTypeTerm{node: &actual, side: 1},
		bindings, active,
	)
}

func compareBuiltinTypeTerms(left, right builtinTypeTerm, bindings map[builtinTypeVariableKey]builtinTypeTerm, active map[builtinTypeTermPair]bool) (bool, bool) {
	if left.node == nil || right.node == nil {
		return true, left.node == nil && right.node == nil
	}
	if left.node.Kind == semantic.TypeUnknown || right.node.Kind == semantic.TypeUnknown {
		return false, true
	}

	pair := builtinTypeTermPair{left: left, right: right}
	if active[pair] {
		return false, true
	}
	active[pair] = true
	defer delete(active, pair)

	if left.node.Kind == semantic.TypeVariable {
		return bindBuiltinTypeVariable(left, right, bindings, active)
	}
	if right.node.Kind == semantic.TypeVariable {
		return bindBuiltinTypeVariable(right, left, bindings, active)
	}

	if left.node.Kind != right.node.Kind {
		return true, false
	}
	merge := func(c1, m1, c2, m2 bool) (bool, bool) { return c1 || c2, m1 && m2 }
	compare := func(a, b *semantic.Type) (bool, bool) {
		return compareBuiltinTypeTerms(
			builtinTypeTerm{node: a, side: left.side},
			builtinTypeTerm{node: b, side: right.side},
			bindings, active,
		)
	}

	switch left.node.Kind {
	case semantic.TypePrimitive:
		return true, left.node.Name == right.node.Name
	case semantic.TypeAny, semantic.TypeNull, semantic.TypeNever:
		return true, true
	case semantic.TypeNullable, semantic.TypeList:
		return compare(left.node.Item, right.node.Item)
	case semantic.TypeTable:
		return compare(left.node.Row, right.node.Row)
	case semantic.TypeRecord:
		if left.node.Open != right.node.Open || len(left.node.Fields) != len(right.node.Fields) {
			return true, false
		}
		rightFields := make(map[string]*semantic.TypeField, len(right.node.Fields))
		for i := range right.node.Fields {
			field := &right.node.Fields[i]
			if _, duplicate := rightFields[field.Name]; duplicate {
				return true, false
			}
			rightFields[field.Name] = field
		}
		leftNames := make(map[string]struct{}, len(left.node.Fields))
		for i := range left.node.Fields {
			name := left.node.Fields[i].Name
			if _, duplicate := leftNames[name]; duplicate {
				return true, false
			}
			leftNames[name] = struct{}{}
		}
		comparable, matches := false, true
		for i := range left.node.Fields {
			field := &left.node.Fields[i]
			other, ok := rightFields[field.Name]
			if !ok || field.Optional != other.Optional {
				return true, false
			}
			c, m := compare(&field.Type, &other.Type)
			comparable, matches = merge(comparable, matches, c, m)
		}
		return comparable, matches
	case semantic.TypeFunction:
		if len(left.node.Parameters) != len(right.node.Parameters) {
			return true, false
		}
		comparable, matches := false, true
		for i := range left.node.Parameters {
			a, b := &left.node.Parameters[i], &right.node.Parameters[i]
			if a.Name != b.Name || a.Optional != b.Optional {
				return true, false
			}
			c, m := compare(&a.Type, &b.Type)
			comparable, matches = merge(comparable, matches, c, m)
		}
		c, m := compare(left.node.Return, right.node.Return)
		return merge(comparable, matches, c, m)
	default:
		return true, false
	}
}

func bindBuiltinTypeVariable(variable, value builtinTypeTerm, bindings map[builtinTypeVariableKey]builtinTypeTerm, active map[builtinTypeTermPair]bool) (bool, bool) {
	key := builtinTypeVariableKey{side: variable.side, name: variable.node.Name}
	if bound, ok := bindings[key]; ok {
		return compareBuiltinTypeTerms(bound, value, bindings, active)
	}
	if value.node != nil && value.node.Kind == semantic.TypeVariable {
		valueKey := builtinTypeVariableKey{side: value.side, name: value.node.Name}
		if key == valueKey {
			return false, true
		}
		if builtinTypeTermContainsVariable(value, key, bindings, make(map[builtinTypeVisit]bool)) {
			return true, false
		}
		bindings[key] = value
		return false, true
	}
	if builtinTypeTermContainsVariable(value, key, bindings, make(map[builtinTypeVisit]bool)) {
		return true, false
	}
	bindings[key] = value
	return true, true
}

// builtinTypeTermContainsVariable performs a side-aware occurs-check after
// following existing substitutions. It also tolerates recursive type graphs.
func builtinTypeTermContainsVariable(term builtinTypeTerm, target builtinTypeVariableKey, bindings map[builtinTypeVariableKey]builtinTypeTerm, visited map[builtinTypeVisit]bool) bool {
	if term.node == nil {
		return false
	}
	if term.node.Kind == semantic.TypeVariable {
		key := builtinTypeVariableKey{side: term.side, name: term.node.Name}
		if key == target {
			return true
		}
		if visited[builtinTypeVisit{key: key}] {
			return false
		}
		visited[builtinTypeVisit{key: key}] = true
		if bound, ok := bindings[key]; ok {
			return builtinTypeTermContainsVariable(bound, target, bindings, visited)
		}
		return false
	}
	visit := builtinTypeVisit{term: term}
	if visited[visit] {
		return false
	}
	visited[visit] = true
	child := func(node *semantic.Type) bool {
		return builtinTypeTermContainsVariable(builtinTypeTerm{node: node, side: term.side}, target, bindings, visited)
	}
	if child(term.node.Item) || child(term.node.Row) || child(term.node.Return) {
		return true
	}
	for i := range term.node.Fields {
		if child(&term.node.Fields[i].Type) {
			return true
		}
	}
	for i := range term.node.Parameters {
		if child(&term.node.Parameters[i].Type) {
			return true
		}
	}
	return false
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

func TestBuiltinTypeComparisonRejectsInfiniteGenericBindings(t *testing.T) {
	leftT := semantic.Type{Kind: semantic.TypeVariable, Name: "T"}
	rightU := semantic.Type{Kind: semantic.TypeVariable, Name: "U"}
	leftListT := semantic.Type{Kind: semantic.TypeList, Item: &leftT}
	left := semantic.Type{Kind: semantic.TypeFunction,
		Parameters: []semantic.FunctionTypeParameter{{Name: "x", Type: leftListT}},
		Return:     &leftT,
	}
	right := semantic.Type{Kind: semantic.TypeFunction,
		Parameters: []semantic.FunctionTypeParameter{{Name: "x", Type: rightU}},
		Return:     &rightU,
	}
	comparable, matches := compareBuiltinTypeWithBindings(left, right)
	if !comparable || matches {
		t.Fatalf("infinite generic binding comparison = (%t, %t), want (true, false)", comparable, matches)
	}
}

func TestBuiltinTypeComparisonKeepsGenericNamespacesSeparate(t *testing.T) {
	primitive := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	leftT := semantic.Type{Kind: semantic.TypeVariable, Name: "T"}
	leftU := semantic.Type{Kind: semantic.TypeVariable, Name: "U"}
	rightU := semantic.Type{Kind: semantic.TypeVariable, Name: "U"}
	left := semantic.Type{Kind: semantic.TypeFunction,
		Parameters: []semantic.FunctionTypeParameter{{Name:"a", Type:leftT}, {Name:"b", Type:leftU}},
		Return: &leftT,
	}
	right := semantic.Type{Kind: semantic.TypeFunction,
		Parameters: []semantic.FunctionTypeParameter{{Name:"a", Type:rightU}, {Name:"b", Type:primitive}},
		Return: &rightU,
	}
	comparable, matches := compareBuiltinTypeWithBindings(left, right)
	if !comparable || !matches {
		t.Fatalf("side-qualified generic comparison = (%t, %t), want (true, true)", comparable, matches)
	}
}

func TestBuiltinTypeComparisonAllowsSameSpellingAcrossSides(t *testing.T) {
	leftT := semantic.Type{Kind: semantic.TypeVariable, Name: "T"}
	rightT := semantic.Type{Kind: semantic.TypeVariable, Name: "T"}
	left := semantic.Type{Kind: semantic.TypeList, Item: &leftT}
	right := semantic.Type{Kind: semantic.TypeList, Item: &rightT}
	comparable, matches := compareBuiltinTypeWithBindings(left, right)
	if comparable || !matches {
		t.Fatalf("same-spelling cross-side variables = (%t, %t), want (false, true)", comparable, true)
	}
}

func TestBuiltinTypeComparisonOccursCheckIsSideAware(t *testing.T) {
	leftT := semantic.Type{Kind: semantic.TypeVariable, Name: "T"}
	rightT := semantic.Type{Kind: semantic.TypeVariable, Name: "T"}
	rightList := semantic.Type{Kind: semantic.TypeList, Item: &rightT}
	left := semantic.Type{Kind: semantic.TypeFunction,
		Parameters: []semantic.FunctionTypeParameter{{Name:"x", Type:leftT}},
		Return: &leftT,
	}
	right := semantic.Type{Kind: semantic.TypeFunction,
		Parameters: []semantic.FunctionTypeParameter{{Name:"x", Type:rightList}},
		Return: &rightList,
	}
	comparable, matches := compareBuiltinTypeWithBindings(left, right)
	if !comparable || !matches {
		t.Fatalf("side-aware occurs-check = (%t, %t), want (true, true)", comparable, true)
	}
}

func TestBuiltinTypeComparisonRejectsIndirectInfiniteBindings(t *testing.T) {
	leftT := semantic.Type{Kind: semantic.TypeVariable, Name: "T"}
	leftU := semantic.Type{Kind: semantic.TypeVariable, Name: "U"}
	rightU := semantic.Type{Kind: semantic.TypeVariable, Name: "U"}
	rightListU := semantic.Type{Kind: semantic.TypeList, Item: &rightU}
	left := semantic.Type{Kind: semantic.TypeFunction,
		Parameters: []semantic.FunctionTypeParameter{{Name:"a", Type:leftT}, {Name:"b", Type:leftU}},
		Return: &leftU,
	}
	right := semantic.Type{Kind: semantic.TypeFunction,
		Parameters: []semantic.FunctionTypeParameter{{Name:"a", Type:rightU}, {Name:"b", Type:rightListU}},
		Return: &rightU,
	}
	comparable, matches := compareBuiltinTypeWithBindings(left, right)
	if !comparable || matches {
		t.Fatalf("indirect infinite binding = (%t, %t), want (true, false)", comparable, false)
	}
}


func TestBuiltinTypeComparisonTerminatesOnRecursiveTypeGraphs(t *testing.T) {
	left := semantic.Type{Kind: semantic.TypeList}
	right := semantic.Type{Kind: semantic.TypeList}
	left.Item = &left
	right.Item = &right

	comparable, matches := compareBuiltinTypeWithBindings(left, right)
	if comparable || !matches {
		t.Fatalf("recursive graph comparison = (%t, %t), want (false, true)", comparable, true)
	}
}


func TestBuiltinTypeComparisonResolvesGenericAliasChains(t *testing.T) {
	variable := func(name string) semantic.Type {
		return semantic.Type{Kind: semantic.TypeVariable, Name: name}
	}
	primitive := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}

	leftT, leftU := variable("T"), variable("U")
	rightU := variable("U")
	left := semantic.Type{Kind: semantic.TypeFunction,
		Parameters: []semantic.FunctionTypeParameter{
			{Name: "first", Type: leftT},
			{Name: "second", Type: leftU},
			{Name: "resolve-alias", Type: leftT},
			{Name: "resolve-value", Type: leftU},
		},
		Return: &leftU,
	}
	right := semantic.Type{Kind: semantic.TypeFunction,
		Parameters: []semantic.FunctionTypeParameter{
			{Name: "first", Type: rightU},
			{Name: "second", Type: primitive},
			{Name: "resolve-alias", Type: primitive},
			{Name: "resolve-value", Type: primitive},
		},
		Return: &primitive,
	}

	comparable, matches := compareBuiltinTypeWithBindings(left, right)
	if !comparable || !matches {
		t.Fatalf("generic alias chain = (%t, %t), want (true, true)", comparable, true)
	}
}

func TestBuiltinTypeComparisonResolvesBindingsFromEitherSide(t *testing.T) {
	variable := semantic.Type{Kind: semantic.TypeVariable, Name: "T"}
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	text := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}

	left := semantic.Type{Kind: semantic.TypeFunction,
		Parameters: []semantic.FunctionTypeParameter{
			{Name: "bind", Type: variable},
			{Name: "resolve", Type: number},
		},
		Return: &number,
	}
	rightVariable := semantic.Type{Kind: semantic.TypeVariable, Name: "U"}
	right := semantic.Type{Kind: semantic.TypeFunction,
		Parameters: []semantic.FunctionTypeParameter{
			{Name: "bind", Type: number},
			{Name: "resolve", Type: rightVariable},
		},
		Return: &text,
	}

	comparable, matches := compareBuiltinTypeWithBindings(left, right)
	if !comparable || matches {
		t.Fatalf("opposite-side binding conflict = (%t, %t), want (true, false)", comparable, false)
	}
}

func TestBuiltinTypeComparisonAllowsUnresolvedVariableAliases(t *testing.T) {
	leftVariable := semantic.Type{Kind: semantic.TypeVariable, Name: "T"}
	rightVariable := semantic.Type{Kind: semantic.TypeVariable, Name: "U"}
	left := semantic.Type{Kind: semantic.TypeFunction,
		Parameters: []semantic.FunctionTypeParameter{{Name: "x", Type: leftVariable}},
		Return: &leftVariable,
	}
	right := semantic.Type{Kind: semantic.TypeFunction,
		Parameters: []semantic.FunctionTypeParameter{{Name: "x", Type: rightVariable}},
		Return: &rightVariable,
	}

	comparable, matches := compareBuiltinTypeWithBindings(left, right)
	if comparable || !matches {
		t.Fatalf("unresolved alias = (%t, %t), want (false, true)", comparable, true)
	}
}


func TestBuiltinTypeComparisonRejectsCyclicGenericAliasSubstitutions(t *testing.T) {
	leftT := semantic.Type{Kind: semantic.TypeVariable, Name: "T"}
	rightU := semantic.Type{Kind: semantic.TypeVariable, Name: "U"}
	leftListT := semantic.Type{Kind: semantic.TypeList, Item: &leftT}
	left := semantic.Type{Kind: semantic.TypeFunction,
		Parameters: []semantic.FunctionTypeParameter{
			{Name: "bind-forward", Type: leftT},
			{Name: "create-cycle", Type: leftListT},
		},
		Return: &leftT,
	}
	right := semantic.Type{Kind: semantic.TypeFunction,
		Parameters: []semantic.FunctionTypeParameter{
			{Name: "bind-forward", Type: rightU},
			{Name: "create-cycle", Type: rightU},
		},
		Return: &rightU,
	}

	comparable, matches := compareBuiltinTypeWithBindings(left, right)
	if !comparable || matches {
		t.Fatalf("cyclic generic alias substitution = (%t, %t), want (true, false)", comparable, false)
	}
}


func TestBuiltinTypeComparisonRejectsDuplicateRecordFields(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	left := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
		{Name: "x", Type: number},
		{Name: "x", Type: number},
	}}
	right := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
		{Name: "x", Type: number},
		{Name: "y", Type: number},
	}}
	comparable, matches := compareBuiltinTypeWithBindings(left, right)
	if !comparable || matches {
		t.Fatalf("duplicate record fields = (%t, %t), want (true, false)", comparable, false)
	}

	duplicateRight := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
		{Name: "x", Type: number},
		{Name: "x", Type: textType},
	}}
	comparable, matches = compareBuiltinTypeWithBindings(left, duplicateRight)
	if !comparable || matches {
		t.Fatalf("duplicate fields on both sides = (%t, %t), want (true, false)", comparable, false)
	}
}
