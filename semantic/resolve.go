// Package semantic performs static semantic checks over parsed M programs.
package semantic

import "github.com/jilieryuyi/go-m/ast"

// SymbolKind identifies the declaration category represented by a symbol.
type SymbolKind uint8

const (
	SymbolSection SymbolKind = iota + 1
	SymbolSectionMember
	SymbolLetBinding
	SymbolParameter
	SymbolBuiltin
	SymbolEach
)

// Symbol is a declaration visible to the name resolver.
type Symbol struct {
	Name        string
	Kind        SymbolKind
	Declaration ast.Node
	Section     *ast.Section
	Shared      bool
	Builtin     *BuiltinDescriptor
	BuiltinRegistryVersion string
}

// Snapshot returns a detached symbol metadata value. AST declaration and
// section pointers remain shared identity references; builtin descriptor
// metadata, including its semantic signature graph, is copied independently.
// The canonical symbol returned by SymbolFor remains pointer-identical.
func (s *Symbol) Snapshot() Symbol {
	if s == nil {
		return Symbol{}
	}
	result := *s
	if s.Builtin != nil {
		descriptor := cloneBuiltinDescriptor(*s.Builtin)
		result.Builtin = &descriptor
	}
	return result
}

// Scope is a lexical environment. Lookup walks from the innermost scope
// outward; names in a child scope therefore shadow names in parent scopes.
type Scope struct {
	Parent  *Scope
	Kind    ScopeKind
	OwnerSection *ast.Section
	Owner ast.Node
	Symbols map[string]*Symbol
}

// ScopeKind identifies the language construct that owns a scope.
type ScopeKind uint8

const (
	ScopeGlobal ScopeKind = iota + 1
	ScopeSection
	ScopeLet
	ScopeFunction
	ScopeEach
)

// Define inserts a symbol into this scope. It returns false if the name
// already exists; M identifiers are case-sensitive.
func (s *Scope) Define(symbol *Symbol) bool {
	if s == nil || symbol == nil || symbol.Name == "" {
		return false
	}
	if s.Symbols == nil {
		s.Symbols = make(map[string]*Symbol)
	}
	if _, exists := s.Symbols[symbol.Name]; exists {
		return false
	}
	s.Symbols[symbol.Name] = symbol
	return true
}

// Lookup resolves a name from this scope through its parents.
func (s *Scope) Lookup(name string) (*Symbol, bool) {
	symbol, _, ok := s.LookupScope(name)
	return symbol, ok
}

// LookupScope returns the nearest symbol and the lexical scope that owns it.
func (s *Scope) LookupScope(name string) (*Symbol, *Scope, bool) {
	for current := s; current != nil; current = current.Parent {
		if symbol, ok := current.Symbols[name]; ok { return symbol, current, true }
	}
	return nil, nil, false
}

// BindingKind identifies the syntactic role of a resolved AST node.
type BindingKind uint8

const (
	BindingIdentifier BindingKind = iota + 1
	BindingSectionAccess
	BindingLetDeclaration
	BindingParameterDeclaration
	BindingEach
)

// Binding records the declaration selected for one AST node and the scope
// from which that selection was made.
type Binding struct {
	Node ast.Node
	Symbol *Symbol
	Kind BindingKind
	Scope *Scope
}

// Resolution contains the scope graph, compatibility identifier bindings,
// node-level binding records and resolver diagnostics.
type SectionDependency struct {
	Source *ast.Section
	Target *ast.Section
	References []ast.Node
}

// MemberDependencyKind identifies why one member references another.
type MemberDependencyKind uint8

const (
	MemberDependencyValue MemberDependencyKind = 1 << iota
	MemberDependencyType
)

// MemberDependencyReference preserves the exact AST reference and its semantic role.
type MemberDependencyReference struct {
	Node ast.Node
	Kind MemberDependencyKind
}

// MemberDependency describes one member's dependency on another declaration.
type MemberDependency struct {
	Source *ast.SectionMember
	Target *ast.SectionMember
	References []ast.Node
	ValueReferences []ast.Node
	TypeReferences []ast.Node
	ReferenceDetails []MemberDependencyReference
}

type Resolution struct {
	Model      *SemanticModel
	Global     *Scope
	Sections   map[*ast.Section]*Scope
	Bindings map[*ast.Identifier]*Symbol
	NodeBindings map[ast.Node]*Binding
	// DeclarationSymbols maps declaration AST nodes to their canonical symbols.
	DeclarationSymbols map[ast.Node]*Symbol
	// References maps declaration AST nodes to the identifier/access nodes bound to them.
	References map[ast.Node][]ast.Node
	Captures map[*ast.FunctionExpr][]*Symbol
	// SectionDependencies and SectionDependents preserve first-seen source order.
	SectionDependencies map[*ast.Section][]*ast.Section
	SectionDependents map[*ast.Section][]*ast.Section
	dependencyReferences map[*ast.Section]map[*ast.Section][]ast.Node
	// Member dependency indexes include intra-section references.
	MemberDependencies map[*ast.SectionMember][]*ast.SectionMember
	MemberDependents map[*ast.SectionMember][]*ast.SectionMember
	memberDependencyReferences map[*ast.SectionMember]map[*ast.SectionMember][]ast.Node
	memberDependencyValueReferences map[*ast.SectionMember]map[*ast.SectionMember][]ast.Node
	memberDependencyTypeReferences map[*ast.SectionMember]map[*ast.SectionMember][]ast.Node
	memberDependencyReferenceDetails map[*ast.SectionMember]map[*ast.SectionMember][]MemberDependencyReference
	currentMember *ast.SectionMember
	currentDependencyKind MemberDependencyKind
	Diagnostics []Diagnostic
}

// Resolve builds lexical scopes and binds identifier-expression nodes.
// Builtin names are supplied by the caller so the semantic package does not
// silently assume a partial or version-dependent standard-library inventory.
func Resolve(program *ast.Program, builtins ...string) *Resolution {
	return resolve(program, nil, builtins)
}

// ResolveWithRegistry resolves a program with a versioned, explicit builtin
// registry. A nil registry is equivalent to an empty registry.
func ResolveWithRegistry(program *ast.Program, registry *BuiltinRegistry) *Resolution {
	return resolve(program, registry, nil)
}

func resolve(program *ast.Program, registry *BuiltinRegistry, legacyBuiltins []string) *Resolution {
	model := BuildSemanticModel(program)
	result := &Resolution{
		Model:    model,
		Global:   &Scope{Kind: ScopeGlobal, Symbols: make(map[string]*Symbol)},
		Sections: make(map[*ast.Section]*Scope),
		Bindings: make(map[*ast.Identifier]*Symbol),
		NodeBindings: make(map[ast.Node]*Binding),
		DeclarationSymbols: make(map[ast.Node]*Symbol),
		References: make(map[ast.Node][]ast.Node),
		Captures: make(map[*ast.FunctionExpr][]*Symbol),
		SectionDependencies: make(map[*ast.Section][]*ast.Section),
		SectionDependents: make(map[*ast.Section][]*ast.Section),
		dependencyReferences: make(map[*ast.Section]map[*ast.Section][]ast.Node),
		MemberDependencies: make(map[*ast.SectionMember][]*ast.SectionMember),
		MemberDependents: make(map[*ast.SectionMember][]*ast.SectionMember),
		memberDependencyReferences: make(map[*ast.SectionMember]map[*ast.SectionMember][]ast.Node),
		memberDependencyValueReferences: make(map[*ast.SectionMember]map[*ast.SectionMember][]ast.Node),
		memberDependencyTypeReferences: make(map[*ast.SectionMember]map[*ast.SectionMember][]ast.Node),
		memberDependencyReferenceDetails: make(map[*ast.SectionMember]map[*ast.SectionMember][]MemberDependencyReference),
	}
	if program == nil {
		return result
	}

	shared := model.Shared
	sharedByDeclaration := make(map[ast.Node]*Symbol, len(model.OrderedShared))
	for _, symbol := range model.SharedSymbolsInOrder() {
		if symbol != nil && symbol.Declaration != nil { sharedByDeclaration[symbol.Declaration] = symbol }
	}
	sectionSymbols := make(map[string]*Symbol, len(model.Sections))
	for _, section := range model.SectionsInOrder() {
		if section == nil || section.Name == nil { continue }
		name := section.Name.Name
		if _, exists := sectionSymbols[name]; !exists {
			symbol := &Symbol{Name: name, Kind: SymbolSection, Declaration: section, Section: section}
			sectionSymbols[name] = symbol
			result.registerDeclaration(symbol)
		}
	}

	// A name is entered into the global environment only when it has one
	// shared definition. Ambiguous names are diagnosed at their use sites.
	for _, symbol := range model.SharedSymbolsInOrder() {
		if len(shared[symbol.Name]) == 1 {
			result.Global.Define(symbol)
			result.registerDeclaration(symbol)
		}
	}
	if registry != nil {
		for _, descriptor := range registry.Descriptors() {
			if _, hasShared := shared[descriptor.Name]; hasShared { continue }
			copy := descriptor
			symbol := &Symbol{Name: descriptor.Name, Kind: SymbolBuiltin, Builtin: &copy, BuiltinRegistryVersion: registry.Version()}
			if result.Global.Define(symbol) { result.registerDeclaration(symbol) }
		}
	}
	for _, name := range legacyBuiltins {
		if _, hasShared := shared[name]; hasShared { continue }
		if _, exists := result.Global.Symbols[name]; !exists {
			symbol := &Symbol{Name: name, Kind: SymbolBuiltin}
			if result.Global.Define(symbol) { result.registerDeclaration(symbol) }
		}
	}

	// Build every section scope before resolving any member expression.
	// This makes forward Section!Member references bind to the exact symbol
	// object stored in the target section's lexical scope.
	for _, section := range program.Sections {
		if section == nil {
			continue
		}
		scope := &Scope{Parent: result.Global, Kind: ScopeSection, OwnerSection: section, Symbols: make(map[string]*Symbol)}
		result.Sections[section] = scope
		for _, member := range model.MembersInOrder(section) {
			if member == nil || member.Name == nil { continue }
			symbol := sharedByDeclaration[member]
			if symbol == nil {
				symbol = &Symbol{
					Name: member.Name.Name, Kind: SymbolSectionMember,
					Declaration: member, Section: section, Shared: member.Shared,
				}
			}
			if scope.Define(symbol) { result.registerDeclaration(symbol) }
		}
	}
	// Resolve expressions only after the complete section-scope graph exists.
	for _, section := range program.Sections {
		if section == nil {
			continue
		}
		scope := result.Sections[section]
		for _, member := range section.Members {
			if member != nil {
				result.currentMember = member
				resolveExpr(member.Value, scope, result, shared, sectionSymbols)
				result.currentMember = nil
			}
		}
	}
	if program.Expression != nil {
		resolveExpr(program.Expression, result.Global, result, shared, sectionSymbols)
	}
	result.Diagnostics = classifyDiagnostics(result.Diagnostics)
	return result
}


// recordCapture records every function environment that must retain an
// outer binding. A nested closure may reference a value that its enclosing
// function never mentions directly; each intervening closure must therefore
// carry that value until the inner closure is created.
func (r *Resolution) recordCapture(referenceScope, declarationScope *Scope, symbol *Symbol) {
	if r == nil || symbol == nil || declarationScope == nil { return }
	if symbol.Kind != SymbolLetBinding && symbol.Kind != SymbolParameter && symbol.Kind != SymbolEach { return }
	for current := referenceScope; current != nil; current = current.Parent {
		if current.Kind != ScopeFunction { continue }
		// A function only needs to capture bindings that already exist outside
		// its activation scope. Locals declared inside an enclosing function
		// belong to that activation and must not become captures of the parent.
		isOuter := false
		for ancestor := current.Parent; ancestor != nil; ancestor = ancestor.Parent {
			if ancestor == declarationScope { isOuter = true; break }
		}
		if !isOuter { continue }
		function, ok := current.Owner.(*ast.FunctionExpr)
		if !ok || function == nil { continue }
		alreadyCaptured := false
		for _, existing := range r.Captures[function] {
			if existing == symbol { alreadyCaptured = true; break }
		}
		if !alreadyCaptured { r.Captures[function] = append(r.Captures[function], symbol) }
	}
}

// CapturedSymbols returns captured symbols in first-reference order.
func (r *Resolution) CapturedSymbols(function *ast.FunctionExpr) []*Symbol {
	if r == nil || function == nil { return nil }
	return append([]*Symbol(nil), r.Captures[function]...)
}

func resolveIdentifier(identifier *ast.Identifier, scope *Scope, result *Resolution, shared map[string][]*Symbol) {
	if identifier == nil || scope == nil {
		return
	}
	if symbol, declarationScope, ok := scope.LookupScope(identifier.Name); ok {
		result.bindReference(identifier, symbol, BindingIdentifier, scope)
		result.recordCapture(scope, declarationScope, symbol)
		if _, ok := symbol.Declaration.(*ast.SectionMember); ok {
			result.recordSectionDependency(scope, symbol.Section, identifier)
		}
		return
	}
	if definitions := shared[identifier.Name]; len(definitions) > 1 {
		result.Diagnostics = append(result.Diagnostics, Diagnostic{
			Message: "ambiguous shared member reference: " + identifier.Name,
			Span: identifier.GetSpan(),
			MemberName: identifier.Name,
			Related: sharedRelated(shared[identifier.Name]),
		})
	}
}

func resolveExpr(expr ast.Expr, scope *Scope, result *Resolution, shared map[string][]*Symbol, sections map[string]*Symbol) {
	if expr == nil {
		return
	}
	switch node := expr.(type) {
	case *ast.Identifier:
		resolveIdentifier(node, scope, result, shared)
	case *ast.ParenthesizedExpr:
		resolveExpr(node.Expression, scope, result, shared, sections)
	case *ast.LetExpr:
		// M let bindings are mutually visible, including in their own values.
		child := &Scope{Parent: scope, Kind: ScopeLet, Symbols: make(map[string]*Symbol)}
		for _, binding := range node.Bindings {
			if binding != nil && binding.Name != nil {
				symbol := &Symbol{Name: binding.Name.Name, Kind: SymbolLetBinding, Declaration: binding}
				if child.Define(symbol) {
					result.bindDeclaration(binding, symbol, BindingLetDeclaration, child)
				}
			}
		}
		for _, binding := range node.Bindings {
			if binding != nil {
				resolveExpr(binding.Value, child, result, shared, sections)
			}
		}
		resolveExpr(node.In, child, result, shared, sections)
	case *ast.IfExpr:
		resolveExpr(node.Condition, scope, result, shared, sections)
		resolveExpr(node.Then, scope, result, shared, sections)
		resolveExpr(node.Else, scope, result, shared, sections)
	case *ast.UnaryExpr:
		resolveExpr(node.Operand, scope, result, shared, sections)
	case *ast.BinaryExpr:
		resolveExpr(node.Left, scope, result, shared, sections)
		resolveExpr(node.Right, scope, result, shared, sections)
	case *ast.AsExpr:
		resolveExpr(node.Expression, scope, result, shared, sections)
		resolveType(node.Type, scope, result, shared, sections)
	case *ast.IsExpr:
		resolveExpr(node.Expression, scope, result, shared, sections)
		resolveType(node.Type, scope, result, shared, sections)
	case *ast.TypeValueExpr:
		resolveType(node.Type, scope, result, shared, sections)
	case *ast.MetadataExpr:
		resolveExpr(node.Expression, scope, result, shared, sections)
		resolveExpr(node.Metadata, scope, result, shared, sections)
	case *ast.EachExpr:
		child := &Scope{Parent: scope, Kind: ScopeEach, Symbols: map[string]*Symbol{
			"_": {Name: "_", Kind: SymbolEach, Declaration: node},
		}}
		result.bindDeclaration(node, child.Symbols["_"], BindingEach, child)
		resolveExpr(node.Expression, child, result, shared, sections)
	case *ast.FunctionExpr:
		child := &Scope{Parent: scope, Kind: ScopeFunction, Owner: node, Symbols: make(map[string]*Symbol)}
		for _, parameter := range node.Parameters {
			if parameter != nil && parameter.Name != nil {
				symbol := &Symbol{Name: parameter.Name.Name, Kind: SymbolParameter, Declaration: parameter}
				if child.Define(symbol) {
					result.bindDeclaration(parameter, symbol, BindingParameterDeclaration, child)
				}
			}
		}
		resolveType(node.ReturnType, child, result, shared, sections)
		for _, parameter := range node.Parameters {
			if parameter != nil {
				resolveType(parameter.Type, child, result, shared, sections)
			}
		}
		resolveExpr(node.Body, child, result, shared, sections)
	case *ast.InvokeExpr:
		resolveExpr(node.Function, scope, result, shared, sections)
		for _, argument := range node.Arguments {
			if argument != nil {
				resolveExpr(argument.Value, scope, result, shared, sections)
			}
		}
	case *ast.FieldAccessExpr:
		resolveExpr(node.Target, scope, result, shared, sections)
	case *ast.ProjectionExpr:
		resolveExpr(node.Target, scope, result, shared, sections)
	case *ast.ItemAccessExpr:
		resolveExpr(node.Target, scope, result, shared, sections)
		resolveExpr(node.Item, scope, result, shared, sections)
	case *ast.ListExpr:
		for _, item := range node.Items { resolveExpr(item, scope, result, shared, sections) }
	case *ast.ListRangeExpr:
		resolveExpr(node.Start, scope, result, shared, sections)
		resolveExpr(node.End, scope, result, shared, sections)
	case *ast.SectionAccessExpr:
		sectionName, ok := node.Section.(*ast.Identifier)
		if !ok || sectionName == nil || node.Member == nil { return }
		if sectionSymbol, exists := sections[sectionName.Name]; exists {
			result.bindReference(sectionName, sectionSymbol, BindingIdentifier, scope)
			target := sectionSymbol.Section
			if targetScope := result.Sections[target]; targetScope != nil {
				if symbol, exists := targetScope.Symbols[node.Member.Name]; exists {
					result.bindReference(node.Member, symbol, BindingIdentifier, scope)
					result.bindReference(node, symbol, BindingSectionAccess, scope)
					result.recordSectionDependency(scope, symbol.Section, node)
					return
				}
			}
		}
	case *ast.RecordExpr:
		for _, field := range node.Fields {
			if field != nil { resolveExpr(field.Value, scope, result, shared, sections) }
		}
	case *ast.ErrorExpr:
		resolveExpr(node.Reason, scope, result, shared, sections)
	case *ast.TryExpr:
		resolveExpr(node.Expression, scope, result, shared, sections)
		resolveExpr(node.Otherwise, scope, result, shared, sections)
		if node.Catch != nil { resolveExpr(node.Catch, scope, result, shared, sections) }
	}
}

func resolveType(typ ast.TypeExpr, scope *Scope, result *Resolution, shared map[string][]*Symbol, sections map[string]*Symbol) {
	if result != nil {
		previous := result.currentDependencyKind
		result.currentDependencyKind = MemberDependencyType
		defer func() { result.currentDependencyKind = previous }()
	}
	switch node := typ.(type) {
	case *ast.TypeFromExpression:
		resolveExpr(node.Expression, scope, result, shared, sections)
	case *ast.NullableType:
		resolveType(node.Inner, scope, result, shared, sections)
	case *ast.ListType:
		resolveType(node.Item, scope, result, shared, sections)
	case *ast.RecordType:
		for _, field := range node.Fields { if field != nil { resolveType(field.Type, scope, result, shared, sections) } }
	case *ast.FunctionType:
		for _, parameter := range node.Parameters { if parameter != nil { resolveType(parameter.Type, scope, result, shared, sections) } }
		resolveType(node.Return, scope, result, shared, sections)
	case *ast.TableType:
		resolveType(node.Row, scope, result, shared, sections)
	}
}



// registerDeclaration records the canonical symbol associated with a declaration.
func (r *Resolution) registerDeclaration(symbol *Symbol) {
	if r == nil || symbol == nil || symbol.Declaration == nil { return }
	if r.DeclarationSymbols == nil { r.DeclarationSymbols = make(map[ast.Node]*Symbol) }
	r.DeclarationSymbols[symbol.Declaration] = symbol
}

// bindDeclaration records a declaration node without adding it to the reference index.
func (r *Resolution) bindDeclaration(node ast.Node, symbol *Symbol, kind BindingKind, scope *Scope) {
	if r == nil || node == nil || symbol == nil { return }
	r.registerDeclaration(symbol)
	if r.NodeBindings == nil { r.NodeBindings = make(map[ast.Node]*Binding) }
	r.NodeBindings[node] = &Binding{Node: node, Symbol: symbol, Kind: kind, Scope: scope}
}

// bindReference records a reference and its reverse edge to the declaration.
func (r *Resolution) bindReference(node ast.Node, symbol *Symbol, kind BindingKind, scope *Scope) {
	if r == nil || node == nil || symbol == nil { return }
	r.registerDeclaration(symbol)
	if r.NodeBindings == nil { r.NodeBindings = make(map[ast.Node]*Binding) }
	r.NodeBindings[node] = &Binding{Node: node, Symbol: symbol, Kind: kind, Scope: scope}
	if identifier, ok := node.(*ast.Identifier); ok {
		if r.Bindings == nil { r.Bindings = make(map[*ast.Identifier]*Symbol) }
		r.Bindings[identifier] = symbol
	}
	if symbol.Declaration != nil {
		if r.References == nil { r.References = make(map[ast.Node][]ast.Node) }
		r.References[symbol.Declaration] = append(r.References[symbol.Declaration], node)
		if identifier, ok := node.(*ast.Identifier); ok {
			if target, ok := symbol.Declaration.(*ast.SectionMember); ok {
				r.recordMemberDependency(r.currentMember, target, identifier, r.currentDependencyKind)
			}
		}
	}
}


 // recordMemberDependency adds a declaration-level edge for a bound member name.
func (r *Resolution) recordMemberDependency(source, target *ast.SectionMember, reference ast.Node, kind MemberDependencyKind) {
	if r == nil || source == nil || target == nil || reference == nil { return }
	if kind == 0 { kind = MemberDependencyValue }
	if r.memberDependencyReferences == nil {
		r.memberDependencyReferences = make(map[*ast.SectionMember]map[*ast.SectionMember][]ast.Node)
	}
	if r.memberDependencyReferences[source] == nil {
		r.memberDependencyReferences[source] = make(map[*ast.SectionMember][]ast.Node)
	}
	if _, exists := r.memberDependencyReferences[source][target]; !exists {
		r.MemberDependencies[source] = append(r.MemberDependencies[source], target)
		r.MemberDependents[target] = append(r.MemberDependents[target], source)
	}
	r.memberDependencyReferences[source][target] = append(r.memberDependencyReferences[source][target], reference)
	if r.memberDependencyReferenceDetails[source] == nil { r.memberDependencyReferenceDetails[source] = make(map[*ast.SectionMember][]MemberDependencyReference) }
	if r.memberDependencyReferenceDetails[source][target] == nil { r.memberDependencyReferenceDetails[source][target] = make([]MemberDependencyReference, 0, 1) }
	r.memberDependencyReferenceDetails[source][target] = append(r.memberDependencyReferenceDetails[source][target], MemberDependencyReference{Node: reference, Kind: kind})
	if kind&MemberDependencyType != 0 {
		if r.memberDependencyTypeReferences[source] == nil { r.memberDependencyTypeReferences[source] = make(map[*ast.SectionMember][]ast.Node) }
		r.memberDependencyTypeReferences[source][target] = append(r.memberDependencyTypeReferences[source][target], reference)
	}
	if kind&MemberDependencyValue != 0 {
		if r.memberDependencyValueReferences[source] == nil { r.memberDependencyValueReferences[source] = make(map[*ast.SectionMember][]ast.Node) }
		r.memberDependencyValueReferences[source][target] = append(r.memberDependencyValueReferences[source][target], reference)
	}
}

// MemberDependenciesOf returns direct member dependencies and their reference sites.
func (r *Resolution) MemberDependenciesOf(member *ast.SectionMember) []MemberDependency {
	if r == nil || member == nil { return nil }
	result := make([]MemberDependency, 0, len(r.MemberDependencies[member]))
	for _, target := range r.MemberDependencies[member] {
		result = append(result, MemberDependency{
			Source: member, Target: target,
			References: append([]ast.Node(nil), r.memberDependencyReferences[member][target]...),
			ValueReferences: append([]ast.Node(nil), r.memberDependencyValueReferences[member][target]...),
			TypeReferences: append([]ast.Node(nil), r.memberDependencyTypeReferences[member][target]...),
			ReferenceDetails: append([]MemberDependencyReference(nil), r.memberDependencyReferenceDetails[member][target]...),
		})
	}
	return result
}

// MemberDependentsOf returns members that directly reference member.
func (r *Resolution) MemberDependentsOf(member *ast.SectionMember) []*ast.SectionMember {
	if r == nil || member == nil { return nil }
	return append([]*ast.SectionMember(nil), r.MemberDependents[member]...)
}

// AffectedMembers returns the changed declaration and all transitive dependents.
func (r *Resolution) AffectedMembers(changed *ast.SectionMember) []*ast.SectionMember {
	if r == nil || changed == nil { return nil }
	seen := map[*ast.SectionMember]struct{}{changed: {}}
	queue := []*ast.SectionMember{changed}
	result := make([]*ast.SectionMember, 0, 1)
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		result = append(result, current)
		for _, dependent := range r.MemberDependents[current] {
			if _, exists := seen[dependent]; exists { continue }
			seen[dependent] = struct{}{}
			queue = append(queue, dependent)
		}
	}
	return result
}

// AffectedMembersByKind returns the changed member and only dependents whose
// direct dependency edge contains one of the requested kinds. The filter is
// applied at every traversal step, producing the minimal reachable closure.
func (r *Resolution) AffectedMembersByKind(changed *ast.SectionMember, kinds MemberDependencyKind) []*ast.SectionMember {
	if r == nil || changed == nil || kinds == 0 { return nil }
	seen := map[*ast.SectionMember]struct{}{changed: {}}
	queue := []*ast.SectionMember{changed}
	result := make([]*ast.SectionMember, 0, 1)
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		result = append(result, current)
		for _, dependent := range r.MemberDependents[current] {
			if _, exists := seen[dependent]; exists { continue }
			var edgeKinds MemberDependencyKind
			if len(r.memberDependencyValueReferences[dependent][current]) > 0 { edgeKinds |= MemberDependencyValue }
			if len(r.memberDependencyTypeReferences[dependent][current]) > 0 { edgeKinds |= MemberDependencyType }
			if edgeKinds&kinds == 0 { continue }
			seen[dependent] = struct{}{}
			queue = append(queue, dependent)
		}
	}
	return result
}

// recordSectionDependency adds a cross-section edge for a resolved reference.
 // The edge and its reference list retain deterministic AST traversal order.
 func (r *Resolution) recordSectionDependency(scope *Scope, target *ast.Section, reference ast.Node) {
 	if r == nil || scope == nil || target == nil || reference == nil { return }
 	var source *ast.Section
	for current := scope; current != nil; current = current.Parent {
		if current.Kind == ScopeSection {
			source = current.OwnerSection
			break
		}
	}
	if source == nil || source == target { return }
 	if r.dependencyReferences == nil { r.dependencyReferences = make(map[*ast.Section]map[*ast.Section][]ast.Node) }
 	if r.dependencyReferences[source] == nil { r.dependencyReferences[source] = make(map[*ast.Section][]ast.Node) }
 	if _, exists := r.dependencyReferences[source][target]; !exists {
 		r.SectionDependencies[source] = append(r.SectionDependencies[source], target)
 		r.SectionDependents[target] = append(r.SectionDependents[target], source)
 	}
 	r.dependencyReferences[source][target] = append(r.dependencyReferences[source][target], reference)
 }

 // DependenciesOf returns the direct Section dependencies and their reference sites.
 func (r *Resolution) DependenciesOf(section *ast.Section) []SectionDependency {
 	if r == nil || section == nil { return nil }
 	result := make([]SectionDependency, 0, len(r.SectionDependencies[section]))
 	for _, target := range r.SectionDependencies[section] {
 		result = append(result, SectionDependency{
 			Source: section, Target: target,
 			References: append([]ast.Node(nil), r.dependencyReferences[section][target]...),
 		})
 	}
 	return result
 }

 // DependentsOf returns the sections that directly depend on section.
 func (r *Resolution) DependentsOf(section *ast.Section) []*ast.Section {
 	if r == nil || section == nil { return nil }
 	return append([]*ast.Section(nil), r.SectionDependents[section]...)
 }


 // AffectedSections returns the changed section and all transitive dependents.
 // Breadth-first traversal preserves deterministic first-seen dependency order.
 func (r *Resolution) AffectedSections(changed *ast.Section) []*ast.Section {
 	if r == nil || changed == nil { return nil }
 	seen := map[*ast.Section]struct{}{changed: {}}
 	queue := []*ast.Section{changed}
 	result := make([]*ast.Section, 0, 1)
 	for len(queue) > 0 {
 		current := queue[0]
 		queue = queue[1:]
 		result = append(result, current)
 		for _, dependent := range r.SectionDependents[current] {
 			if _, exists := seen[dependent]; exists { continue }
 			seen[dependent] = struct{}{}
 			queue = append(queue, dependent)
 		}
 	}
 	return result
 }


 // DependencyOrder returns Sections in dependency-first order. Sections blocked
 // by a dependency cycle are omitted from order and reported in cycles.
 // Both outputs preserve the source order of the program wherever choices exist.
 func (r *Resolution) DependencyOrder() (order []*ast.Section, cycles [][]*ast.Section) {
 	if r == nil || r.Model == nil { return nil, nil }
 	sections := r.Model.SectionsInOrder()
 	position := make(map[*ast.Section]int, len(sections))
 	remaining := make(map[*ast.Section]int, len(sections))
 	for i, section := range sections { position[section] = i }
 	for _, section := range sections {
 		for _, dependency := range r.SectionDependencies[section] {
 			if _, exists := position[dependency]; exists { remaining[section]++ }
 		}
 	}
 	ready := make([]*ast.Section, 0, len(sections))
 	for _, section := range sections { if remaining[section] == 0 { ready = append(ready, section) } }
 	for len(ready) > 0 {
 		current := ready[0]
 		ready = ready[1:]
 		order = append(order, current)
 		for _, dependent := range r.SectionDependents[current] {
 			if _, exists := position[dependent]; !exists { continue }
 			remaining[dependent]--
 			if remaining[dependent] == 0 {
 				insertAt := len(ready)
 				for i, candidate := range ready {
 					if position[dependent] < position[candidate] { insertAt = i; break }
 				}
 				ready = append(ready, nil)
 				copy(ready[insertAt+1:], ready[insertAt:])
 				ready[insertAt] = dependent
 			}
 		}
 	}
 	cycles = r.dependencyCycles(sections, position)
 	return order, cycles
 }

 // dependencyCycles returns strongly connected components containing a cycle.
 // Members within each component and components themselves follow source order.
 func (r *Resolution) dependencyCycles(sections []*ast.Section, position map[*ast.Section]int) [][]*ast.Section {
 	index := 0
 	indices := make(map[*ast.Section]int, len(sections))
 	lowlink := make(map[*ast.Section]int, len(sections))
 	onStack := make(map[*ast.Section]bool, len(sections))
 	var stack []*ast.Section
 	var cycles [][]*ast.Section
 	var visit func(*ast.Section)
 	visit = func(section *ast.Section) {
 		index++
 		indices[section], lowlink[section] = index, index
 		stack = append(stack, section)
 		onStack[section] = true
 		for _, target := range r.SectionDependencies[section] {
 			if _, exists := position[target]; !exists { continue }
 			if indices[target] == 0 {
 				visit(target)
 				if lowlink[target] < lowlink[section] { lowlink[section] = lowlink[target] }
 			} else if onStack[target] && indices[target] < lowlink[section] {
 				lowlink[section] = indices[target]
 			}
 		}
 		if lowlink[section] != indices[section] { return }
 		var component []*ast.Section
 		for {
 			last := stack[len(stack)-1]
 			stack = stack[:len(stack)-1]
 			onStack[last] = false
 			component = append(component, last)
 			if last == section { break }
 		}
 		if len(component) == 1 {
 			selfCycle := false
 			for _, target := range r.SectionDependencies[component[0]] {
 				if target == component[0] { selfCycle = true; break }
 			}
 			if !selfCycle { return }
 		}
 		for i := 1; i < len(component); i++ {
 			for j := i; j > 0 && position[component[j]] < position[component[j-1]]; j-- {
 				component[j], component[j-1] = component[j-1], component[j]
 			}
 		}
 		cycles = append(cycles, component)
 	}
 	for _, section := range sections { if indices[section] == 0 { visit(section) } }
 	for i := 1; i < len(cycles); i++ {
 		for j := i; j > 0 && position[cycles[j][0]] < position[cycles[j-1][0]]; j-- {
 			cycles[j], cycles[j-1] = cycles[j-1], cycles[j]
 		}
 	}
 	return cycles
 }

// MemberDependencyOrder returns members in dependency-first order and cyclic
// strongly connected components. Members blocked by a cycle are omitted.
func (r *Resolution) MemberDependencyOrder() (order []*ast.SectionMember, cycles [][]*ast.SectionMember) {
	if r == nil || r.Model == nil { return nil, nil }
	var members []*ast.SectionMember
	position := make(map[*ast.SectionMember]int)
	for _, section := range r.Model.SectionsInOrder() {
		for _, member := range r.Model.MembersInOrder(section) {
			if member == nil { continue }
			if _, exists := position[member]; exists { continue }
			position[member] = len(members)
			members = append(members, member)
		}
	}
	remaining := make(map[*ast.SectionMember]int, len(members))
	for _, member := range members {
		for _, dependency := range r.MemberDependencies[member] {
			if _, exists := position[dependency]; exists { remaining[member]++ }
		}
	}
	ready := make([]*ast.SectionMember, 0, len(members))
	for _, member := range members { if remaining[member] == 0 { ready = append(ready, member) } }
	for len(ready) > 0 {
		current := ready[0]
		ready = ready[1:]
		order = append(order, current)
		for _, dependent := range r.MemberDependents[current] {
			if _, exists := position[dependent]; !exists { continue }
			remaining[dependent]--
			if remaining[dependent] != 0 { continue }
			insertAt := len(ready)
			for i, candidate := range ready {
				if position[dependent] < position[candidate] { insertAt = i; break }
			}
			ready = append(ready, nil)
			copy(ready[insertAt+1:], ready[insertAt:])
			ready[insertAt] = dependent
		}
	}
	cycles = r.memberDependencyCycles(members, position)
	return order, cycles
}

// memberDependencyCycles returns deterministic cyclic strongly connected components.
func (r *Resolution) memberDependencyCycles(members []*ast.SectionMember, position map[*ast.SectionMember]int) [][]*ast.SectionMember {
	index := 0
	indices := make(map[*ast.SectionMember]int, len(members))
	lowlink := make(map[*ast.SectionMember]int, len(members))
	onStack := make(map[*ast.SectionMember]bool, len(members))
	var stack []*ast.SectionMember
	var cycles [][]*ast.SectionMember
	var visit func(*ast.SectionMember)
	visit = func(member *ast.SectionMember) {
		index++
		indices[member], lowlink[member] = index, index
		stack = append(stack, member)
		onStack[member] = true
		for _, target := range r.MemberDependencies[member] {
			if _, exists := position[target]; !exists { continue }
			if indices[target] == 0 {
				visit(target)
				if lowlink[target] < lowlink[member] { lowlink[member] = lowlink[target] }
			} else if onStack[target] && indices[target] < lowlink[member] {
				lowlink[member] = indices[target]
			}
		}
		if lowlink[member] != indices[member] { return }
		var component []*ast.SectionMember
		for {
			last := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			onStack[last] = false
			component = append(component, last)
			if last == member { break }
		}
		if len(component) == 1 {
			selfCycle := false
			for _, target := range r.MemberDependencies[component[0]] {
				if target == component[0] { selfCycle = true; break }
			}
			if !selfCycle { return }
		}
		for i := 1; i < len(component); i++ {
			for j := i; j > 0 && position[component[j]] < position[component[j-1]]; j-- {
				component[j], component[j-1] = component[j-1], component[j]
			}
		}
		cycles = append(cycles, component)
	}
	for _, member := range members { if indices[member] == 0 { visit(member) } }
	for i := 1; i < len(cycles); i++ {
		for j := i; j > 0 && position[cycles[j][0]] < position[cycles[j-1][0]]; j-- {
			cycles[j], cycles[j-1] = cycles[j-1], cycles[j]
		}
	}
	return cycles
}

// SymbolFor returns the canonical symbol bound to an AST node.
func (r *Resolution) SymbolFor(node ast.Node) (*Symbol, bool) {
	if r == nil || node == nil { return nil, false }
	if binding, ok := r.NodeBindings[node]; ok && binding != nil && binding.Symbol != nil {
		return binding.Symbol, true
	}
	if declaration, ok := r.DeclarationSymbols[node]; ok && declaration != nil { return declaration, true }
	return nil, false
}

// ReferencesTo returns a copy of the reference nodes bound to declaration.
func (r *Resolution) ReferencesTo(declaration ast.Node) []ast.Node {
	if r == nil || declaration == nil { return nil }
	return append([]ast.Node(nil), r.References[declaration]...)
}

// AllDiagnostics returns model and resolver diagnostics in stable first-seen
// order, removing duplicate findings reported by both semantic passes.
func (r *Resolution) AllDiagnostics() []Diagnostic {
	if r == nil { return nil }
	var all []Diagnostic
	if r.Model != nil { all = append(all, cloneDiagnostics(r.Model.Diagnostics)...)}
	all = append(all, cloneDiagnostics(r.Diagnostics)...)
	seen := make(map[diagnosticKey]struct{}, len(all))
	result := make([]Diagnostic, 0, len(all))
	for _, diagnostic := range all {
		key := diagnosticKey{code: diagnostic.Code, start: diagnostic.Span.Start.Offset, end: diagnostic.Span.End.Offset}
		if _, exists := seen[key]; exists { continue }
		seen[key] = struct{}{}
		result = append(result, diagnostic)
	}
	return result
}

type diagnosticKey struct {
	code DiagnosticCode
	start int
	end int
}


// Snapshot returns an independently mutable resolution container. AST nodes
// retain canonical identity; scopes, symbols, bindings, dependency indexes,
// and diagnostics are copied. Shared symbols keep one cloned identity across
// the model, scope tables, declaration indexes, and binding records.
func (r *Resolution) Snapshot() *Resolution {
	if r == nil { return nil }
	return r.snapshotWithModel(r.Model.Snapshot())
}

func (r *Resolution) snapshotWithModel(model *SemanticModel) *Resolution {
	if r == nil { return nil }
	result := &Resolution{
		Model: model,
		Sections: make(map[*ast.Section]*Scope, len(r.Sections)),
		Bindings: make(map[*ast.Identifier]*Symbol, len(r.Bindings)),
		NodeBindings: make(map[ast.Node]*Binding, len(r.NodeBindings)),
		DeclarationSymbols: make(map[ast.Node]*Symbol, len(r.DeclarationSymbols)),
		References: make(map[ast.Node][]ast.Node, len(r.References)),
		SectionDependencies: cloneSectionSliceMap(r.SectionDependencies),
		SectionDependents: cloneSectionSliceMap(r.SectionDependents),
		dependencyReferences: cloneSectionNodeMap(r.dependencyReferences),
		MemberDependencies: cloneMemberSliceMap(r.MemberDependencies),
		MemberDependents: cloneMemberSliceMap(r.MemberDependents),
		memberDependencyReferences: cloneMemberNodeMap(r.memberDependencyReferences),
		memberDependencyValueReferences: cloneMemberNodeMap(r.memberDependencyValueReferences),
		memberDependencyTypeReferences: cloneMemberNodeMap(r.memberDependencyTypeReferences),
		memberDependencyReferenceDetails: cloneMemberReferenceDetailsMap(r.memberDependencyReferenceDetails),
		currentMember: r.currentMember,
		currentDependencyKind: r.currentDependencyKind,
		Diagnostics: cloneDiagnostics(r.Diagnostics),
	}
	symbols := make(map[*Symbol]*Symbol)
	cloneSymbol := func(source *Symbol) *Symbol {
		if source == nil { return nil }
		if cloned, ok := symbols[source]; ok { return cloned }
		value := source.Snapshot()
		cloned := &value
		symbols[source] = cloned
		return cloned
	}
	if r.Model != nil {
		for index, source := range r.Model.OrderedShared {
			if source != nil && index < len(result.Model.OrderedShared) {
				symbols[source] = result.Model.OrderedShared[index]
			}
		}
	}
	// Clone the complete lexical scope graph before copying bindings.
	scopes := make(map[*Scope]*Scope)
	var cloneScope func(*Scope) *Scope
	cloneScope = func(source *Scope) *Scope {
		if source == nil { return nil }
		if cloned, ok := scopes[source]; ok { return cloned }
		cloned := &Scope{Kind: source.Kind, OwnerSection: source.OwnerSection, Symbols: make(map[string]*Symbol, len(source.Symbols))}
		scopes[source] = cloned
		cloned.Parent = cloneScope(source.Parent)
		for name, symbol := range source.Symbols { cloned.Symbols[name] = cloneSymbol(symbol) }
		return cloned
	}
	result.Global = cloneScope(r.Global)
	for section, scope := range r.Sections { result.Sections[section] = cloneScope(scope) }
	for identifier, symbol := range r.Bindings { result.Bindings[identifier] = cloneSymbol(symbol) }
	for node, symbol := range r.DeclarationSymbols { result.DeclarationSymbols[node] = cloneSymbol(symbol) }
	for node, binding := range r.NodeBindings {
		if binding == nil { result.NodeBindings[node] = nil; continue }
		result.NodeBindings[node] = &Binding{Node: binding.Node, Symbol: cloneSymbol(binding.Symbol), Kind: binding.Kind, Scope: cloneScope(binding.Scope)}
	}
	for declaration, references := range r.References { result.References[declaration] = append([]ast.Node(nil), references...) }
	return result
}

func cloneSectionSliceMap(source map[*ast.Section][]*ast.Section) map[*ast.Section][]*ast.Section {
	if source == nil { return nil }
	result := make(map[*ast.Section][]*ast.Section, len(source))
	for key, values := range source { result[key] = append([]*ast.Section(nil), values...) }
	return result
}

func cloneMemberSliceMap(source map[*ast.SectionMember][]*ast.SectionMember) map[*ast.SectionMember][]*ast.SectionMember {
	if source == nil { return nil }
	result := make(map[*ast.SectionMember][]*ast.SectionMember, len(source))
	for key, values := range source { result[key] = append([]*ast.SectionMember(nil), values...) }
	return result
}

func cloneSectionNodeMap(source map[*ast.Section]map[*ast.Section][]ast.Node) map[*ast.Section]map[*ast.Section][]ast.Node {
	if source == nil { return nil }
	result := make(map[*ast.Section]map[*ast.Section][]ast.Node, len(source))
	for key, nested := range source {
		cloned := make(map[*ast.Section][]ast.Node, len(nested))
		for target, nodes := range nested { cloned[target] = append([]ast.Node(nil), nodes...) }
		result[key] = cloned
	}
	return result
}

func cloneMemberNodeMap(source map[*ast.SectionMember]map[*ast.SectionMember][]ast.Node) map[*ast.SectionMember]map[*ast.SectionMember][]ast.Node {
	if source == nil { return nil }
	result := make(map[*ast.SectionMember]map[*ast.SectionMember][]ast.Node, len(source))
	for key, nested := range source {
		cloned := make(map[*ast.SectionMember][]ast.Node, len(nested))
		for target, nodes := range nested { cloned[target] = append([]ast.Node(nil), nodes...) }
		result[key] = cloned
	}
	return result
}

func cloneMemberReferenceDetailsMap(source map[*ast.SectionMember]map[*ast.SectionMember][]MemberDependencyReference) map[*ast.SectionMember]map[*ast.SectionMember][]MemberDependencyReference {
	if source == nil { return nil }
	result := make(map[*ast.SectionMember]map[*ast.SectionMember][]MemberDependencyReference, len(source))
	for key, nested := range source {
		cloned := make(map[*ast.SectionMember][]MemberDependencyReference, len(nested))
		for target, details := range nested { cloned[target] = append([]MemberDependencyReference(nil), details...) }
		result[key] = cloned
	}
	return result
}
