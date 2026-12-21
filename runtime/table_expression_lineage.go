package runtime

import (
	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/token"
)

// addColumnExpressionDependencies extracts row-field references from a
// supported interpreted M closure. Let-bound values are followed lazily:
// unused bindings do not become dependencies, and recursive bindings are
// handled conservatively.
func addColumnExpressionDependencies(generator Value, input *Table) ([]string, bool) {
	result := analyzeColumnDependencies(generator, input)
	return result.Columns, result.Complete
}

func analyzeColumnDependencies(generator Value, input *Table) ColumnDependencyAnalysis {
	callable, ok := generator.Function()
	if !ok {
		return ColumnDependencyAnalysis{Reason: "generator_not_function"}
	}
	closure, ok := callable.(*Closure)
	if !ok {
		return ColumnDependencyAnalysis{Reason: "generator_not_closure"}
	}
	function := closure.Function()
	if function == nil || function.Body == nil || len(function.Parameters) != 1 || function.Parameters[0] == nil || function.Parameters[0].Name == nil {
		return ColumnDependencyAnalysis{Reason: "invalid_generator_signature"}
	}

	parameter := function.Parameters[0].Name.Name
	fields := make(map[string]struct{})
	references := make([]ColumnDependencyReference, 0, 4)
	letScopes := make([]map[string]*ast.LetBinding, 0, 4)
	resolving := make(map[*ast.LetBinding]bool)
	complete := true
	// Returning the row value itself is a dependency on the complete input
	// record, not an expression with no dependencies. Keep its source span so
	// the resulting field references remain explainable.
	wholeRowReferences := make([]ast.Expr, 0, 1)
	diagnostics := make([]ColumnDependencyDiagnostic, 0, 2)
	markIncomplete := func(code string, expression ast.Expr) {
		complete = false
		span := ast.Span{}
		if expression != nil {
			span = expression.GetSpan()
		}
		diagnostics = append(diagnostics, ColumnDependencyDiagnostic{Code: code, Span: span})
	}

	// A row value may be referenced directly or through one or more let-bound
	// aliases. Resolve lexical bindings before comparing the identifier with
	// the implicit each parameter: a let binding is allowed to shadow it.
	var isRowValue func(ast.Expr) bool
	isRowValue = func(expression ast.Expr) bool {
		if parenthesized, ok := expression.(*ast.ParenthesizedExpr); ok {
			return isRowValue(parenthesized.Expression)
		}
		identifier, ok := expression.(*ast.Identifier)
		if !ok {
			return false
		}
		for i := len(letScopes) - 1; i >= 0; i-- {
			if binding, exists := letScopes[i][identifier.Name]; exists {
				if binding == nil {
					return false
				}
				if resolving[binding] {
					markIncomplete("cyclic_let_binding", expression)
					return false
				}
				resolving[binding] = true
				// The binding's value resolves in the scope where the binding
				// was introduced; inner function parameters must not leak into
				// an outer alias's value.
				saved := letScopes
				letScopes = letScopes[:i+1]
				isRow := isRowValue(binding.Value)
				letScopes = saved
				delete(resolving, binding)
				return isRow
			}
		}
		return identifier.Name == parameter
	}

	accessKind := func(target ast.Expr, implicit bool) string {
		if implicit {
			return "implicit_row"
		}
		for {
			parenthesized, ok := target.(*ast.ParenthesizedExpr)
			if !ok {
				break
			}
			target = parenthesized.Expression
		}
		if identifier, ok := target.(*ast.Identifier); ok && identifier.Name == parameter {
			return "direct_row"
		}
		return "row_alias"
	}
	addReference := func(name string, expression ast.Expr, kind string) {
		fields[name] = struct{}{}
		span := ast.Span{}
		if expression != nil { span = expression.GetSpan() }
		references = append(references, ColumnDependencyReference{Column: name, AccessKind: kind, Span: span})
	}

	var visit func(ast.Expr)
	var visitFunction func(*ast.FunctionExpr)
	visitFunction = func(function *ast.FunctionExpr) {
		if function == nil || function.Body == nil {
			var body ast.Expr
			if function != nil {
				body = function.Body
			}
			markIncomplete("invalid_function_body", body)
			return
		}
		shadowed := make(map[string]*ast.LetBinding, len(function.Parameters))
		for _, parameter := range function.Parameters {
			if parameter == nil || parameter.Name == nil || parameter.Name.Name == "" {
				markIncomplete("invalid_function_parameter", function.Body)
				return
			}
			shadowed[parameter.Name.Name] = nil
		}
		letScopes = append(letScopes, shadowed)
		visit(function.Body)
		letScopes = letScopes[:len(letScopes)-1]
	}
	visit = func(expression ast.Expr) {
		if expression == nil || !complete {
			return
		}
		switch node := expression.(type) {
		case *ast.Identifier:
			for i := len(letScopes) - 1; i >= 0; i-- {
				if binding, exists := letScopes[i][node.Name]; exists {
					if binding == nil {
						return
					}
					if resolving[binding] {
						markIncomplete("cyclic_let_binding", node)
						return
					}
					resolving[binding] = true
					saved := letScopes
					letScopes = letScopes[:i+1]
					visit(binding.Value)
					letScopes = saved
					delete(resolving, binding)
					return
				}
			}
			// An unbound reference to the row parameter returns or passes
			// the complete record. Record it as a dependency on every source
			// column instead of treating it as a dependency-free expression.
			if node.Name == parameter {
				wholeRowReferences = append(wholeRowReferences, node)
			}
			return
		case *ast.Literal, *ast.NotImplementedExpr:
			return
		case *ast.ParenthesizedExpr:
			visit(node.Expression)
		case *ast.FieldAccessExpr:
			if node.Implicit || isRowValue(node.Target) {
				if node.Field == nil || node.Field.Name == "" {
					markIncomplete("invalid_field_access", node)
					return
				}
				addReference(node.Field.Name, node, accessKind(node.Target, node.Implicit))
				return
			}
			visit(node.Target)
		case *ast.ProjectionExpr:
			if node.Optional {
				markIncomplete("optional_projection_unsupported", node)
				return
			}
			if node.Implicit || isRowValue(node.Target) {
				for _, field := range node.Fields {
					if field == nil || field.Name == "" {
						markIncomplete("invalid_projection_field", node)
						return
					}
					addReference(field.Name, node, accessKind(node.Target, node.Implicit))
				}
				return
			}
			visit(node.Target)
		case *ast.ItemAccessExpr:
			if isRowValue(node.Target) {
				literal, ok := node.Item.(*ast.Literal)
				if !ok || literal.Kind != token.Text || literal.Value == "" {
					// Computed item access is not statically attributable to a
					// single schema field.
					markIncomplete("dynamic_item_access", node)
					return
				}
				addReference(literal.Value, node, accessKind(node.Target, false))
				return
			}
			visit(node.Target)
			visit(node.Item)
		case *ast.BinaryExpr:
			visit(node.Left)
			visit(node.Right)
		case *ast.UnaryExpr:
			visit(node.Operand)
		case *ast.IfExpr:
			visit(node.Condition)
			visit(node.Then)
			visit(node.Else)
		case *ast.LetExpr:
			scope := make(map[string]*ast.LetBinding, len(node.Bindings))
			for _, binding := range node.Bindings {
				if binding == nil || binding.Name == nil || binding.Value == nil || binding.Name.Name == "" {
					markIncomplete("invalid_let_binding", node)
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
			visit(node.Expression)
			visit(node.Metadata)
		case *ast.InvokeExpr:
			visit(node.Function)
			for _, argument := range node.Arguments {
				if argument != nil {
					visit(argument.Value)
				}
			}
		case *ast.ListExpr:
			for _, item := range node.Items {
				visit(item)
			}
		case *ast.ListRangeExpr:
			visit(node.Start)
			visit(node.End)
		case *ast.RecordExpr:
			for _, field := range node.Fields {
				if field != nil {
					visit(field.Value)
				}
			}
		case *ast.ErrorExpr:
			visit(node.Reason)
		case *ast.TryExpr:
			visit(node.Expression)
			visit(node.Otherwise)
			if node.Catch != nil {
				visitFunction(node.Catch)
			}
		case *ast.FunctionExpr:
			// Nested functions and catch handlers share lexical parameter
			// handling: local parameters shadow captured outer bindings.
			visitFunction(node)
		case *ast.EachExpr:
			markIncomplete("nested_each_unsupported", node)
		case *ast.SectionAccessExpr:
			visit(node.Section)
		default:
			markIncomplete("unsupported_expression", node)
		}
	}
	visit(function.Body)
	if !complete {
		return ColumnDependencyAnalysis{Reason: diagnostics[0].Code, Diagnostics: diagnostics}
	}
	if len(wholeRowReferences) > 0 {
		if len(input.columns) == 0 {
			return ColumnDependencyAnalysis{Reason: "empty_source_schema"}
		}
		for _, column := range input.columns {
			fields[column.Name] = struct{}{}
			for _, expression := range wholeRowReferences {
				addReference(column.Name, expression, "whole_row")
			}
		}
	}
	if len(fields) == 0 {
		return ColumnDependencyAnalysis{Reason: "no_row_field_dependencies"}
	}

	ordered := make([]string, 0, len(fields))
	for _, column := range input.columns {
		if _, exists := fields[column.Name]; exists {
			ordered = append(ordered, column.Name)
			delete(fields, column.Name)
		}
	}
	if len(fields) != 0 {
		return ColumnDependencyAnalysis{Reason: "unknown_source_column"}
	}
	return ColumnDependencyAnalysis{Columns: ordered, Complete: true, References: references}
}
 
// ColumnDependencyAnalysis is the conservative result of statically inspecting
// a row-based generated-column expression (for example, Table.AddColumn). Columns
// are ordered by the input table schema.
// A false Complete value means callers must not use the partial column set for
// pruning or other correctness-sensitive optimizations.
type ColumnDependencyDiagnostic struct {
	Code string
	Span ast.Span
}

type ColumnDependencyReference struct {
	Column     string
	AccessKind string
	Span       ast.Span
}

type ColumnDependencyAnalysis struct {
	Columns     []string
	Complete    bool
	Reason      string
	Diagnostics []ColumnDependencyDiagnostic
	References  []ColumnDependencyReference
}

// AnalyzeColumnDependencies inspects an interpreted M closure and reports
// whether its row-field dependencies can be established completely. Returning
// the entire row expands to every input column. The analysis never executes the
// closure. Unsupported syntax, dynamic field selection, or an expression with
// no provable row-field dependency is reported as incomplete.
func AnalyzeColumnDependencies(generator Value, input *Table) ColumnDependencyAnalysis {
	if input == nil {
		return ColumnDependencyAnalysis{Reason: "input_table_nil"}
	}
	result := analyzeColumnDependencies(generator, input)
	result.Columns = append([]string(nil), result.Columns...)
	result.Diagnostics = append([]ColumnDependencyDiagnostic(nil), result.Diagnostics...)
	result.References = append([]ColumnDependencyReference(nil), result.References...)
	return result
}
