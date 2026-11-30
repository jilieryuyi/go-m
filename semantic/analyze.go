// Package semantic performs static semantic checks over parsed M programs.
package semantic

import "github.com/jilieryuyi/go-m/ast"

// Diagnostic describes a semantic error and the source range that produced it.
type Diagnostic struct {
	Message string
	Span    ast.Span
}

// Analyze performs semantic checks that do not require expression evaluation.
//
// The initial pass validates uniqueness of section and section-member names.
// M identifiers are case-sensitive, so names are compared exactly.
func Analyze(program *ast.Program) []Diagnostic {
	if program == nil {
		return nil
	}

	var diagnostics []Diagnostic
	sections := make(map[string]*ast.Section, len(program.Sections))
	for _, section := range program.Sections {
		if section == nil || section.Name == nil {
			continue
		}
		name := section.Name.Name
		if _, exists := sections[name]; exists {
			diagnostics = append(diagnostics, Diagnostic{
				Message: "duplicate section name: " + name,
				Span:    section.Name.GetSpan(),
			})
		} else {
			sections[name] = section
		}

		members := make(map[string]struct{}, len(section.Members))
		for _, member := range section.Members {
			if member == nil || member.Name == nil {
				continue
			}
			memberName := member.Name.Name
			if _, exists := members[memberName]; exists {
				diagnostics = append(diagnostics, Diagnostic{
					Message: "duplicate section member name: " + memberName,
					Span:    member.Name.GetSpan(),
				})
				continue
			}
			members[memberName] = struct{}{}
		}
	}

	// Resolve explicit Section!Member references after all declarations have
	// been indexed, so forward references are valid.
	for _, section := range program.Sections {
		if section == nil {
			continue
		}
		for _, member := range section.Members {
			if member != nil {
				visitExpr(member.Value, func(access *ast.SectionAccessExpr) {
					if access.Member == nil {
						return
					}
					sectionName, ok := access.Section.(*ast.Identifier)
					if !ok {
						return
					}
					target, exists := sections[sectionName.Name]
					if !exists {
						diagnostics = append(diagnostics, Diagnostic{
							Message: "unknown section in section access: " + sectionName.Name,
							Span:    sectionName.GetSpan(),
						})
						return
					}
					for _, targetMember := range target.Members {
						if targetMember != nil && targetMember.Name != nil &&
							targetMember.Name.Name == access.Member.Name {
							return
						}
					}
					diagnostics = append(diagnostics, Diagnostic{
						Message: "unknown member in section access: " + sectionName.Name + "!" + access.Member.Name,
						Span:    access.Member.GetSpan(),
					})
				})
			}
		}
	}
	return diagnostics
}

// visitExpr walks expression children and calls visit for every explicit
// section access. It intentionally does not resolve ordinary identifiers:
// those require lexical-scope and let/function binding analysis.
func visitExpr(expr ast.Expr, visit func(*ast.SectionAccessExpr)) {
	if expr == nil {
		return
	}
	switch node := expr.(type) {
	case *ast.ParenthesizedExpr:
		visitExpr(node.Expression, visit)
	case *ast.LetExpr:
		for _, binding := range node.Bindings {
			if binding != nil {
				visitExpr(binding.Value, visit)
			}
		}
		visitExpr(node.In, visit)
	case *ast.IfExpr:
		visitExpr(node.Condition, visit)
		visitExpr(node.Then, visit)
		visitExpr(node.Else, visit)
	case *ast.UnaryExpr:
		visitExpr(node.Operand, visit)
	case *ast.BinaryExpr:
		visitExpr(node.Left, visit)
		visitExpr(node.Right, visit)
	case *ast.AsExpr:
		visitExpr(node.Expression, visit)
		visitType(node.Type, visit)
	case *ast.IsExpr:
		visitExpr(node.Expression, visit)
		visitType(node.Type, visit)
	case *ast.TypeValueExpr:
		visitType(node.Type, visit)
	case *ast.MetadataExpr:
		visitExpr(node.Expression, visit)
		visitExpr(node.Metadata, visit)
	case *ast.EachExpr:
		visitExpr(node.Expression, visit)
	case *ast.FunctionExpr:
		visitExpr(node.Body, visit)
	case *ast.InvokeExpr:
		visitExpr(node.Function, visit)
		for _, argument := range node.Arguments {
			if argument != nil {
				visitExpr(argument.Value, visit)
			}
		}
	case *ast.FieldAccessExpr:
		visitExpr(node.Target, visit)
	case *ast.ProjectionExpr:
		visitExpr(node.Target, visit)
	case *ast.ItemAccessExpr:
		visitExpr(node.Target, visit)
		visitExpr(node.Item, visit)
	case *ast.ListExpr:
		for _, item := range node.Items {
			visitExpr(item, visit)
		}
	case *ast.ListRangeExpr:
		visitExpr(node.Start, visit)
		visitExpr(node.End, visit)
	case *ast.SectionAccessExpr:
		visit(node)
	case *ast.RecordExpr:
		for _, field := range node.Fields {
			if field != nil {
				visitExpr(field.Value, visit)
			}
		}
	case *ast.ErrorExpr:
		visitExpr(node.Reason, visit)
	case *ast.TryExpr:
		visitExpr(node.Expression, visit)
		visitExpr(node.Otherwise, visit)
		if node.Catch != nil {
			visitExpr(node.Catch.Body, visit)
		}
	}
}

func visitType(typ ast.TypeExpr, visit func(*ast.SectionAccessExpr)) {
	switch node := typ.(type) {
	case *ast.TypeFromExpression:
		visitExpr(node.Expression, visit)
	case *ast.NullableType:
		visitType(node.Inner, visit)
	case *ast.ListType:
		visitType(node.Item, visit)
	case *ast.RecordType:
		for _, field := range node.Fields {
			if field != nil {
				visitType(field.Type, visit)
			}
		}
	case *ast.FunctionType:
		for _, parameter := range node.Parameters {
			if parameter != nil {
				visitType(parameter.Type, visit)
			}
		}
		visitType(node.Return, visit)
	case *ast.TableType:
		visitType(node.Row, visit)
	}
}
