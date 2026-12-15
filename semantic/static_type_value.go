package semantic

import "github.com/jilieryuyi/go-m/ast"

// StaticTypeValueStatus describes why a value expression can or cannot be
// reduced to a first-class M type value without executing user code.
type StaticTypeValueStatus uint8

const (
	StaticTypeValueUnresolved StaticTypeValueStatus = iota
	StaticTypeValueResolved
	StaticTypeValueCycle
	StaticTypeValueUnsupported
)

// StaticTypeValueResult is the outcome of conservative static type-value
// resolution. Path records the expression chain traversed through aliases.
type StaticTypeValueResult struct {
	Status StaticTypeValueStatus
	Type   Type
	Path   []ast.Expr
}

func (in *typeInferencer) resolveStaticTypeValue(expression ast.Expr, active map[ast.Expr]bool) StaticTypeValueResult {
	for {
		parenthesized, ok := expression.(*ast.ParenthesizedExpr)
		if !ok || parenthesized == nil {
			break
		}
		expression = parenthesized.Expression
	}
	if expression == nil {
		return StaticTypeValueResult{Status: StaticTypeValueUnresolved}
	}
	if in.staticTypeValueCache != nil {
		if cached, ok := in.staticTypeValueCache[expression]; ok {
			return cloneStaticTypeValueResult(cached)
		}
	}
	result := in.resolveStaticTypeValueUncached(expression, active)
	if result.Status != StaticTypeValueCycle {
		if in.staticTypeValueCache == nil {
			in.staticTypeValueCache = make(map[ast.Expr]StaticTypeValueResult)
		}
		in.staticTypeValueCache[expression] = cloneStaticTypeValueResult(result)
	}
	return result
}

func cloneStaticTypeValueResult(source StaticTypeValueResult) StaticTypeValueResult {
	result := source
	result.Type = CloneType(source.Type)
	result.Path = append([]ast.Expr(nil), source.Path...)
	return result
}

func (in *typeInferencer) resolveStaticTypeValueUncached(expression ast.Expr, active map[ast.Expr]bool) StaticTypeValueResult {
	if typ, ok := staticBuiltinTypeValue(expression); ok {
		return StaticTypeValueResult{Status: StaticTypeValueResolved, Type: typ, Path: []ast.Expr{expression}}
	}
	if active[expression] {
		return StaticTypeValueResult{Status: StaticTypeValueCycle, Path: []ast.Expr{expression}}
	}
	active[expression] = true
	defer delete(active, expression)

	switch node := expression.(type) {
	case *ast.TypeValueExpr:
		if node == nil {
			return StaticTypeValueResult{Status: StaticTypeValueUnresolved}
		}
		return StaticTypeValueResult{
			Status: StaticTypeValueResolved,
			Type:   in.inferTypeExpression(node.Type),
			Path:   []ast.Expr{expression},
		}
	case *ast.Identifier, *ast.SectionAccessExpr:
		if in.resolution == nil {
			return StaticTypeValueResult{Status: StaticTypeValueUnresolved}
		}
		var symbol *Symbol
		if binding := in.resolution.NodeBindings[expression]; binding != nil {
			symbol = binding.Symbol
		}
		if symbol == nil {
			if identifier, ok := expression.(*ast.Identifier); ok {
				symbol = in.resolution.Bindings[identifier]
			}
		}
		if symbol == nil || symbol.Declaration == nil {
			return StaticTypeValueResult{Status: StaticTypeValueUnresolved, Path: []ast.Expr{expression}}
		}
		var value ast.Expr
		switch declaration := symbol.Declaration.(type) {
		case *ast.LetBinding:
			if declaration != nil {
				value = declaration.Value
			}
		case *ast.SectionMember:
			if declaration != nil {
				value = declaration.Value
			}
		default:
			return StaticTypeValueResult{Status: StaticTypeValueUnsupported, Path: []ast.Expr{expression}}
		}
		if value == nil {
			return StaticTypeValueResult{Status: StaticTypeValueUnresolved, Path: []ast.Expr{expression}}
		}
		result := in.resolveStaticTypeValue(value, active)
		result.Path = append([]ast.Expr{expression}, result.Path...)
		return result
	default:
		return StaticTypeValueResult{Status: StaticTypeValueUnsupported, Path: []ast.Expr{expression}}
	}
}

// staticBuiltinTypeValue recognizes the finite set of primitive M type
// constants used by schema declarations. It intentionally does not resolve
// arbitrary field access or invoke a runtime function.
func staticBuiltinTypeValue(expression ast.Expr) (Type, bool) {
	var name string
	switch node := expression.(type) {
	case *ast.FieldAccessExpr:
		if node == nil || node.Field == nil {
			return Type{}, false
		}
		target, ok := node.Target.(*ast.Identifier)
		if !ok || target == nil || node.Optional || node.Implicit {
			return Type{}, false
		}
		name = target.Name + "." + node.Field.Name
	case *ast.Identifier:
		if node == nil {
			return Type{}, false
		}
		name = node.Name
	default:
		return Type{}, false
	}
	types := map[string]Type{
		"Any.Type":          AnyType(),
		"Text.Type":         primitive("text"),
		"Logical.Type":      primitive("logical"),
		"Number.Type":       primitive("number"),
		"Decimal.Type":      primitive("number"),
		"Currency.Type":     primitive("number"),
		"Percentage.Type":   primitive("number"),
		"Double.Type":       primitive("number"),
		"Single.Type":       primitive("number"),
		"Int8.Type":         primitive("number"),
		"Int16.Type":        primitive("number"),
		"Int32.Type":        primitive("number"),
		"Int64.Type":        primitive("number"),
		"Date.Type":         primitive("date"),
		"Time.Type":         primitive("time"),
		"DateTime.Type":     primitive("datetime"),
		"DateTimeZone.Type": primitive("datetimezone"),
		"Duration.Type":     primitive("duration"),
		"Binary.Type":       primitive("binary"),
		"Type.Type":         primitive("type"),
	}
	result, exists := types[name]
	return result, exists
}
