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
}

// Scope is a lexical environment. Lookup walks from the innermost scope
// outward; names in a child scope therefore shadow names in parent scopes.
type Scope struct {
	Parent  *Scope
	Kind    ScopeKind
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
	for current := s; current != nil; current = current.Parent {
		if symbol, ok := current.Symbols[name]; ok {
			return symbol, true
		}
	}
	return nil, false
}

// Resolution contains the scope graph, identifier bindings and diagnostics.
// Bindings are keyed by the exact AST identifier node, not by source spelling.
type Resolution struct {
	Global     *Scope
	Sections   map[*ast.Section]*Scope
	Bindings   map[*ast.Identifier]*Symbol
	Diagnostics []Diagnostic
}

// Resolve builds lexical scopes and binds identifier-expression nodes.
// Builtin names are supplied by the caller so the semantic package does not
// silently assume a partial or version-dependent standard-library inventory.
func Resolve(program *ast.Program, builtins ...string) *Resolution {
	result := &Resolution{
		Global:   &Scope{Kind: ScopeGlobal, Symbols: make(map[string]*Symbol)},
		Sections: make(map[*ast.Section]*Scope),
		Bindings: make(map[*ast.Identifier]*Symbol),
	}
	if program == nil {
		return result
	}

	shared := make(map[string][]*Symbol)
	sectionSymbols := make(map[string]*Symbol)
	for _, section := range program.Sections {
		if section == nil || section.Name == nil {
			continue
		}
		if _, exists := sectionSymbols[section.Name.Name]; !exists {
			symbol := &Symbol{Name: section.Name.Name, Kind: SymbolSection, Declaration: section, Section: section}
			sectionSymbols[symbol.Name] = symbol
		}
		seenMembers := make(map[string]struct{}, len(section.Members))
		for _, member := range section.Members {
			if member == nil || member.Name == nil {
				continue
			}
			if _, duplicate := seenMembers[member.Name.Name]; duplicate {
				continue
			}
			seenMembers[member.Name.Name] = struct{}{}
			if member.Shared {
				shared[member.Name.Name] = append(shared[member.Name.Name], &Symbol{
					Name: member.Name.Name, Kind: SymbolSectionMember,
					Declaration: member, Section: section, Shared: true,
				})
			}
		}
	}

	// A name is entered into the global environment only when it has one
	// shared definition. Ambiguous names are diagnosed at their use sites.
	for _, symbols := range shared {
		if len(symbols) == 1 {
			result.Global.Define(symbols[0])
		}
	}
	for _, name := range builtins {
		if _, exists := result.Global.Symbols[name]; !exists {
			result.Global.Define(&Symbol{Name: name, Kind: SymbolBuiltin})
		}
	}

	for _, section := range program.Sections {
		if section == nil {
			continue
		}
		scope := &Scope{Parent: result.Global, Kind: ScopeSection, Symbols: make(map[string]*Symbol)}
		result.Sections[section] = scope
		for _, member := range section.Members {
			if member == nil || member.Name == nil {
				continue
			}
			scope.Define(&Symbol{
				Name: member.Name.Name, Kind: SymbolSectionMember,
				Declaration: member, Section: section, Shared: member.Shared,
			})
		}
		for _, member := range section.Members {
			if member != nil {
				resolveExpr(member.Value, scope, result, shared, sectionSymbols)
			}
		}
	}
	if program.Expression != nil {
		resolveExpr(program.Expression, result.Global, result, shared, sectionSymbols)
	}
	result.Diagnostics = classifyDiagnostics(result.Diagnostics)
	return result
}

func resolveIdentifier(identifier *ast.Identifier, scope *Scope, result *Resolution, shared map[string][]*Symbol) {
	if identifier == nil || scope == nil {
		return
	}
	if symbol, ok := scope.Lookup(identifier.Name); ok {
		result.Bindings[identifier] = symbol
		return
	}
	if definitions := shared[identifier.Name]; len(definitions) > 1 {
		result.Diagnostics = append(result.Diagnostics, Diagnostic{
			Message: "ambiguous shared member reference: " + identifier.Name,
			Span: identifier.GetSpan(),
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
				child.Define(&Symbol{Name: binding.Name.Name, Kind: SymbolLetBinding, Declaration: binding})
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
			"_": {Name: "_", Kind: SymbolEach},
		}}
		resolveExpr(node.Expression, child, result, shared, sections)
	case *ast.FunctionExpr:
		child := &Scope{Parent: scope, Kind: ScopeFunction, Symbols: make(map[string]*Symbol)}
		for _, parameter := range node.Parameters {
			if parameter != nil && parameter.Name != nil {
				child.Define(&Symbol{Name: parameter.Name.Name, Kind: SymbolParameter, Declaration: parameter})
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
			result.Bindings[sectionName] = sectionSymbol
			target := sectionSymbol.Section
			for _, member := range target.Members {
				if member != nil && member.Name != nil && member.Name.Name == node.Member.Name {
					result.Bindings[node.Member] = &Symbol{
						Name: member.Name.Name, Kind: SymbolSectionMember,
						Declaration: member, Section: target, Shared: member.Shared,
					}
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
