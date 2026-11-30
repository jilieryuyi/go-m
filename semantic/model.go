package semantic

import "github.com/jilieryuyi/go-m/ast"

// SemanticModel is the shared declaration index for one parsed program.
// It is immutable after construction; callers should treat its maps as read-only.
type SemanticModel struct {
	Program     *ast.Program
	Sections    map[string]*ast.Section
	Members     map[*ast.Section]map[string]*ast.SectionMember
	Shared      map[string][]*Symbol
	Diagnostics []Diagnostic
}

// BuildSemanticModel indexes declarations before resolving references, allowing
// forward section/member references. The first declaration wins in each index;
// duplicate declarations are retained in the AST and reported diagnostically.
func BuildSemanticModel(program *ast.Program) *SemanticModel {
	model := &SemanticModel{
		Program: program,
		Sections: make(map[string]*ast.Section),
		Members: make(map[*ast.Section]map[string]*ast.SectionMember),
		Shared: make(map[string][]*Symbol),
	}
	if program == nil { return model }
	for _, section := range program.Sections {
		if section == nil || section.Name == nil { continue }
		if _, exists := model.Sections[section.Name.Name]; !exists {
			model.Sections[section.Name.Name] = section
		}
		memberIndex := make(map[string]*ast.SectionMember)
		model.Members[section] = memberIndex
		for _, member := range section.Members {
			if member == nil || member.Name == nil { continue }
			if _, exists := memberIndex[member.Name.Name]; exists { continue }
			memberIndex[member.Name.Name] = member
			if member.Shared {
				model.Shared[member.Name.Name] = append(model.Shared[member.Name.Name], &Symbol{
					Name: member.Name.Name, Kind: SymbolSectionMember,
					Declaration: member, Section: section, Shared: true,
				})
			}
		}
	}
	model.Diagnostics = classifyDiagnostics(analyzeModel(model))
	return model
}

// Analyze performs static semantic checks without evaluating the program.
func Analyze(program *ast.Program) []Diagnostic {
	return BuildSemanticModel(program).Diagnostics
}
