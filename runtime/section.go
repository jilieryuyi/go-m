package runtime

import (
	"fmt"
	"reflect"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/semantic"
)

// SectionEnvironment is an evaluated M section. Members contains every member
// for qualified SectionName!Member access; Exports contains only shared
// members for the host-facing shared export view.
type SectionEnvironment struct {
	Name    string
	Scope   *Environment
	Members Value
	Exports Value
}

 
// SectionMemberEvaluationError associates a failure with the section member
// whose expression produced it. Unwrap preserves errors.Is/errors.As behavior,
// including retryable cancellation and resource-budget failures.
type SectionMemberEvaluationError struct {
	Section string
	Member  string
	Err     error
}

func (e *SectionMemberEvaluationError) Error() string {
	if e == nil {
		return "section member evaluation failed"
	}
	return fmt.Sprintf("section %q member %q: %v", e.Section, e.Member, e.Err)
}

func (e *SectionMemberEvaluationError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

const sectionBindingPrefix = "\\x00section:"

func sectionBindingKey(name string) string { return sectionBindingPrefix + name }

type sharedDefinition struct {
	section *SectionEnvironment
	host    bool
}

 
// MemberNames returns the names declared directly in this section, in
// deterministic lexical order. Parent-scope host bindings are excluded.
func (s *SectionEnvironment) MemberNames() []string {
	if s == nil || s.Scope == nil {
		return nil
	}
	return s.Scope.LocalNames()
}

// HasMember reports whether name is declared by this section. It does not
// force the member's thunk.
func (s *SectionEnvironment) HasMember(name string) bool {
	return s != nil && s.Scope != nil && s.Scope.HasLocal(name)
}

// GetMemberWithContext evaluates one section member using the supplied
// evaluation context. Repeated reads reuse the member's memoizing thunk;
// forwarding a shared context preserves cycle detection across member reads.
func (s *SectionEnvironment) GetMemberWithContext(name string, context *EvaluationContext) (Value, error) {
	if s == nil || s.Scope == nil || !s.Scope.HasLocal(name) {
		return Value{}, fmt.Errorf("%w: section member %q", ErrUnknownBinding, name)
	}
	return s.Scope.GetWithContext(name, context)
}

// GetMember evaluates one section member with a fresh evaluation context.
func (s *SectionEnvironment) GetMember(name string) (Value, error) {
	return s.GetMemberWithContext(name, NewEvaluationContext())
}

// EvaluateProgram evaluates an expression document or initializes a section
// document. A single section returns its shared-member record; multiple
// sections return a record keyed by section name containing all members.
func (e *Evaluator) EvaluateProgram(program *ast.Program, environment *Environment) (Value, error) {
	value, _, _, err := e.evaluateProgram(program, environment)
	return value, err
}

// evaluateProgram returns the legacy host-facing result, the global #shared
// record, and the section-only export record used by linked-document APIs.
func (e *Evaluator) evaluateProgram(program *ast.Program, environment *Environment) (Value, Value, Value, error) {
	return e.evaluateProgramWithMemberValues(program, environment, nil)
}

// evaluateProgramWithMemberValues initializes a section document with optional
// precomputed immutable member values. Seeded values replace member thunks.
func (e *Evaluator) evaluateProgramWithMemberValues(program *ast.Program, environment *Environment, cached map[semantic.MemberIdentity]Value) (Value, Value, Value, error) {
	return e.evaluateProgramWithMemberValuesAndCollector(program, environment, cached, nil)
}

func (e *Evaluator) evaluateProgramWithMemberValuesAndCollector(program *ast.Program, environment *Environment, cached map[semantic.MemberIdentity]Value, memberThunks map[semantic.MemberIdentity]*Thunk) (Value, Value, Value, error) {
	if program == nil {
		return Value{}, Value{}, Value{}, fmt.Errorf("%w: nil M program", ErrProgramHasNoExpression)
	}
	if program.HasSyntaxErrors {
		return Value{}, Value{}, Value{}, ErrProgramHasSyntaxErrors
	}
	if program.Expression != nil && len(program.Sections) != 0 {
		return Value{}, Value{}, Value{}, fmt.Errorf("%w: document contains both an expression and sections", ErrInvalidProgramShape)
	}
	program = ast.CloneProgram(program)
	if environment == nil {
		environment = NewEnvironment(nil)
	}
	if program.Expression != nil {
		value, err := e.Evaluate(program.Expression, environment)
		return value, Value{}, Value{}, err
	}
	if len(program.Sections) == 0 {
		return Value{}, Value{}, Value{}, ErrProgramHasNoExpression
	}
	if err := validateSectionDocument(program.Sections); err != nil {
		return Value{}, Value{}, Value{}, err
	}

	// Every section scope closes over the same program scope. Section names,
	// shared names, #sections and #shared are installed before any member thunk
	// is forced, so forward references remain lazy and mutually visible.
	programScope := environment.Child()
	sectionEnvironments := make([]*SectionEnvironment, 0, len(program.Sections))
	sectionFields := make([]RecordField, 0, len(program.Sections))
	sharedDefinitions := make(map[string][]sharedDefinition)
	sharedOrder := make([]string, 0)
	sectionSharedDefinitions := make(map[string][]*SectionEnvironment)
	sectionSharedOrder := make([]string, 0)
	sectionSharedSeen := make(map[string]struct{})
	sharedSeen := make(map[string]struct{})
	// Caller-provided environment bindings are part of the host global scope.
	// Walk nearest-to-farthest so ordinary lexical shadowing is retained.
	for scope := environment; scope != nil; scope = scope.Parent() {
		for _, name := range scope.LocalNames() {
			if _, exists := sharedSeen[name]; exists {
				continue
			}
			sharedSeen[name] = struct{}{}
			sharedOrder = append(sharedOrder, name)
			sharedDefinitions[name] = append(sharedDefinitions[name], sharedDefinition{host: true})
		}
	}

	for _, declaration := range program.Sections {
		section, err := e.evaluateSectionSnapshotWithMemberValuesAndCollector(declaration, programScope, cached, memberThunks)
		if err != nil {
			return Value{}, Value{}, Value{}, fmt.Errorf("section %q: %w", declaration.Name.Name, err)
		}
		if err := programScope.Define(sectionBindingKey(section.Name), section.Members); err != nil {
			return Value{}, Value{}, Value{}, err
		}
		sectionEnvironments = append(sectionEnvironments, section)
		sectionFields = append(sectionFields, RecordField{Name: section.Name, Value: section.Members})
		for _, member := range declaration.Members {
			if !member.Shared {
				continue
			}
			name := member.Name.Name
			if _, exists := sharedSeen[name]; !exists {
				sharedSeen[name] = struct{}{}
				sharedOrder = append(sharedOrder, name)
			}
			sharedDefinitions[name] = append(sharedDefinitions[name], sharedDefinition{section: section})
			if _, exists := sectionSharedSeen[name]; !exists {
				sectionSharedSeen[name] = struct{}{}
				sectionSharedOrder = append(sectionSharedOrder, name)
			}
			sectionSharedDefinitions[name] = append(sectionSharedDefinitions[name], section)
		}
	}

	sharedFields := make([]LazyRecordField, 0, len(sharedOrder))
	for _, name := range sharedOrder {
		memberName := name
		definitions := append([]sharedDefinition(nil), sharedDefinitions[name]...)
		thunk := NewThunk(func(context *EvaluationContext) (Value, error) {
			if len(definitions) != 1 {
				sectionOnly := true
				for _, definition := range definitions {
					if definition.host {
						sectionOnly = false
						break
					}
				}
				if sectionOnly {
					return Value{}, fmt.Errorf("%w: shared member %q has %d definitions", ErrAmbiguousSharedMember, memberName, len(definitions))
				}
				return Value{}, fmt.Errorf("%w: global name %q has %d definitions", ErrAmbiguousGlobalBinding, memberName, len(definitions))
			}
			definition := definitions[0]
			if definition.host {
				return environment.GetWithContext(memberName, context)
			}
			return definition.section.Scope.GetWithContext(memberName, context)
		})
		if err := programScope.DefineThunk(memberName, thunk); err != nil {
			return Value{}, Value{}, Value{}, err
		}
		sharedFields = append(sharedFields, LazyRecordField{Name: memberName, Thunk: thunk})
	}

	// A linked document exports section-shared members only. Host bindings
	// remain in #shared but are not exported as document members.
	documentExportFields := make([]LazyRecordField, 0, len(sectionSharedOrder))
	for _, name := range sectionSharedOrder {
		memberName := name
		definitions := append([]*SectionEnvironment(nil), sectionSharedDefinitions[name]...)
		if len(definitions) > 1 {
			documentExportFields = append(documentExportFields, LazyRecordField{
				Name: memberName,
				Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
					return Value{}, fmt.Errorf("%w: linked document shared member %q has %d definitions", ErrAmbiguousSharedMember, memberName, len(definitions))
				}),
			})
			continue
		}
		section := definitions[0]
		documentExportFields = append(documentExportFields, LazyRecordField{
			Name: memberName,
			Thunk: NewThunk(func(context *EvaluationContext) (Value, error) {
				return section.Scope.GetWithContext(memberName, context)
			}),
		})
	}
	documentExports := lazyRecordValue(documentExportFields)

	sectionsValue, err := RecordValue(sectionFields...)
	if err != nil {
		return Value{}, Value{}, Value{}, err
	}
	sharedValue := lazyRecordValue(sharedFields)
	if err := programScope.Define("#sections", sectionsValue); err != nil {
		return Value{}, Value{}, Value{}, err
	}
	if err := programScope.Define("#shared", sharedValue); err != nil {
		return Value{}, Value{}, Value{}, err
	}

	if len(sectionEnvironments) == 1 {
		return sectionEnvironments[0].Exports, sharedValue, documentExports, nil
	}
	return sectionsValue, sharedValue, documentExports, nil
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
// the section does not force any member expression. Members exposes every
// member, while Exports exposes only members declared shared.
func (e *Evaluator) EvaluateSection(declaration *ast.Section, parent *Environment) (*SectionEnvironment, error) {
	if declaration == nil {
		return nil, fmt.Errorf("%w", ErrInvalidSectionDeclaration)
	}
	return e.evaluateSectionSnapshot(ast.CloneSection(declaration), parent)
}

func (e *Evaluator) evaluateSectionSnapshot(declaration *ast.Section, parent *Environment) (*SectionEnvironment, error) {
	return e.evaluateSectionSnapshotWithMemberValues(declaration, parent, nil)
}

func (e *Evaluator) evaluateSectionSnapshotWithMemberValues(declaration *ast.Section, parent *Environment, cached map[semantic.MemberIdentity]Value) (*SectionEnvironment, error) {
	return e.evaluateSectionSnapshotWithMemberValuesAndCollector(declaration, parent, cached, nil)
}

func (e *Evaluator) evaluateSectionSnapshotWithMemberValuesAndCollector(declaration *ast.Section, parent *Environment, cached map[semantic.MemberIdentity]Value, memberThunks map[semantic.MemberIdentity]*Thunk) (*SectionEnvironment, error) {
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
		name := member.Name.Name
		identity := semantic.MemberIdentity{Section: declaration.Name.Name, Member: name}
		if value, exists := cached[identity]; exists {
			if err := scope.Initialize(name, value); err != nil {
				return nil, err
			}
			continue
		}
		expression := member.Value
		attributes := member.Attributes
		sectionName := declaration.Name.Name
		thunk := NewThunk(func(context *EvaluationContext) (Value, error) {
			value, err := e.EvaluateWithContext(expression, scope, context)
			if err == nil && attributes != nil {
				var metadata Value
				metadata, err = e.EvaluateWithContext(attributes, scope, context)
				if err == nil {
					value, err = value.WithMergedMetadataContext(metadata, context)
				}
			}
			if err != nil {
				return Value{}, &SectionMemberEvaluationError{
					Section: sectionName,
					Member:  name,
					Err:     err,
				}
			}
			return value, nil
		})
		if err := scope.InitializeThunk(name, thunk); err != nil {
			return nil, err
		}
		if memberThunks != nil {
			memberThunks[identity] = thunk
		}
	}
	allFields := make([]LazyRecordField, 0, len(declaration.Members))
	sharedFields := make([]LazyRecordField, 0, len(declaration.Members))
	for _, member := range declaration.Members {
		name := member.Name.Name
		field := LazyRecordField{
			Name: name,
			Thunk: NewThunk(func(context *EvaluationContext) (Value, error) {
				return scope.GetWithContext(name, context)
			}),
		}
		allFields = append(allFields, field)
		if member.Shared {
			sharedFields = append(sharedFields, field)
		}
	}
	members := lazyRecordValue(allFields)
	exports := lazyRecordValue(sharedFields)
	if declaration.Attributes != nil {
		metadata, err := e.EvaluateWithContext(declaration.Attributes, scope, NewEvaluationContext())
		if err != nil {
			return nil, fmt.Errorf("section %q attributes: %w", declaration.Name.Name, err)
		}
		members, err = members.WithMetadata(metadata)
		if err != nil {
			return nil, fmt.Errorf("section %q attributes: %w", declaration.Name.Name, err)
		}
		exports, err = exports.WithMetadata(metadata)
		if err != nil {
			return nil, fmt.Errorf("section %q attributes: %w", declaration.Name.Name, err)
		}
	}
	return &SectionEnvironment{
		Name: declaration.Name.Name,
		Scope: scope,
		Members: members,
		Exports: exports,
	}, nil
}
