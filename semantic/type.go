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
// location accepting target type. Unknown types are permissive to avoid
// cascading errors before inference is available.
func IsAssignable(source, target Type) bool {
	if source.Kind == TypeUnknown || target.Kind == TypeUnknown {
		return true
	}
	// Never has no values: it is assignable to every type, while only Never
	// itself can satisfy a location that requires Never.
	if source.Kind == TypeNever { return true }
	if target.Kind == TypeNever { return false }
	// A type variable is not a wildcard. It is compatible only with the
	// same variable; generic signatures must be instantiated before ordinary
	// assignment checks are performed.
	if source.Kind == TypeVariable || target.Kind == TypeVariable {
		return source.Kind == TypeVariable && target.Kind == TypeVariable && source.Name == target.Name
	}
	if target.Kind == TypeAny || source.Kind == TypeAny {
		return true
	}
	if source.Kind == TypeNull {
		return target.Kind == TypeNull || target.Kind == TypeNullable
	}
	if target.Kind == TypeNullable {
		if source.Kind == TypeNull { return true }
		if target.Item == nil { return true }
		if source.Kind == TypeNullable {
			if source.Item == nil { return true }
			return IsAssignable(*source.Item, *target.Item)
		}
		return IsAssignable(source, *target.Item)
	}
	if source.Kind == TypeNullable { return false }
	if source.Kind != target.Kind { return false }

	switch source.Kind {
	case TypePrimitive:
		return source.Name == target.Name
	case TypeList:
		return IsAssignable(typeOrUnknown(source.Item), typeOrUnknown(target.Item))
	case TypeRecord:
		return recordAssignable(source, target)
	case TypeTable:
		return IsAssignable(typeOrUnknown(source.Row), typeOrUnknown(target.Row))
	case TypeFunction:
		return functionAssignable(source, target)
	default:
		return source.Kind == target.Kind
	}
}

func typeOrUnknown(value *Type) Type {
	if value == nil { return UnknownType() }
	return *value
}

func recordAssignable(source, target Type) bool {
	sourceFields := make(map[string]TypeField, len(source.Fields))
	for _, field := range source.Fields { sourceFields[field.Name] = field }
	for _, expected := range target.Fields {
		actual, exists := sourceFields[expected.Name]
		if !exists {
			if expected.Optional { continue }
			if source.Open { return false }
			return false
		}
		// A required target field cannot be guaranteed by an optional source field.
		if !expected.Optional && actual.Optional { return false }
		if !IsAssignable(actual.Type, expected.Type) { return false }
	}
	// An open source record may contain arbitrary additional fields, so it
	// cannot satisfy a closed target shape even when its known fields match.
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
func functionAssignable(source, target Type) bool {
	if len(source.Parameters) != len(target.Parameters) { return false }
	for i := range source.Parameters {
		sp, tp := source.Parameters[i], target.Parameters[i]
		// A caller typed against the target may omit an optional target
		// parameter. The source function must therefore also accept omission.
		if tp.Optional && !sp.Optional { return false }
		// M function-type conformance ignores formal parameter names.
		// Names still matter when invoking a concrete function with named
		// arguments, but they are not part of its compatibility signature.
		targetParameterType := effectiveFunctionParameterType(tp)
		sourceParameterType := effectiveFunctionParameterType(sp)
		if !functionParameterDomainAssignable(targetParameterType, sourceParameterType) { return false }
	}
	return functionReturnTypeAssignable(typeOrUnknown(source.Return), typeOrUnknown(target.Return))
}


// functionParameterDomainAssignable checks contravariant parameter safety.
// Any is permissive for ordinary value assignment, but a function accepting
// only a concrete type cannot satisfy a contract that allows callers to pass
// arbitrary values. Unknown remains permissive for incomplete inference.
func functionParameterDomainAssignable(targetArgument, sourceParameter Type) bool {
	if targetArgument.Kind == TypeUnknown || sourceParameter.Kind == TypeUnknown { return true }
	if targetArgument.Kind == TypeAny {
		return sourceParameter.Kind == TypeAny
	}
	if sourceParameter.Kind == TypeAny { return true }
	return IsAssignable(targetArgument, sourceParameter)
}

// functionReturnTypeAssignable checks covariant return compatibility. Any is
// permissive during ordinary expression assignment, but a function returning
// arbitrary values cannot promise a concrete return type. Unknown remains
// permissive while inference is incomplete.
func functionReturnTypeAssignable(sourceResult, targetResult Type) bool {
	if sourceResult.Kind == TypeUnknown || targetResult.Kind == TypeUnknown { return true }
	if targetResult.Kind == TypeAny { return true }
	if sourceResult.Kind == TypeAny { return targetResult.Kind == TypeAny }
	return IsAssignable(sourceResult, targetResult)
}

// String returns a stable, human-readable representation for diagnostics.
func (t Type) String() string {
	switch t.Kind {
	case TypeUnknown: return "unknown"
	case TypeNever: return "never"
	case TypeVariable: return t.Name
	case TypeAny: return "any"
	case TypeNull: return "null"
	case TypePrimitive: return t.Name
	case TypeNullable:
		if t.Item == nil { return "nullable<unknown>" }
		return t.Item.String() + "?"
	case TypeList:
		if t.Item == nil { return "list<unknown>" }
		return "list<" + t.Item.String() + ">"
	case TypeRecord:
		parts := make([]string, 0, len(t.Fields))
		for _, field := range t.Fields {
			name := field.Name
			if field.Optional { name = "optional " + name }
			parts = append(parts, name + ": " + field.Type.String())
		}
		open := ""
		if t.Open { open = ", ..." }
		return "record{" + strings.Join(parts, ", ") + open + "}"
	case TypeTable:
		if t.Row == nil { return "table<unknown>" }
		return "table<" + t.Row.String() + ">"
	case TypeFunction:
		parts := make([]string, 0, len(t.Parameters))
		for _, parameter := range t.Parameters {
			name := parameter.Name
			if parameter.Optional { name = "optional " + name }
			parts = append(parts, name + ": " + effectiveFunctionParameterType(parameter).String())
		}
		result := "unknown"
		if t.Return != nil { result = t.Return.String() }
		return "function(" + strings.Join(parts, ", ") + ") as " + result
	default:
		return fmt.Sprintf("type(%d)", t.Kind)
	}
}


// cloneType returns an independent copy of a semantic type tree. It is used
// at registry boundaries so callers cannot mutate registered signatures.
func cloneType(source Type) Type {
	result := source
	if source.Item != nil { item := cloneType(*source.Item); result.Item = &item }
	if source.Row != nil { row := cloneType(*source.Row); result.Row = &row }
	if source.Return != nil { returned := cloneType(*source.Return); result.Return = &returned }
	if source.Fields != nil {
		result.Fields = make([]TypeField, len(source.Fields))
		for index, field := range source.Fields { result.Fields[index] = TypeField{Name:field.Name, Type:cloneType(field.Type), Optional:field.Optional} }
	}
	if source.Parameters != nil {
		result.Parameters = make([]FunctionTypeParameter, len(source.Parameters))
		for index, parameter := range source.Parameters { result.Parameters[index] = FunctionTypeParameter{Name:parameter.Name, Type:cloneType(parameter.Type), Optional:parameter.Optional} }
	}
	return result
}
