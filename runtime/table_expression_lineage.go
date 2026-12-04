package runtime

import (
	"sort"

	"github.com/jilieryuyi/go-m/ast"
)

// addColumnExpressionDependencies returns field references that can be proven
// to refer to the row parameter. It deliberately declines expressions whose
// field selection is dynamic or whose dependency context is ambiguous.
func addColumnExpressionDependencies(generator Value, input *Table) ([]string, bool) {
	callable, ok := generator.Function()
	if !ok { return nil, false }
	closure, ok := callable.(*Closure)
	if !ok { return nil, false }
	function := closure.Function()
	if function == nil || function.Body == nil || len(function.Parameters) != 1 || function.Parameters[0] == nil || function.Parameters[0].Name == nil {
		return nil, false
	}
	parameter := function.Parameters[0].Name.Name
	fields := make(map[string]struct{})
	complete := true
	var visit func(ast.Expr)
	visit = func(expression ast.Expr) {
		if expression == nil || !complete { return }
		switch node := expression.(type) {
		case *ast.Identifier, *ast.Literal, *ast.NotImplementedExpr:
			return
		case *ast.ParenthesizedExpr:
			visit(node.Expression)
		case *ast.FieldAccessExpr:
			if node.Implicit || isRowParameter(node.Target, parameter) {
				if node.Field == nil || node.Field.Name == "" { complete = false; return }
				fields[node.Field.Name] = struct{}{}
				return
			}
			visit(node.Target)
		case *ast.ProjectionExpr:
			if node.Optional { complete = false; return }
			if node.Implicit || isRowParameter(node.Target, parameter) {
				for _, field := range node.Fields {
					if field == nil || field.Name == "" { complete = false; return }
					fields[field.Name] = struct{}{}
				}
				return
			}
			visit(node.Target)
		case *ast.ItemAccessExpr:
			// A row field selected by a computed key cannot be resolved safely.
			if isRowParameter(node.Target, parameter) { complete = false; return }
			visit(node.Target)
			visit(node.Item)
		case *ast.BinaryExpr:
			visit(node.Left); visit(node.Right)
		case *ast.UnaryExpr:
			visit(node.Operand)
		case *ast.IfExpr:
			visit(node.Condition); visit(node.Then); visit(node.Else)
		case *ast.LetExpr:
			for _, binding := range node.Bindings { if binding != nil { visit(binding.Value) } }
			visit(node.In)
		case *ast.AsExpr:
			visit(node.Expression)
		case *ast.IsExpr:
			visit(node.Expression)
		case *ast.MetadataExpr:
			visit(node.Expression); visit(node.Metadata)
		case *ast.InvokeExpr:
			visit(node.Function)
			for _, argument := range node.Arguments { if argument != nil { visit(argument.Value) } }
		case *ast.ListExpr:
			for _, item := range node.Items { visit(item) }
		case *ast.ListRangeExpr:
			visit(node.Start); visit(node.End)
		case *ast.RecordExpr:
			for _, field := range node.Fields { if field != nil { visit(field.Value) } }
		case *ast.ErrorExpr:
			visit(node.Reason)
		case *ast.TryExpr:
			visit(node.Expression); visit(node.Otherwise)
			if node.Catch != nil { visit(node.Catch.Body) }
		case *ast.FunctionExpr:
			// A nested function may execute later with a different row value.
			complete = false
		case *ast.EachExpr:
			// Nested each introduces another implicit row parameter.
			complete = false
		case *ast.SectionAccessExpr:
			visit(node.Section)
		default:
			complete = false
		}
	}
	visit(function.Body)
	if !complete || len(fields) == 0 { return nil, false }
	ordered := make([]string, 0, len(fields))
	for _, column := range input.columns {
		if _, exists := fields[column.Name]; exists { ordered = append(ordered, column.Name); delete(fields, column.Name) }
	}
	if len(fields) != 0 { return nil, false }
	sort.Strings(ordered) // replaced below by schema order when schema is already deterministic
	return ordered, true
}

func isRowParameter(expression ast.Expr, parameter string) bool {
	identifier, ok := expression.(*ast.Identifier)
	return ok && identifier.Name == parameter
}
