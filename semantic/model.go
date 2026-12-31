package semantic

import "github.com/jilieryuyi/go-m/ast"

// SemanticModel is the shared declaration index for one parsed program.
// It is immutable after construction; callers should treat its maps as read-only.
type SemanticModel struct {
	Program     *ast.Program
	Sections    map[string]*ast.Section
	Members     map[*ast.Section]map[string]*ast.SectionMember
	Shared      map[string][]*Symbol
	// Ordered declarations preserve source order; maps above are lookup indexes.
	OrderedSections []*ast.Section
	OrderedMembers map[*ast.Section][]*ast.SectionMember
	OrderedShared  []*Symbol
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
		OrderedMembers: make(map[*ast.Section][]*ast.SectionMember),
	}
	if program == nil { return model }
	for _, section := range program.Sections {
		if section == nil || section.Name == nil { continue }
		model.OrderedSections = append(model.OrderedSections, section)
		_, duplicateSection := model.Sections[section.Name.Name]
		if !duplicateSection {
			model.Sections[section.Name.Name] = section
		}
		memberIndex := make(map[string]*ast.SectionMember)
		model.Members[section] = memberIndex
		for _, member := range section.Members {
			if member == nil || member.Name == nil { continue }
			model.OrderedMembers[section] = append(model.OrderedMembers[section], member)
			if _, exists := memberIndex[member.Name.Name]; exists { continue }
			memberIndex[member.Name.Name] = member
			// A duplicate section remains available in the AST for diagnostics
			// and tooling, but it must not contribute exported shared symbols.
			// The first section declaration owns the section-name namespace.
			if member.Shared && !duplicateSection {
				symbol := &Symbol{Name: member.Name.Name, Kind: SymbolSectionMember, Declaration: member, Section: section, Shared: true}
				model.Shared[member.Name.Name] = append(model.Shared[member.Name.Name], symbol)
				model.OrderedShared = append(model.OrderedShared, symbol)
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


// SectionsInOrder returns section declarations in source order.
func (m *SemanticModel) SectionsInOrder() []*ast.Section {
	if m == nil { return nil }
	return append([]*ast.Section(nil), m.OrderedSections...)
}

// MembersInOrder returns all named member declarations in source order,
// including duplicate declarations omitted from the first-wins lookup index.
func (m *SemanticModel) MembersInOrder(section *ast.Section) []*ast.SectionMember {
	if m == nil { return nil }
	return append([]*ast.SectionMember(nil), m.OrderedMembers[section]...)
}

// SharedSymbolsInOrder returns shared declarations in program source order.
func (m *SemanticModel) SharedSymbolsInOrder() []*Symbol {
	if m == nil { return nil }
	return append([]*Symbol(nil), m.OrderedShared...)
}


// Snapshot returns a detached semantic-model container. AST nodes retain their
// canonical pointer identity, while all maps, slices, symbol records, and
// nested diagnostic related-information slices are copied.
func (m *SemanticModel) Snapshot() *SemanticModel {
	if m == nil { return nil }
	result := &SemanticModel{
		Program: m.Program,
		Sections: make(map[string]*ast.Section, len(m.Sections)),
		Members: make(map[*ast.Section]map[string]*ast.SectionMember, len(m.Members)),
		Shared: make(map[string][]*Symbol, len(m.Shared)),
		OrderedSections: append([]*ast.Section(nil), m.OrderedSections...),
		OrderedMembers: make(map[*ast.Section][]*ast.SectionMember, len(m.OrderedMembers)),
		OrderedShared: make([]*Symbol, len(m.OrderedShared)),
		Diagnostics: cloneDiagnostics(m.Diagnostics),
	}
	for name, section := range m.Sections { result.Sections[name] = section }
	for section, members := range m.Members {
		cloned := make(map[string]*ast.SectionMember, len(members))
		for name, member := range members { cloned[name] = member }
		result.Members[section] = cloned
	}
	symbolSnapshots := make(map[*Symbol]*Symbol)
	cloneSymbol := func(symbol *Symbol) *Symbol {
		if symbol == nil { return nil }
		if snapshot, exists := symbolSnapshots[symbol]; exists { return snapshot }
		snapshot := symbol.Snapshot()
		cloned := &snapshot
		symbolSnapshots[symbol] = cloned
		return cloned
	}
	for name, symbols := range m.Shared {
		cloned := make([]*Symbol, len(symbols))
		for index, symbol := range symbols { cloned[index] = cloneSymbol(symbol) }
		result.Shared[name] = cloned
	}
	for section, members := range m.OrderedMembers {
		result.OrderedMembers[section] = append([]*ast.SectionMember(nil), members...)
	}
	for index, symbol := range m.OrderedShared { result.OrderedShared[index] = cloneSymbol(symbol) }
	return result
}
