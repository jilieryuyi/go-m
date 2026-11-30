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
		if previous, exists := sections[name]; exists {
			_ = previous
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
	return diagnostics
}
