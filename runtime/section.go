package runtime

import (
	"fmt"
	"reflect"

	"github.com/jilieryuyi/go-m/ast"
)

// SectionEnvironment is an evaluated M section. All members participate in
// lexical lookup inside the section; only members declared shared are exposed
// through Exports.
type SectionEnvironment struct {
	Name    string
	Scope   *Environment
	Exports Value
}

// EvaluateProgram evaluates an expression document or initializes a section
// document. A single section returns its shared-member record; multiple
// sections return a record keyed by section name.
func (e *Evaluator) EvaluateProgram(program *ast.Program, environment *Environment) (Value, error) {
	if program == nil {
		return Value{}, fmt.Errorf("%w: nil M program", ErrProgramHasNoExpression)
	}
	if program.HasSyntaxErrors {
		return Value{}, ErrProgramHasSyntaxErrors
	}
	if program.Expression != nil && len(program.Sections) != 0 {
		return Value{}, fmt.Errorf("%w: document contains both an expression and sections", ErrInvalidProgramShape)
	}
	// Lazy thunks and nested closures may retain expression pointers long after
	// this method returns. Detach the complete document before publishing any
	// runtime value so caller mutations cannot rewrite deferred computation.
	program = ast.CloneProgram(program)
	if environment == nil {
		environment = NewEnvironment(nil)
	}
	if program.Expression != nil {
		return e.Evaluate(program.Expression, environment)
	}
	if len(program.Sections) == 0 {
		return Value{}, ErrProgramHasNoExpression
	}
	// Validate the whole section graph before creating scopes or publishing any
	// lazy exports. This keeps document-level failures deterministic and avoids
	// partially constructing a runtime graph for a malformed later section.
	if err := validateSectionDocument(program.Sections); err != nil {
		return Value{}, err
	}
	programScope := environment.Child()
	sections := make([]RecordField, 0, len(program.Sections))
	for _, declaration := range program.Sections {
		name := declaration.Name.Name
		section, err := e.evaluateSectionSnapshot(declaration, programScope)
		if err != nil {
			return Value{}, fmt.Errorf("section %q: %w", name, err)
		}
		if err := programScope.Define(name, section.Exports); err != nil {
			return Value{}, err
		}
		sections = append(sections, RecordField{Name: name, Value: section.Exports})
	}
	if len(sections) == 1 {
		return sections[0].Value, nil
	}
	return RecordValue(sections...)
}

// validateSectionDocument performs a deterministic, side-effect-free preflight
// over all section and member declarations before runtime scopes are created.
func validateSectionDocument(sections []*ast.Section) error {
	seenSections := make(map[string]struct{}, len(sections))
	for sectionIndex, declaration := range sections {
		if declaration == nil || declaration.Name == nil || declaration.Name.Name == "" {
			return fmt.Errorf("%w: section at index %d has no valid name", ErrInvalidSectionDeclaration, sectionIndex)
		}
		name := declaration.Name.Name
		if _, exists := seenSections[name]; exists {
			return fmt.Errorf("%w: duplicate section %q", ErrInvalidSectionDeclaration, name)
		}
		seenSections[name] = struct{}{}
		seenMembers := make(map[string]struct{}, len(declaration.Members))
		for memberIndex, member := range declaration.Members {
			if member == nil || member.Name == nil || member.Name.Name == "" || isNilSectionExpression(member.Value) {
				return fmt.Errorf("%w: section %q member at index %d is incomplete", ErrInvalidSectionDeclaration, name, memberIndex)
			}
			memberName := member.Name.Name
			if _, exists := seenMembers[memberName]; exists {
				return fmt.Errorf("%w: section %q has duplicate member %q", ErrInvalidSectionDeclaration, name, memberName)
			}
			seenMembers[memberName] = struct{}{}
		}
	}
	return nil
}

func isNilSectionExpression(expression ast.Expr) bool {
	if expression == nil {
		return true
	}
	value := reflect.ValueOf(expression)
	return value.Kind() == reflect.Ptr && value.IsNil()
}

// EvaluateSection creates mutually visible lazy member bindings. Initializing
// the section does not force any member expression, preserving M's dependency
// driven evaluation model. Shared members are exported as lazy fields.
func (e *Evaluator) EvaluateSection(declaration *ast.Section, parent *Environment) (*SectionEnvironment, error) {
	if declaration == nil {
		return nil, fmt.Errorf("%w", ErrInvalidSectionDeclaration)
	}
	return e.evaluateSectionSnapshot(ast.CloneSection(declaration), parent)
}

func (e *Evaluator) evaluateSectionSnapshot(declaration *ast.Section, parent *Environment) (*SectionEnvironment, error) {
	if e == nil || declaration == nil || declaration.Name == nil {
		return nil, fmt.Errorf("%w", ErrInvalidSectionDeclaration)
	}
	if parent == nil {
		parent = NewEnvironment(nil)
	}
	scope := parent.Child()
	seen := make(map[string]struct{}, len(declaration.Members))
	for _, member := range declaration.Members {
		if member == nil || member.Name == nil || member.Name.Name == "" || isNilSectionExpression(member.Value) {
			return nil, fmt.Errorf("%w: incomplete member in section %q", ErrInvalidSectionDeclaration, declaration.Name.Name)
		}
		if _, exists := seen[member.Name.Name]; exists {
			return nil, fmt.Errorf("%w: duplicate member %q in section %q", ErrInvalidSectionDeclaration, member.Name.Name, declaration.Name.Name)
		}
		seen[member.Name.Name] = struct{}{}
		if err := scope.Declare(member.Name.Name); err != nil {
			return nil, err
		}
	}
	for _, member := range declaration.Members {
		expression := member.Value
		if err := scope.InitializeThunk(member.Name.Name, NewThunk(func(context *EvaluationContext) (Value, error) {
			return e.EvaluateWithContext(expression, scope, context)
		})); err != nil {
			return nil, err
		}
	}
	exports := make([]LazyRecordField, 0, len(declaration.Members))
	for _, member := range declaration.Members {
		if !member.Shared {
			continue
		}
		name := member.Name.Name
		exports = append(exports, LazyRecordField{
			Name: name,
			Thunk: NewThunk(func(context *EvaluationContext) (Value, error) {
				return scope.GetWithContext(name, context)
			}),
		})
	}
	return &SectionEnvironment{
		Name: declaration.Name.Name,
		Scope: scope,
		Exports: lazyRecordValue(exports),
	}, nil
}
