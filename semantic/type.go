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
		// Optional parameters admit null even when their declared type is
		// non-nullable. Compare complete argument domains in the contravariant
		// direction, while retaining the specialized Any handling below.
		targetDomain := effectiveFunctionParameterType(tp)
		sourceDomain := effectiveFunctionParameterType(sp)
		if !functionParameterDomainAssignableGraph(&targetDomain, &sourceDomain, active) { return false }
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
	return typeStringValue(t)
}

type typeStringTaskKind uint8

const (
	typeStringValueTask typeStringTaskKind = iota
	typeStringPointerTask
	typeStringTextTask
	typeStringExitPointerTask
)

type typeStringTask struct {
	kind    typeStringTaskKind
	typ     Type
	pointer *Type
	text    string
}

// typeStringValue formats a semantic type with an explicit work stack. Type
// graphs may be deeply nested or recursive, so diagnostics must not depend on
// Go call-stack depth.
func typeStringValue(typ Type) string {
	var result strings.Builder
	active := make(map[*Type]bool)
	stack := []typeStringTask{{kind: typeStringValueTask, typ: typ}}
	for len(stack) > 0 {
		last := len(stack) - 1
		task := stack[last]
		stack = stack[:last]
		switch task.kind {
		case typeStringTextTask:
			result.WriteString(task.text)
		case typeStringExitPointerTask:
			delete(active, task.pointer)
		case typeStringPointerTask:
			if task.pointer == nil {
				result.WriteString("unknown")
				continue
			}
			if active[task.pointer] {
				result.WriteString("<recursive>")
				continue
			}
			active[task.pointer] = true
			stack = append(stack,
				typeStringTask{kind: typeStringExitPointerTask, pointer: task.pointer},
				typeStringTask{kind: typeStringValueTask, typ: *task.pointer},
			)
		case typeStringValueTask:
			node := task.typ
			switch node.Kind {
			case TypeUnknown:
				result.WriteString("unknown")
			case TypeNever:
				result.WriteString("never")
			case TypeVariable:
				result.WriteString(node.Name)
			case TypeAny:
				result.WriteString("any")
			case TypeNull:
				result.WriteString("null")
			case TypePrimitive:
				result.WriteString(node.Name)
			case TypeNullable:
				if node.Item == nil {
					result.WriteString("nullable<unknown>")
				} else {
					stack = append(stack,
						typeStringTask{kind: typeStringTextTask, text: "?"},
						typeStringTask{kind: typeStringPointerTask, pointer: node.Item},
						typeStringTask{kind: typeStringTextTask, text: "nullable<"},
					)
				}
			case TypeList:
				if node.Item == nil {
					result.WriteString("list<unknown>")
				} else {
					stack = append(stack,
						typeStringTask{kind: typeStringTextTask, text: ">"},
						typeStringTask{kind: typeStringPointerTask, pointer: node.Item},
						typeStringTask{kind: typeStringTextTask, text: "list<"},
					)
				}
			case TypeRecord:
				stack = append(stack, typeStringTask{kind: typeStringTextTask, text: "}"})
				if node.Open {
					stack = append(stack, typeStringTask{kind: typeStringTextTask, text: ", ..."})
				}
				for index := len(node.Fields) - 1; index >= 0; index-- {
					field := node.Fields[index]
					stack = append(stack, typeStringTask{kind: typeStringValueTask, typ: field.Type})
					stack = append(stack, typeStringTask{kind: typeStringTextTask, text: ": "})
					name := field.Name
					if field.Optional {
						name = "optional " + name
					}
					stack = append(stack, typeStringTask{kind: typeStringTextTask, text: name})
					if index > 0 {
						stack = append(stack, typeStringTask{kind: typeStringTextTask, text: ", "})
					}
				}
				stack = append(stack, typeStringTask{kind: typeStringTextTask, text: "record{"})
			case TypeTable:
				if node.Row == nil {
					result.WriteString("table<unknown>")
				} else {
					stack = append(stack,
						typeStringTask{kind: typeStringTextTask, text: ">"},
						typeStringTask{kind: typeStringPointerTask, pointer: node.Row},
						typeStringTask{kind: typeStringTextTask, text: "table<"},
					)
				}
			case TypeFunction:
				stack = append(stack, typeStringTask{kind: typeStringTextTask, text: ") as "})
				if node.Return == nil {
					stack = append(stack, typeStringTask{kind: typeStringTextTask, text: "unknown"})
				} else {
					stack = append(stack, typeStringTask{kind: typeStringPointerTask, pointer: node.Return})
				}
				for index := len(node.Parameters) - 1; index >= 0; index-- {
					parameter := node.Parameters[index]
					stack = append(stack, typeStringTask{kind: typeStringValueTask, typ: effectiveFunctionParameterType(parameter)})
					stack = append(stack, typeStringTask{kind: typeStringTextTask, text: ": "})
					name := parameter.Name
					if parameter.Optional {
						name = "optional " + name
					}
					stack = append(stack, typeStringTask{kind: typeStringTextTask, text: name})
					if index > 0 {
						stack = append(stack, typeStringTask{kind: typeStringTextTask, text: ", "})
					}
				}
				stack = append(stack, typeStringTask{kind: typeStringTextTask, text: "function("})
			default:
				stack = append(stack, typeStringTask{kind: typeStringTextTask, text: fmt.Sprintf("type(%d)", node.Kind)})
			}
		}
	}
	return result.String()
}

// cloneType is the internal defensive-copy entry point. Keep all callers on
// the graph-aware implementation shared with the public CloneType API and the
// generic-instantiation cache.
func cloneType(source Type) Type {
	return cloneTypeGraph(source)
}

 
// EqualTypes is the compatibility alias for TypesEqual. Keep a single
// implementation so public equality entry points cannot drift semantically.
func EqualTypes(left, right Type) bool {
	return TypesEqual(left, right)
}
