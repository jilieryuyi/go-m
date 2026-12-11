// Package semantic performs static semantic checks over parsed M programs.
package semantic

import (
	"reflect"

	"github.com/jilieryuyi/go-m/ast"
)

// Diagnostic describes a semantic error and the source range that produced it.
type DiagnosticSeverity uint8

const (
	SeverityError DiagnosticSeverity = iota + 1
	SeverityWarning
	SeverityInfo
)

type DiagnosticCode string

const (
	DiagnosticDuplicateSection       DiagnosticCode = "MSEM001"
	DiagnosticDuplicateMember        DiagnosticCode = "MSEM002"
	DiagnosticUnknownSection         DiagnosticCode = "MSEM003"
	DiagnosticUnknownMember          DiagnosticCode = "MSEM004"
	DiagnosticAmbiguousSharedMember DiagnosticCode = "MSEM005"
	DiagnosticTypeMismatch DiagnosticCode = "MSEM006"
	DiagnosticInvalidInvocation DiagnosticCode = "MSEM007"
	DiagnosticInvalidFunctionSignature DiagnosticCode = "MSEM008"
	DiagnosticStaticTypeValueCycle DiagnosticCode = "MSEM009"
)

// Diagnostic describes a semantic finding with a stable machine-readable code.
type RelatedInformation struct {
	Message string
	Span    ast.Span
}

type Diagnostic struct {
	Code        DiagnosticCode
	Severity   DiagnosticSeverity
	Message    string
	Span       ast.Span
	SectionName string
	MemberName  string
	Related     []RelatedInformation
}

// cloneDiagnostics detaches diagnostic records and their nested related
// information while preserving immutable scalar source-position values.
func cloneDiagnostics(diagnostics []Diagnostic) []Diagnostic {
	if diagnostics == nil {
		return nil
	}
	cloned := make([]Diagnostic, len(diagnostics))
	copy(cloned, diagnostics)
	for index := range cloned {
		if diagnostics[index].Related != nil {
			cloned[index].Related = append([]RelatedInformation(nil), diagnostics[index].Related...)
		}
	}
	return cloned
}


func classifyDiagnostics(diagnostics []Diagnostic) []Diagnostic {
	for i := range diagnostics {
		diagnostics[i].Severity = SeverityError
		switch {
		case hasPrefix(diagnostics[i].Message, "duplicate section name:"):
			diagnostics[i].Code = DiagnosticDuplicateSection
		case hasPrefix(diagnostics[i].Message, "duplicate section member name:"):
			diagnostics[i].Code = DiagnosticDuplicateMember
		case hasPrefix(diagnostics[i].Message, "unknown section in section access:"):
			diagnostics[i].Code = DiagnosticUnknownSection
		case hasPrefix(diagnostics[i].Message, "unknown member in section access:"):
			diagnostics[i].Code = DiagnosticUnknownMember
		case hasPrefix(diagnostics[i].Message, "ambiguous shared member reference:"):
			diagnostics[i].Code = DiagnosticAmbiguousSharedMember
		}
	}
	return diagnostics
}

func hasPrefix(value, prefix string) bool {
	return len(value) >= len(prefix) && value[:len(prefix)] == prefix
}

// Analyze performs static semantic checks that do not require evaluation.
func analyzeModel(model *SemanticModel) []Diagnostic {
	if model == nil || model.Program == nil {
		return nil
	}
	program := model.Program
	var diagnostics []Diagnostic
	sectionNames := make(map[string]*ast.Identifier, len(program.Sections))
	for _, section := range program.Sections {
		if section == nil || section.Name == nil { continue }
		name := section.Name.Name
		if previous, exists := sectionNames[name]; exists {
			diagnostics = append(diagnostics, Diagnostic{
				Message: "duplicate section name: " + name,
				Span: section.Name.GetSpan(),
				SectionName: name,
				Related: []RelatedInformation{{Message: "first declaration of section " + name, Span: previous.GetSpan()}},
			})
		} else { sectionNames[name] = section.Name }
		memberNames := make(map[string]*ast.Identifier, len(section.Members))
		for _, member := range section.Members {
			if member == nil || member.Name == nil { continue }
			if previous, exists := memberNames[member.Name.Name]; exists {
				diagnostics = append(diagnostics, Diagnostic{
					Message: "duplicate section member name: " + member.Name.Name,
					Span: member.Name.GetSpan(),
					SectionName: name,
					MemberName: member.Name.Name,
					Related: []RelatedInformation{{Message: "first declaration of member " + member.Name.Name, Span: previous.GetSpan()}},
				})
			} else { memberNames[member.Name.Name] = member.Name }
		}
	}
	sections := model.Sections
	shared := make(map[string]int, len(model.Shared))
	for name, definitions := range model.Shared { shared[name] = len(definitions) }

	// Resolve explicit Section!Member references after indexing every section,
	// so forward references are valid.
	for _, section := range program.Sections {
		if section == nil {
			continue
		}
		for _, member := range section.Members {
			if member == nil {
				continue
			}
			visitExpr(member.Value, func(access *ast.SectionAccessExpr) {
				if access.Member == nil {
					return
				}
				sectionName, ok := access.Section.(*ast.Identifier)
				if !ok || sectionName == nil {
					return
				}
				target, exists := sections[sectionName.Name]
				if !exists {
					diagnostics = append(diagnostics, Diagnostic{
						Message: "unknown section in section access: " + sectionName.Name,
						Span:    sectionName.GetSpan(),
						SectionName: sectionName.Name,
					})
					return
				}
				if model.Members[target][access.Member.Name] != nil {
					return
				}
				diagnostics = append(diagnostics, Diagnostic{
					Message: "unknown member in section access: " + sectionName.Name + "!" + access.Member.Name,
					Span:    access.Member.GetSpan(),
					SectionName: sectionName.Name,
					MemberName: access.Member.Name,
					Related: []RelatedInformation{{Message: "section declared here", Span: target.Name.GetSpan()}},
				})
			})

			// An unqualified local member takes precedence over shared members.
			// A shared name exported by multiple sections is ambiguous only when
			// an expression actually refers to it.
			local := make(map[string]struct{}, len(section.Members))
			for _, candidate := range section.Members {
				if candidate != nil && candidate.Name != nil {
					local[candidate.Name.Name] = struct{}{}
				}
			}
			visitBareIdentifiers(member.Value, nil, func(identifier *ast.Identifier) {
				if identifier == nil {
					return
				}
				if _, exists := local[identifier.Name]; exists {
					return
				}
				if shared[identifier.Name] > 1 {
					diagnostics = append(diagnostics, Diagnostic{
						Message: "ambiguous shared member reference: " + identifier.Name,
						Span:    identifier.GetSpan(),
						MemberName: identifier.Name,
						Related: sharedRelated(model.Shared[identifier.Name]),
					})
				}
			})
		}
	}
	return diagnostics
}

// visitExpr walks expression children and reports explicit section accesses.
func visitExpr(expr ast.Expr, visit func(*ast.SectionAccessExpr)) {
	if isNilSemanticNode(expr) {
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
	case *ast.InvalidExpr:
		// Parser recovery nodes have no semantic children to traverse.
	case *ast.TryExpr:
		visitExpr(node.Expression, visit)
		visitExpr(node.Otherwise, visit)
		if node.Catch != nil {
			visitExpr(node.Catch.Body, visit)
		}
	}
}

func visitType(typ ast.TypeExpr, visit func(*ast.SectionAccessExpr)) {
	if isNilSemanticNode(typ) { return }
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

// visitBareIdentifiers visits identifier expressions, not declaration names,
// field names, selector names, or the section/member names in Section!Member.
// Let bindings and function parameters are treated as lexical shadowing names.
func visitBareIdentifiers(expr ast.Expr, inherited map[string]struct{}, visit func(*ast.Identifier)) {
	if isNilSemanticNode(expr) {
		return
	}
	switch node := expr.(type) {
	case *ast.Identifier:
		if _, shadowed := inherited[node.Name]; !shadowed {
			visit(node)
		}
	case *ast.ParenthesizedExpr:
		visitBareIdentifiers(node.Expression, inherited, visit)
	case *ast.LetExpr:
		scope := cloneNames(inherited)
		for _, binding := range node.Bindings {
			if binding != nil && binding.Name != nil {
				scope[binding.Name.Name] = struct{}{}
			}
		}
		for _, binding := range node.Bindings {
			if binding != nil {
				visitBareIdentifiers(binding.Value, scope, visit)
			}
		}
		visitBareIdentifiers(node.In, scope, visit)
	case *ast.IfExpr:
		visitBareIdentifiers(node.Condition, inherited, visit)
		visitBareIdentifiers(node.Then, inherited, visit)
		visitBareIdentifiers(node.Else, inherited, visit)
	case *ast.UnaryExpr:
		visitBareIdentifiers(node.Operand, inherited, visit)
	case *ast.BinaryExpr:
		visitBareIdentifiers(node.Left, inherited, visit)
		visitBareIdentifiers(node.Right, inherited, visit)
	case *ast.AsExpr:
		visitBareIdentifiers(node.Expression, inherited, visit)
	case *ast.IsExpr:
		visitBareIdentifiers(node.Expression, inherited, visit)
	case *ast.MetadataExpr:
		visitBareIdentifiers(node.Expression, inherited, visit)
		visitBareIdentifiers(node.Metadata, inherited, visit)
	case *ast.EachExpr:
		visitBareIdentifiers(node.Expression, inherited, visit)
	case *ast.FunctionExpr:
		scope := cloneNames(inherited)
		for _, parameter := range node.Parameters {
			if parameter != nil && parameter.Name != nil {
				scope[parameter.Name.Name] = struct{}{}
			}
		}
		visitBareIdentifiers(node.Body, scope, visit)
	case *ast.InvokeExpr:
		visitBareIdentifiers(node.Function, inherited, visit)
		for _, argument := range node.Arguments {
			if argument != nil {
				visitBareIdentifiers(argument.Value, inherited, visit)
			}
		}
	case *ast.FieldAccessExpr:
		visitBareIdentifiers(node.Target, inherited, visit)
	case *ast.ProjectionExpr:
		visitBareIdentifiers(node.Target, inherited, visit)
	case *ast.ItemAccessExpr:
		visitBareIdentifiers(node.Target, inherited, visit)
		visitBareIdentifiers(node.Item, inherited, visit)
	case *ast.ListExpr:
		for _, item := range node.Items {
			visitBareIdentifiers(item, inherited, visit)
		}
	case *ast.ListRangeExpr:
		visitBareIdentifiers(node.Start, inherited, visit)
		visitBareIdentifiers(node.End, inherited, visit)
	case *ast.RecordExpr:
		for _, field := range node.Fields {
			if field != nil {
				visitBareIdentifiers(field.Value, inherited, visit)
			}
		}
	case *ast.ErrorExpr:
		visitBareIdentifiers(node.Reason, inherited, visit)
	case *ast.InvalidExpr:
		// Invalid syntax must not introduce identifier-resolution diagnostics.
	case *ast.TryExpr:
		visitBareIdentifiers(node.Expression, inherited, visit)
		visitBareIdentifiers(node.Otherwise, inherited, visit)
		if node.Catch != nil {
			visitBareIdentifiers(node.Catch, inherited, visit)
		}
	}
}

func cloneNames(names map[string]struct{}) map[string]struct{} {
	clone := make(map[string]struct{}, len(names)+1)
	for name := range names {
		clone[name] = struct{}{}
	}
	return clone
}


// sharedRelated identifies every declaration contributing to an ambiguous name.
func sharedRelated(symbols []*Symbol) []RelatedInformation {
	related := make([]RelatedInformation, 0, len(symbols))
	for _, symbol := range symbols {
		if symbol == nil || symbol.Declaration == nil { continue }
		related = append(related, RelatedInformation{
			Message: "shared member declared here",
			Span: symbol.Declaration.GetSpan(),
		})
	}
	return related
}


// isNilSemanticNode recognizes typed-nil AST pointers carried by interfaces.
// A plain interface nil check is insufficient for parser recovery and
// externally-constructed ASTs.
func isNilSemanticNode(node any) bool {
	value := reflect.ValueOf(node)
	return value.IsValid() && value.Kind() == reflect.Ptr && value.IsNil()
}

// AnalysisResult is the unified output of model indexing, name resolution,
// and conservative static type inference. Dependency analysis is optional.
type AnalysisResult struct {
	Model      *SemanticModel
	Resolution *Resolution
	Inference  *TypeInference
	// Dependencies is optional because constructing the member dependency graph
	// is a separate analysis pass with its own snapshot lifecycle.
	Dependencies *DependencyGraph
	Diagnostics []Diagnostic
}

// Snapshot returns an independently mutable copy of the complete analysis
// result. The model shared by Model and Resolution remains one object, and
// symbols retain pointer identity across model indexes, scopes, and bindings.
// AST nodes and declarations remain canonical shared identity references.
// DiagnosticsSnapshot returns a detached copy of the aggregate diagnostic
// stream, including each diagnostic's nested related-information slice.
// The returned slice can be modified without changing the analysis result.
func (a *AnalysisResult) DiagnosticsSnapshot() []Diagnostic {
	if a == nil {
		return nil
	}
	return cloneDiagnostics(a.Diagnostics)
}

func (a *AnalysisResult) Snapshot() *AnalysisResult {
	if a == nil { return nil }
	var model *SemanticModel
	if a.Model != nil { model = a.Model.Snapshot() } else if a.Resolution != nil && a.Resolution.Model != nil {
		model = a.Resolution.Model.Snapshot()
	}
	var resolution *Resolution
	if a.Resolution != nil { resolution = a.Resolution.snapshotWithModel(model) }
	return &AnalysisResult{
		Model: model,
		Resolution: resolution,
		Inference: a.Inference.Snapshot(),
		Dependencies: a.Dependencies.CloneSnapshot(),
		Diagnostics: cloneDiagnostics(a.Diagnostics),
	}
}

// AnalyzeProgram runs model indexing, name resolution, and type inference.
// Builtins are explicit so callers control the language/library version.
func AnalyzeProgram(program *ast.Program, registry *BuiltinRegistry) *AnalysisResult {
	resolution := ResolveWithRegistry(program, registry)
	inference := InferTypes(program, resolution)
	result := &AnalysisResult{
		Resolution: resolution,
		Inference: inference,
	}
	if resolution != nil {
		result.Model = resolution.Model
	}
	result.Diagnostics = inference.AllDiagnostics(resolution)
	return result
}


// AnalyzeProgramWithDependencies runs the standard semantic passes and also
// builds the member dependency graph. AnalyzeProgram intentionally
// remains graph-free so callers that only need diagnostics and inferred types
// do not pay the graph construction cost.
func AnalyzeProgramWithDependencies(program *ast.Program, registry *BuiltinRegistry) *AnalysisResult {
	result := AnalyzeProgram(program, registry)
	if result == nil {
		return nil
	}
	result.Dependencies = BuildDependencyGraph(program, result.Resolution)
	return result
}
