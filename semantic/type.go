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
	// Flatten nested nullable wrappers iteratively. Type graphs can be deeply
	// nested (for example, after composing generated or externally supplied
	// signatures), so normalization must not consume the Go call stack.
	for inner.Kind == TypeNullable {
		if inner.Item == nil {
			return UnknownType()
		}
		inner = *inner.Item
	}

	switch inner.Kind {
	case TypeAny, TypeUnknown:
		return inner
	case TypeNull, TypeNever:
		return Type{Kind: TypeNull}
	default:
		return Type{Kind: TypeNullable, Item: typePointer(inner)}
	}
}

// SourceSpanFromAST converts an AST node's half-open token range into the
// semantic diagnostic location model. The caller supplies the source file
// identity because AST nodes intentionally remain independent of file I/O.
// Nil nodes return nil; unknown/zero ranges are preserved as zero values.
func SourceSpanFromAST(node ast.Node, file string) *SourceSpan {
	if node == nil {
		return nil
	}
	span := node.GetSpan()
	return &SourceSpan{
		File:        file,
		Start:       span.Start.Offset,
		End:         span.End.Offset,
		StartLine:   span.Start.Line,
		StartColumn: span.Start.Column,
		EndLine:     span.End.Line,
		EndColumn:   span.End.Column,
	}
}

// GenericRelatedInformationFromAST creates a related-information entry from
// an AST node while keeping file identity explicit at the call site.
func GenericRelatedInformationFromAST(message string, node ast.Node, file string) (GenericRelatedInformation, bool) {
	span := SourceSpanFromAST(node, file)
	if span == nil {
		return GenericRelatedInformation{}, false
	}
	return GenericRelatedInformation{Message: message, Location: *span}, true
}

// TypeFromAST converts the currently represented AST type grammar to a
// normalized semantic type. Expression-backed types remain unknown until
// expression type evaluation is implemented.
func TypeFromAST(source ast.TypeExpr) Type {
	switch node := source.(type) {
	case nil:
		return UnknownType()
	case *ast.TypeVariable:
		if node == nil || strings.TrimSpace(node.Name) == "" {
			return UnknownType()
		}
		return Type{Kind: TypeVariable, Name: node.Name}
	case *ast.PrimitiveType:
		if node == nil {
			return UnknownType()
		}
		name := strings.ToLower(node.Name)
		if name == "any" {
			return AnyType()
		}
		if name == "null" {
			return Type{Kind: TypeNull}
		}
		// `unknown` is the inference placeholder, not a nominal primitive; it
		// must canonicalize so NullableType/assignability treat it as top.
		if name == "unknown" {
			return UnknownType()
		}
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
			if field == nil || field.Name == nil {
				continue
			}
			fields = append(fields, TypeField{Name: field.Name.Name, Type: TypeFromAST(field.Type), Optional: field.Optional})
		}
		return Type{Kind: TypeRecord, Fields: fields, Open: node.Open}
	case *ast.FunctionType:
		if node == nil {
			return UnknownType()
		}
		parameters := make([]FunctionTypeParameter, 0, len(node.Parameters))
		for _, parameter := range node.Parameters {
			if parameter == nil {
				continue
			}
			name := ""
			if parameter.Name != nil {
				name = parameter.Name.Name
			}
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

// typeOrUnknown dereferences an optional child type, treating a missing child
// as the unknown type.
func typeOrUnknown(value *Type) Type {
	if value == nil {
		return UnknownType()
	}
	return *value
}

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
	var result Type
	pointers := make(map[*Type]*Type)
	stack := []typeCloneTask{{source: source, target: &result}}

	substitutePointer := func(source *Type, tasks *[]typeCloneTask) *Type {
		if source == nil {
			return nil
		}
		if existing, ok := pointers[source]; ok {
			return existing
		}
		clone := new(Type)
		pointers[source] = clone
		*tasks = append(*tasks, typeCloneTask{source: *source, target: clone})
		return clone
	}

	for len(stack) > 0 {
		last := len(stack) - 1
		task := stack[last]
		stack = stack[:last]

		if task.source.Kind == TypeVariable {
			if replacement, exists := substitution[task.source.Name]; exists {
				*task.target = cloneTypeGraph(replacement)
			} else {
				*task.target = cloneTypeGraph(task.source)
			}
			continue
		}

		*task.target = task.source
		task.target.Item = substitutePointer(task.source.Item, &stack)
		task.target.Row = substitutePointer(task.source.Row, &stack)
		task.target.Return = substitutePointer(task.source.Return, &stack)

		if task.source.Fields == nil {
			task.target.Fields = nil
		} else {
			task.target.Fields = make([]TypeField, len(task.source.Fields))
			for index, field := range task.source.Fields {
				task.target.Fields[index] = TypeField{Name: field.Name, Optional: field.Optional}
				stack = append(stack, typeCloneTask{
					source: field.Type,
					target: &task.target.Fields[index].Type,
				})
			}
		}
		if task.source.Parameters == nil {
			task.target.Parameters = nil
		} else {
			task.target.Parameters = make([]FunctionTypeParameter, len(task.source.Parameters))
			for index, parameter := range task.source.Parameters {
				task.target.Parameters[index] = FunctionTypeParameter{Name: parameter.Name, Optional: parameter.Optional}
				stack = append(stack, typeCloneTask{
					source: parameter.Type,
					target: &task.target.Parameters[index].Type,
				})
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

type assignabilityTaskKind uint8

const (
	assignabilityNormal assignabilityTaskKind = iota
	assignabilityParameterDomain
	assignabilityReturn
)

type assignabilityTask struct {
	source *Type
	target *Type
	kind   assignabilityTaskKind
}

// isAssignableGraph evaluates structural assignability as a conjunction of
// pair obligations. An explicit worklist avoids recursive calls on deeply
// nested records, lists, tables and function signatures. Seen pairs implement
// the same coinductive cycle rule as the former active recursion path.
func nilAsUnknown(pointer *Type) *Type {
	if pointer != nil {
		return pointer
	}
	unknown := UnknownType()
	return &unknown
}

func isAssignableGraph(source, target *Type, _ map[typePair]bool) bool {
	seen := make(map[typePair]bool)
	stack := []assignabilityTask{{source: source, target: target}}
	push := func(left, right *Type, kind assignabilityTaskKind) {
		stack = append(stack, assignabilityTask{source: left, target: right, kind: kind})
	}

	for len(stack) > 0 {
		last := len(stack) - 1
		task := stack[last]
		stack = stack[:last]
		s, t := task.source, task.target

		if task.kind == assignabilityParameterDomain {
			if s == nil || t == nil {
				unknown := UnknownType()
				if s == nil {
					s = &unknown
				}
				if t == nil {
					t = &unknown
				}
			}
			if s.Kind == TypeUnknown || t.Kind == TypeUnknown {
				continue
			}
			if s.Kind == TypeAny {
				if t.Kind != TypeAny {
					return false
				}
				continue
			}
			if t.Kind == TypeAny {
				continue
			}
		} else if task.kind == assignabilityReturn {
			if s == nil || t == nil {
				unknown := UnknownType()
				if s == nil {
					s = &unknown
				}
				if t == nil {
					t = &unknown
				}
			}
			if s.Kind == TypeUnknown || t.Kind == TypeUnknown || t.Kind == TypeAny {
				continue
			}
			if s.Kind == TypeAny {
				if t.Kind != TypeAny {
					return false
				}
				continue
			}
		}

		if s == nil || t == nil {
			if s != t {
				return false
			}
			continue
		}
		pair := typePair{source: s, target: t}
		if seen[pair] {
			continue
		}
		seen[pair] = true

		left, right := *s, *t
		if left.Kind == TypeUnknown || right.Kind == TypeUnknown || left.Kind == TypeNever {
			continue
		}
		if right.Kind == TypeNever {
			return false
		}
		if right.Kind == TypeAny {
			continue
		}
		if right.Kind == TypeVariable {
			if left.Kind != TypeVariable || left.Name != right.Name {
				return false
			}
			continue
		}
		if left.Kind == TypeAny {
			continue
		}
		if left.Kind == TypeNull {
			if right.Kind != TypeNull && right.Kind != TypeNullable {
				return false
			}
			continue
		}
		if right.Kind == TypeNullable {
			if right.Item == nil {
				continue
			}
			if left.Kind == TypeNullable {
				if left.Item != nil {
					push(left.Item, right.Item, assignabilityNormal)
				}
			} else {
				push(s, right.Item, assignabilityNormal)
			}
			continue
		}
		if left.Kind == TypeVariable || right.Kind == TypeVariable {
			if left.Kind != TypeVariable || right.Kind != TypeVariable || left.Name != right.Name {
				return false
			}
			continue
		}
		if left.Kind == TypeNullable || left.Kind != right.Kind {
			return false
		}

		switch left.Kind {
		case TypePrimitive:
			if left.Name != right.Name {
				return false
			}
		case TypeList:
			push(nilAsUnknown(left.Item), nilAsUnknown(right.Item), assignabilityNormal)
		case TypeTable:
			push(nilAsUnknown(left.Row), nilAsUnknown(right.Row), assignabilityNormal)
		case TypeRecord:
			sourceFields := make(map[string]*TypeField, len(left.Fields))
			for index := range left.Fields {
				field := &left.Fields[index]
				if _, duplicate := sourceFields[field.Name]; duplicate {
					return false
				}
				sourceFields[field.Name] = field
			}
			targetNames := make(map[string]struct{}, len(right.Fields))
			for index := range right.Fields {
				expected := &right.Fields[index]
				if _, duplicate := targetNames[expected.Name]; duplicate {
					return false
				}
				targetNames[expected.Name] = struct{}{}
				actual, exists := sourceFields[expected.Name]
				if !exists {
					if expected.Optional {
						continue
					}
					return false
				}
				if !expected.Optional && actual.Optional {
					return false
				}
				push(&actual.Type, &expected.Type, assignabilityNormal)
			}
			if left.Open && !right.Open {
				return false
			}
			if !right.Open {
				for _, field := range left.Fields {
					if _, known := targetNames[field.Name]; !known {
						return false
					}
				}
			}
		case TypeFunction:
			if len(left.Parameters) != len(right.Parameters) {
				return false
			}
			for index := range left.Parameters {
				sourceParameter := left.Parameters[index]
				targetParameter := right.Parameters[index]
				if targetParameter.Optional && !sourceParameter.Optional {
					return false
				}
				sourceDomain := effectiveFunctionParameterType(sourceParameter)
				targetDomain := effectiveFunctionParameterType(targetParameter)
				// Function arguments are contravariant: every argument accepted
				// by the target callable must be accepted by the source callable.
				push(&targetDomain, &sourceDomain, assignabilityParameterDomain)
			}
			push(left.Return, right.Return, assignabilityReturn)
		default:
			if left.Kind != right.Kind {
				return false
			}
		}
	}
	return true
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
				if node.Return == nil {
					stack = append(stack, typeStringTask{kind: typeStringTextTask, text: "unknown"})
				} else {
					stack = append(stack, typeStringTask{kind: typeStringPointerTask, pointer: node.Return})
				}
				stack = append(stack, typeStringTask{kind: typeStringTextTask, text: ") as "})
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
