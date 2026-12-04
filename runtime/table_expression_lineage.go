package runtime

import "github.com/jilieryuyi/go-m/ast"

// addColumnExpressionDependencies extracts row-field references from a
// supported interpreted M closure. Let-bound values are followed lazily:
// unused bindings do not become dependencies, and recursive bindings are
// handled conservatively.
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
	letScopes := make([]map[string]*ast.LetBinding, 0, 4)
	resolving := make(map[*ast.LetBinding]bool)
	complete := true

	var visit func(ast.Expr)
	visit = func(expression ast.Expr) {
		if expression == nil || !complete { return }
		switch node := expression.(type) {
		case *ast.Identifier:
			if node.Name == parameter { return }
			for i := len(letScopes)-1; i >= 0; i-- {
				if binding, exists := letScopes[i][node.Name]; exists {
					if resolving[binding] { complete = false; return }
					resolving[binding] = true
					visit(binding.Value)
					delete(resolving, binding)
					return
				}
			}
		case *ast.Literal, *ast.NotImplementedExpr:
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
			scope := make(map[string]*ast.LetBinding, len(node.Bindings))
			for _, binding := range node.Bindings {
				if binding == nil || binding.Name == nil || binding.Value == nil || binding.Name.Name == "" {
					complete = false
					return
				}
				scope[binding.Name.Name] = binding
			}
			letScopes = append(letScopes, scope)
			visit(node.In)
			letScopes = letScopes[:len(letScopes)-1]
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
			complete = false
		case *ast.EachExpr:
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
		if _, exists := fields[column.Name]; exists {
			ordered = append(ordered, column.Name)
			delete(fields, column.Name)
		}
	}
	if len(fields) != 0 { return nil, false }
	return ordered, true
}

func isRowParameter(expression ast.Expr, parameter string) bool {
	identifier, ok := expression.(*ast.Identifier)
	return ok && identifier.Name == parameter
}
