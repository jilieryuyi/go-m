package runtime

import (
	"fmt"

	"github.com/jilieryuyi/go-m/ast"
)

// LinkedDocument is the opaque host representation of a linked M document.
// Its value exposes only section members declared shared; the lazy member
// thunks retain the lexical environment captured when the document was linked.
type LinkedDocument struct {
	exports Value
}

// Value returns the linked document's immutable shared-export record.
func (document *LinkedDocument) Value() Value {
	if document == nil {
		return Value{}
	}
	return document.exports
}

// EvaluateLinkedDocument evaluates a section document against a snapshot of
// the caller's visible lexical bindings and returns its shared exports. The
// snapshot prevents bindings added to the caller later from changing the
// document's global environment. Existing lazy host bindings retain identity.
func (e *Evaluator) EvaluateLinkedDocument(program *ast.Program, environment *Environment) (*LinkedDocument, error) {
	if program == nil {
		return nil, fmt.Errorf("%w: nil program", ErrInvalidLinkedDocument)
	}
	program = ast.CloneProgram(program)
	if program.Expression != nil {
		return nil, fmt.Errorf("%w: only section documents can be linked", ErrInvalidLinkedDocument)
	}
	if program.HasSyntaxErrors {
		return nil, ErrProgramHasSyntaxErrors
	}
	if err := validateSectionDocument(program.Sections); err != nil {
		return nil, err
	}
	seenShared := make(map[string]struct{})
	for _, section := range program.Sections {
		for _, member := range section.Members {
			if !member.Shared {
				continue
			}
			if _, exists := seenShared[member.Name.Name]; exists {
				return nil, fmt.Errorf("%w: linked document shared member %q has multiple definitions", ErrAmbiguousSharedMember, member.Name.Name)
			}
			seenShared[member.Name.Name] = struct{}{}
		}
	}
	_, _, exports, err := e.evaluateProgram(program, snapshotEnvironment(environment))
	if err != nil {
		return nil, err
	}
	if exports.Kind() != KindRecord {
		return nil, fmt.Errorf("%w: section document did not produce a shared export record", ErrInvalidLinkedDocument)
	}
	return &LinkedDocument{exports: exports}, nil
}

// LinkDocuments combines linked section documents into one opaque record.
// Export names must be unique across all inputs; a collision is rejected at
// link time without forcing any exported member expression.
func LinkDocuments(documents ...*LinkedDocument) (*LinkedDocument, error) {
	fields := make([]LazyRecordField, 0)
	seen := make(map[string]struct{})
	for documentIndex, document := range documents {
		if document == nil || document.exports.Kind() != KindRecord {
			return nil, fmt.Errorf("%w: document at index %d is nil or has no record exports", ErrInvalidLinkedDocument, documentIndex)
		}
		exports := document.exports
		if exports.lazyFields != nil {
			for _, field := range exports.lazyFields {
				if _, exists := seen[field.Name]; exists {
					return nil, fmt.Errorf("%w: linked export %q is defined more than once", ErrAmbiguousSharedMember, field.Name)
				}
				if field.Thunk == nil {
					return nil, fmt.Errorf("%w: linked export %q has no thunk", ErrInvalidLinkedDocument, field.Name)
				}
				seen[field.Name] = struct{}{}
				fields = append(fields, field)
			}
			continue
		}
		for _, field := range exports.record {
			if _, exists := seen[field.Name]; exists {
				return nil, fmt.Errorf("%w: linked export %q is defined more than once", ErrAmbiguousSharedMember, field.Name)
			}
			seen[field.Name] = struct{}{}
			value := field.Value
			fields = append(fields, LazyRecordField{
				Name: field.Name,
				Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
					return value, nil
				}),
			})
		}
	}
	return &LinkedDocument{exports: lazyRecordValue(fields)}, nil
}
