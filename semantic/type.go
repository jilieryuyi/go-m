package semantic

import (
	"fmt"
	"strings"

	"github.com/jilieryuyi/go-m/ast"
)

// TypeKind is the normalized semantic category of an M type.
type TypeKind uint8

const (
	TypeUnknown TypeKind = iota
	TypeAny
	TypeNull
	TypePrimitive
	TypeNullable
	TypeList
	TypeRecord
	TypeFunction
	TypeTable
	TypeVariable
	TypeNever
)

// Type is an immutable-by-convention normalized type description.
// Name is used by primitive types; Item by nullable/list types; Fields by
// records; Parameters and Return by function types; Row by table types.
type Type struct {
	Kind       TypeKind
	Name       string
	Item       *Type
	Fields     []TypeField
	Open       bool
	Parameters []FunctionTypeParameter
	Return     *Type
	Row        *Type
}

// TypeField describes a record field. Optional fields may be absent.
type TypeField struct {
	Name     string
	Type     Type
	Optional bool
}

// FunctionTypeParameter describes one function parameter.
type FunctionTypeParameter struct {
	Name     string
	Type     Type
	Optional bool
}

func primitive(name string) Type { return Type{Kind: TypePrimitive, Name: name} }

// UnknownType is used when the source type cannot yet be determined.
func UnknownType() Type { return Type{Kind: TypeUnknown} }

// AnyType represents the M any type.
func AnyType() Type { return Type{Kind: TypeAny} }

// NeverType represents the uninhabited type (the bottom of the type lattice).
func NeverType() Type { return Type{Kind: TypeNever} }

// NullableType returns the canonical nullable form of an M type. Any and
// unknown already include every value in their respective domains; null and
// never both canonicalize to null when widened. Nested nullable wrappers are flattened.
func NullableType(inner Type) Type {
	switch inner.Kind {
	case TypeAny, TypeUnknown:
		return inner
	case TypeNull, TypeNever:
		return Type{Kind: TypeNull}
	case TypeNullable:
		if inner.Item == nil {
			return UnknownType()
		}
		return NullableType(*inner.Item)
	default:
		return Type{Kind: TypeNullable, Item: typePointer(inner)}
	}
}

// TypeFromAST converts the currently represented AST type grammar to a
// normalized semantic type. Expression-backed types remain unknown until
// expression type evaluation is implemented.
func TypeFromAST(source ast.TypeExpr) Type {
	switch node := source.(type) {
	case nil:
		return UnknownType()
	case *ast.PrimitiveType:
		if node == nil {
			return UnknownType()
		}
		name := strings.ToLower(node.Name)
		if name == "any" { return AnyType() }
		if name == "null" { return Type{Kind: TypeNull} }
		return Type{Kind: TypePrimitive, Name: name}
	case *ast.NullableType:
		if node == nil {
			return UnknownType()
		}
		return NullableType(TypeFromAST(node.Inner))
	case *ast.ListType:
		if node == nil {
			return UnknownType()
		}
		item := TypeFromAST(node.Item)
		return Type{Kind: TypeList, Item: typePointer(item)}
	case *ast.RecordType:
		if node == nil {
			return UnknownType()
		}
		fields := make([]TypeField, 0, len(node.Fields))
		for _, field := range node.Fields {
			if field == nil || field.Name == nil { continue }
			fields = append(fields, TypeField{Name: field.Name.Name, Type: TypeFromAST(field.Type), Optional: field.Optional})
		}
		return Type{Kind: TypeRecord, Fields: fields, Open: node.Open}
	case *ast.FunctionType:
		if node == nil {
			return UnknownType()
		}
		parameters := make([]FunctionTypeParameter, 0, len(node.Parameters))
		for _, parameter := range node.Parameters {
			if parameter == nil { continue }
			name := ""
			if parameter.Name != nil { name = parameter.Name.Name }
			parameterType := TypeFromAST(parameter.Type)
			// In M, optional function parameters are implicitly nullable.
			if parameter.Optional {
				parameterType = NullableType(parameterType)
			}
			parameters = append(parameters, FunctionTypeParameter{Name: name, Type: parameterType, Optional: parameter.Optional})
		}
		result := TypeFromAST(node.Return)
		return Type{Kind: TypeFunction, Parameters: parameters, Return: typePointer(result)}
	case *ast.TableType:
		if node == nil {
			return UnknownType()
		}
		row := TypeFromAST(node.Row)
		return Type{Kind: TypeTable, Row: typePointer(row)}
	case *ast.TypeFromExpression:
		return UnknownType()
	default:
		return UnknownType()
	}
}

func typePointer(value Type) *Type { return &value }

// effectiveFunctionParameterType returns the complete argument domain of a
// function parameter. M optional parameters implicitly include null even when
// the underlying declared type is non-nullable.
func effectiveFunctionParameterType(parameter FunctionTypeParameter) Type {
	if parameter.Optional {
		return NullableType(parameter.Type)
	}
	return parameter.Type
}


// SubstituteType replaces generic variables throughout a semantic type tree.
// The operation is simultaneous: a replacement type is cloned as supplied
// and is not recursively rewritten by other entries in the same substitution.
func SubstituteType(source Type, substitution map[string]Type) Type {
	return substituteTypeGraphValue(source, substitution, make(map[*Type]*Type))
}

// substituteTypeGraphPointer memoizes pointer nodes before descending. This
// preserves shared subgraphs and terminates on recursive structural types.
func substituteTypeGraphPointer(source *Type, substitution map[string]Type, pointers map[*Type]*Type) *Type {
	if source == nil {
		return nil
	}
	if existing, ok := pointers[source]; ok {
		return existing
	}
	clone := new(Type)
	pointers[source] = clone
	*clone = substituteTypeGraphValue(*source, substitution, pointers)
	return clone
}

func substituteTypeGraphValue(source Type, substitution map[string]Type, pointers map[*Type]*Type) Type {
	if source.Kind == TypeVariable {
		if replacement, exists := substitution[source.Name]; exists {
			// Substitution is simultaneous: replacement graphs are copied as-is
			// and are not rewritten by other entries in the substitution map.
			return cloneTypeGraph(replacement)
		}
		return cloneTypeGraph(source)
	}
	result := source
	result.Item = substituteTypeGraphPointer(source.Item, substitution, pointers)
	result.Row = substituteTypeGraphPointer(source.Row, substitution, pointers)
	result.Return = substituteTypeGraphPointer(source.Return, substitution, pointers)
	if source.Fields != nil {
		result.Fields = make([]TypeField, len(source.Fields))
		for index, field := range source.Fields {
			result.Fields[index] = TypeField{
				Name: field.Name,
				Type: substituteTypeGraphValue(field.Type, substitution, pointers),
				Optional: field.Optional,
			}
		}
	}
	if source.Parameters != nil {
		result.Parameters = make([]FunctionTypeParameter, len(source.Parameters))
		for index, parameter := range source.Parameters {
			result.Parameters[index] = FunctionTypeParameter{
				Name: parameter.Name,
				Type: substituteTypeGraphValue(parameter.Type, substitution, pointers),
				Optional: parameter.Optional,
			}
		}
	}
	return result
}

// InstantiateGenericType applies a generic substitution to a complete type
// signature and returns a detached instantiated type.
func InstantiateGenericType(signature Type, substitution map[string]Type) Type {
	return SubstituteType(signature, substitution)
}

// IsAssignable reports whether a value of source type can be assigned to a
// location accepting target type. Recursive structural types are compared
// coinductively: revisiting an active source/target node pair closes that
// comparison branch instead of recursing forever.
func IsAssignable(source, target Type) bool {
	return isAssignableGraph(&source, &target, make(map[typePair]bool))
}

type typePair struct {
	source *Type
	target *Type
}

func isAssignableGraph(source, target *Type, active map[typePair]bool) bool {
	if source == nil || target == nil { return source == target }
	pair := typePair{source: source, target: target}
	if active[pair] { return true }
	active[pair] = true
	defer delete(active, pair)

	s, t := *source, *target
	if s.Kind == TypeUnknown || t.Kind == TypeUnknown { return true }
	if s.Kind == TypeNever { return true }
	if t.Kind == TypeNever { return false }
	if s.Kind == TypeVariable || t.Kind == TypeVariable {
		return s.Kind == TypeVariable && t.Kind == TypeVariable && s.Name == t.Name
	}
	if t.Kind == TypeAny || s.Kind == TypeAny { return true }
	if s.Kind == TypeNull { return t.Kind == TypeNull || t.Kind == TypeNullable }
	if t.Kind == TypeNullable {
		if s.Kind == TypeNull { return true }
		if t.Item == nil { return true }
		if s.Kind == TypeNullable {
			if s.Item == nil { return true }
			return isAssignableGraph(s.Item, t.Item, active)
		}
		return isAssignableGraph(source, t.Item, active)
	}
	if s.Kind == TypeNullable { return false }
	if s.Kind != t.Kind { return false }

	switch s.Kind {
	case TypePrimitive:
		return s.Name == t.Name
	case TypeList:
		return isAssignableGraph(s.Item, t.Item, active)
	case TypeRecord:
		return recordAssignableGraph(s, t, active)
	case TypeTable:
		return isAssignableGraph(s.Row, t.Row, active)
	case TypeFunction:
		return functionAssignableGraph(s, t, active)
	default:
		return s.Kind == t.Kind
	}
}

func recordAssignableGraph(source, target Type, active map[typePair]bool) bool {
	sourceFields := make(map[string]*TypeField, len(source.Fields))
	for index := range source.Fields {
		field := &source.Fields[index]
		if _, duplicate := sourceFields[field.Name]; duplicate {
			return false
		}
		sourceFields[field.Name] = field
	}
	targetNamesSeen := make(map[string]struct{}, len(target.Fields))
	for index := range target.Fields {
		expected := &target.Fields[index]
		if _, duplicate := targetNamesSeen[expected.Name]; duplicate {
			return false
		}
		targetNamesSeen[expected.Name] = struct{}{}
		actual, exists := sourceFields[expected.Name]
		if !exists {
			if expected.Optional { continue }
			return false
		}
		if !expected.Optional && actual.Optional { return false }
		if !isAssignableGraph(&actual.Type, &expected.Type, active) { return false }
	}
	if source.Open && !target.Open { return false }
	if !target.Open {
		targetNames := make(map[string]struct{}, len(target.Fields))
		for _, field := range target.Fields { targetNames[field.Name] = struct{}{} }
		for _, field := range source.Fields {
			if _, known := targetNames[field.Name]; !known { return false }
		}
	}
	return true
}

// Function parameter types are contravariant; return types are covariant.
func functionAssignableGraph(source, target Type, active map[typePair]bool) bool {
	if len(source.Parameters) != len(target.Parameters) { return false }
	for index := range source.Parameters {
		sp, tp := source.Parameters[index], target.Parameters[index]
		if tp.Optional && !sp.Optional { return false }
		// Optionality is checked above; comparing the declared inner
		// domains avoids allocating fresh nullable wrappers on recursive edges.
		if !functionParameterDomainAssignableGraph(&target.Parameters[index].Type, &source.Parameters[index].Type, active) { return false }
	}
	if source.Return == nil || target.Return == nil {
		return source.Return == nil && target.Return == nil || source.Return == nil && target.Return.Kind == TypeUnknown || target.Return == nil && source.Return.Kind == TypeUnknown
	}
	return functionReturnTypeAssignableGraph(source.Return, target.Return, active)
}

func functionParameterDomainAssignableGraph(targetArgument, sourceParameter *Type, active map[typePair]bool) bool {
	if targetArgument == nil || sourceParameter == nil { return targetArgument == sourceParameter }
	if targetArgument.Kind == TypeUnknown || sourceParameter.Kind == TypeUnknown { return true }
	if targetArgument.Kind == TypeAny { return sourceParameter.Kind == TypeAny }
	if sourceParameter.Kind == TypeAny { return true }
	return isAssignableGraph(targetArgument, sourceParameter, active)
}

func functionReturnTypeAssignableGraph(sourceResult, targetResult *Type, active map[typePair]bool) bool {
	if sourceResult == nil || targetResult == nil {
		return sourceResult == nil && targetResult == nil || sourceResult == nil && targetResult.Kind == TypeUnknown || targetResult == nil && sourceResult.Kind == TypeUnknown
	}
	if sourceResult.Kind == TypeUnknown || targetResult.Kind == TypeUnknown { return true }
	if targetResult.Kind == TypeAny { return true }
	if sourceResult.Kind == TypeAny { return targetResult.Kind == TypeAny }
	return isAssignableGraph(sourceResult, targetResult, active)
}

// String returns a stable, human-readable representation for diagnostics.
func (t Type) String() string {
	return typeStringValue(t, make(map[*Type]bool))
}

// typeStringPointer renders a pointer edge while marking only the current
// recursion path. Shared acyclic subgraphs are rendered in full at each use.
func typeStringPointer(t *Type, active map[*Type]bool) string {
	if t == nil { return "unknown" }
	if active[t] { return "<recursive>" }
	active[t] = true
	defer delete(active, t)
	return typeStringValue(*t, active)
}

func typeStringValue(t Type, active map[*Type]bool) string {
	switch t.Kind {
	case TypeUnknown: return "unknown"
	case TypeNever: return "never"
	case TypeVariable: return t.Name
	case TypeAny: return "any"
	case TypeNull: return "null"
	case TypePrimitive: return t.Name
	case TypeNullable:
		if t.Item == nil { return "nullable<unknown>" }
		return typeStringPointer(t.Item, active) + "?"
	case TypeList:
		if t.Item == nil { return "list<unknown>" }
		return "list<" + typeStringPointer(t.Item, active) + ">"
	case TypeRecord:
		parts := make([]string, 0, len(t.Fields))
		for _, field := range t.Fields {
			name := field.Name
			if field.Optional { name = "optional " + name }
			parts = append(parts, name + ": " + typeStringValue(field.Type, active))
		}
		open := ""
		if t.Open { open = ", ..." }
		return "record{" + strings.Join(parts, ", ") + open + "}"
	case TypeTable:
		if t.Row == nil { return "table<unknown>" }
		return "table<" + typeStringPointer(t.Row, active) + ">"
	case TypeFunction:
		parts := make([]string, 0, len(t.Parameters))
		for _, parameter := range t.Parameters {
			name := parameter.Name
			if parameter.Optional { name = "optional " + name }
			parameterType := typeStringValue(effectiveFunctionParameterType(parameter), active)
			parts = append(parts, name + ": " + parameterType)
		}
		result := "unknown"
		if t.Return != nil { result = typeStringPointer(t.Return, active) }
		return "function(" + strings.Join(parts, ", ") + ") as " + result
	default:
		return fmt.Sprintf("type(%d)", t.Kind)
	}
}

// cloneType returns an independent copy of a semantic type graph. Pointer
// nodes are memoized before their children are copied so shared subgraphs stay
// shared and recursive graphs terminate.
func cloneType(source Type) Type {
	return cloneTypeValue(source, make(map[*Type]*Type))
}

func cloneTypePointer(source *Type, memo map[*Type]*Type) *Type {
	if source == nil {
		return nil
	}
	if existing, ok := memo[source]; ok {
		return existing
	}
	cloned := new(Type)
	memo[source] = cloned
	*cloned = cloneTypeValue(*source, memo)
	return cloned
}

func cloneTypeValue(source Type, memo map[*Type]*Type) Type {
	result := source
	result.Item = cloneTypePointer(source.Item, memo)
	result.Row = cloneTypePointer(source.Row, memo)
	result.Return = cloneTypePointer(source.Return, memo)
	if source.Fields != nil {
		result.Fields = make([]TypeField, len(source.Fields))
		for index, field := range source.Fields {
			result.Fields[index] = TypeField{Name: field.Name, Type: cloneTypeValue(field.Type, memo), Optional: field.Optional}
		}
	}
	if source.Parameters != nil {
		result.Parameters = make([]FunctionTypeParameter, len(source.Parameters))
		for index, parameter := range source.Parameters {
			result.Parameters[index] = FunctionTypeParameter{Name: parameter.Name, Type: cloneTypeValue(parameter.Type, memo), Optional: parameter.Optional}
		}
	}
	return result
}

 
// EqualTypes reports structural equality of two normalized type descriptions.
// Unlike IsAssignable, equality does not treat Any, Unknown, or Never as
// wildcards or lattice bounds. Function parameter names are intentionally
// ignored because they do not affect a function's type contract.
func EqualTypes(left, right Type) bool {
	return equalTypeGraph(&left, &right, make(map[typePair]bool))
}

func equalTypeGraph(left, right *Type, active map[typePair]bool) bool {
	if left == nil || right == nil {
		return left == right
	}
	pair := typePair{source: left, target: right}
	if active[pair] {
		return true
	}
	active[pair] = true
	defer delete(active, pair)

	l, r := *left, *right
	if l.Kind != r.Kind || l.Name != r.Name || l.Open != r.Open {
		return false
	}
	if !equalTypeGraph(l.Item, r.Item, active) || !equalTypeGraph(l.Row, r.Row, active) || !equalTypeGraph(l.Return, r.Return, active) {
		return false
	}
	if len(l.Fields) != len(r.Fields) || len(l.Parameters) != len(r.Parameters) {
		return false
	}
	rightFields := make(map[string]TypeField, len(r.Fields))
	for _, field := range r.Fields {
		if _, exists := rightFields[field.Name]; exists {
			return false
		}
		rightFields[field.Name] = field
	}
	leftFieldNames := make(map[string]struct{}, len(l.Fields))
	for _, field := range l.Fields {
		if _, duplicate := leftFieldNames[field.Name]; duplicate {
			return false
		}
		leftFieldNames[field.Name] = struct{}{}
		other, exists := rightFields[field.Name]
		if !exists || field.Optional != other.Optional || !equalTypeGraph(&field.Type, &other.Type, active) {
			return false
		}
	}
	for index, parameter := range l.Parameters {
		other := r.Parameters[index]
		if parameter.Optional != other.Optional || !equalTypeGraph(&parameter.Type, &other.Type, active) {
			return false
		}
	}
	return true
}
