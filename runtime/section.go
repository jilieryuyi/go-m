package runtime

import (
	"fmt"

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
	programScope := environment.Child()
	sections := make([]RecordField, 0, len(program.Sections))
	seen := make(map[string]struct{}, len(program.Sections))
	for _, declaration := range program.Sections {
		if declaration == nil || declaration.Name == nil || declaration.Name.Name == "" {
			return Value{}, fmt.Errorf("invalid section declaration")
		}
		name := declaration.Name.Name
		if _, exists := seen[name]; exists {
			return Value{}, fmt.Errorf("duplicate section %q", name)
		}
		seen[name] = struct{}{}
		section, err := e.evaluateSectionSnapshot(declaration, programScope)
		if err != nil {
			return Value{}, fmt.Errorf("section %q: %w", name, err)
		}
		if err := programScope.Define(name, section.Exports); err != nil { return Value{}, err }
		sections = append(sections, RecordField{Name: name, Value: section.Exports})
	}
	if len(sections) == 1 {
		return sections[0].Value, nil
	}
	return RecordValue(sections...)
}

// EvaluateSection creates mutually visible lazy member bindings. Initializing
// the section does not force any member expression, preserving M's dependency
// driven evaluation model. Shared members are exported as lazy fields.
func (e *Evaluator) EvaluateSection(declaration *ast.Section, parent *Environment) (*SectionEnvironment, error) {
	if declaration == nil {
		return nil, fmt.Errorf("invalid section declaration")
	}
	return e.evaluateSectionSnapshot(ast.CloneSection(declaration), parent)
}

func (e *Evaluator) evaluateSectionSnapshot(declaration *ast.Section, parent *Environment) (*SectionEnvironment, error) {
	if e == nil || declaration == nil || declaration.Name == nil {
		return nil, fmt.Errorf("invalid section declaration")
	}
	if parent == nil {
		parent = NewEnvironment(nil)
	}
	scope := parent.Child()
	seen := make(map[string]struct{}, len(declaration.Members))
	for _, member := range declaration.Members {
		if member == nil || member.Name == nil || member.Name.Name == "" || member.Value == nil {
			return nil, fmt.Errorf("invalid section member")
		}
		if _, exists := seen[member.Name.Name]; exists {
			return nil, fmt.Errorf("duplicate section member %q", member.Name.Name)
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
