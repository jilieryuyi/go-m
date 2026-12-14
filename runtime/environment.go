package runtime

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

// Environment errors distinguish an absent name from a declared but
// not-yet-initialized recursive binding.
var (
	ErrUnknownBinding       = errors.New("unknown binding")
	ErrDuplicateBinding     = errors.New("duplicate binding")
	ErrUninitializedBinding = errors.New("uninitialized binding")
	ErrAlreadyInitialized  = errors.New("binding already initialized")
	ErrStaleNativeBindingRevision = errors.New("stale native binding revision")
)

var nextEnvironmentIdentity atomic.Uint64

type binding struct {
	mu          sync.RWMutex
	value       Value
	thunk       *Thunk
	initialized bool
}

// Environment is a lexical scope. Names are case-sensitive, matching M
// identifier semantics. A child scope reads through its parents but writes
// only to its own local binding table.
//
// Environment is safe for concurrent lookup and declaration. Values are
// treated as immutable; mutable objects captured by Callable implementations
// remain the callable's responsibility.
type nativeBindingOwnership struct {
	revision uint64
	names    map[string]struct{}
}

type Environment struct {
	identity     uint64
	revision     atomic.Uint64
	mu           sync.RWMutex
	parent       *Environment
	bindings     map[string]*binding
	nativeOwners map[uint64]nativeBindingOwnership
}

// NewEnvironment creates a scope whose parent may be nil.
func NewEnvironment(parent *Environment) *Environment {
	return &Environment{
		identity: nextEnvironmentIdentity.Add(1),
		parent:   parent,
		bindings: make(map[string]*binding),
	}
}

// Parent returns the lexical parent scope.
func (e *Environment) Parent() *Environment {
	if e == nil {
		return nil
	}
	return e.parent
}

// Child creates a new lexical scope nested inside e.
func (e *Environment) Child() *Environment {
	return NewEnvironment(e)
}

// DefineEmbeddedDocument installs a linked document's shared exports as a
// lexical binding. The export record is reused without forcing its lazy fields.
func (e *Environment) DefineEmbeddedDocument(name string, embedded *EmbeddedDocument) error {
	if embedded == nil || embedded.document == nil || embedded.document.exports.Kind() != KindRecord {
		return ErrInvalidEmbeddedDocument
	}
	return e.Define(name, embedded.document.exports)
}

// Define adds an initialized local binding. It never overwrites an existing
// local name; shadowing a parent name is allowed.
func (e *Environment) Define(name string, value Value) error {
	if e == nil {
		return errors.New("cannot define a binding in a nil environment")
	}
	if name == "" {
		return errors.New("binding name must not be empty")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, exists := e.bindings[name]; exists {
		return fmt.Errorf("%w: %q", ErrDuplicateBinding, name)
	}
	e.bindings[name] = &binding{value: value, initialized: true}
	e.revision.Add(1)
	return nil
}

// DefineThunk adds a lazy local binding. The thunk is forced only when the
// name is read through Get or GetWithContext.
func (e *Environment) DefineThunk(name string, thunk *Thunk) error {
	if e == nil {
		return errors.New("cannot define a binding in a nil environment")
	}
	if name == "" {
		return errors.New("binding name must not be empty")
	}
	if thunk == nil {
		return ErrInvalidThunk
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, exists := e.bindings[name]; exists {
		return fmt.Errorf("%w: %q", ErrDuplicateBinding, name)
	}
	e.bindings[name] = &binding{thunk: thunk, initialized: true}
	e.revision.Add(1)
	return nil
}

// DefineThunks installs a batch of initialized lazy bindings atomically.
// It is intended for call-frame construction: the scope is either populated
// with every parameter or left unchanged if validation fails.
func (e *Environment) DefineThunks(names []string, thunks []*Thunk) error {
	if e == nil {
		return errors.New("cannot define bindings in a nil environment")
	}
	if len(names) != len(thunks) {
		return fmt.Errorf("binding name/thunk count mismatch")
	}
	pending := make(map[string]*binding, len(names))
	for index, name := range names {
		if name == "" {
			return fmt.Errorf("binding name at index %d must not be empty", index)
		}
		if thunks[index] == nil {
			return fmt.Errorf("%w: binding %q", ErrInvalidThunk, name)
		}
		if _, exists := pending[name]; exists {
			return fmt.Errorf("%w: %q", ErrDuplicateBinding, name)
		}
		pending[name] = &binding{thunk: thunks[index], initialized: true}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for name := range pending {
		if _, exists := e.bindings[name]; exists {
			return fmt.Errorf("%w: %q", ErrDuplicateBinding, name)
		}
	}
	for name, slot := range pending {
		e.bindings[name] = slot
	}
	if len(pending) != 0 { e.revision.Add(1) }
	return nil
}

// DefineValues installs a batch of initialized values atomically.
// The environment is unchanged if any name is empty, duplicated, or already
// defined in the local scope. Parent bindings may still be shadowed.
func (e *Environment) DefineValues(names []string, values []Value) error {
	if e == nil {
		return errors.New("cannot define bindings in a nil environment")
	}
	if len(names) != len(values) {
		return fmt.Errorf("binding name/value count mismatch")
	}
	pending := make(map[string]*binding, len(names))
	for index, name := range names {
		if name == "" {
			return fmt.Errorf("binding name at index %d must not be empty", index)
		}
		if _, exists := pending[name]; exists {
			return fmt.Errorf("%w: %q", ErrDuplicateBinding, name)
		}
		pending[name] = &binding{value: values[index], initialized: true}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for name := range pending {
		if _, exists := e.bindings[name]; exists {
			return fmt.Errorf("%w: %q", ErrDuplicateBinding, name)
		}
	}
	for name, slot := range pending {
		e.bindings[name] = slot
	}
	if len(pending) != 0 {
		e.revision.Add(1)
	}
	return nil
}


// ReplaceNativeValues atomically reconciles the local native-function bindings
// owned by one NativeRegistry. Names previously installed by owner but absent
// from the new batch are removed; names still present are replaced. Bindings
// created by the host or another registry are never overwritten. Parent
// bindings may be shadowed, as with ordinary local definitions.
func (e *Environment) ReplaceNativeValues(owner uint64, registryRevision uint64, names []string, values []Value) error {
	if e == nil || owner == 0 {
		return errors.New("invalid native binding owner")
	}
	if len(names) != len(values) {
		return fmt.Errorf("binding name/value count mismatch")
	}
	pending := make(map[string]Value, len(names))
	for index, name := range names {
		if name == "" {
			return fmt.Errorf("binding name at index %d must not be empty", index)
		}
		if _, exists := pending[name]; exists {
			return fmt.Errorf("%w: %q", ErrDuplicateBinding, name)
		}
		pending[name] = values[index]
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	previous, ownerExists := e.nativeOwners[owner]
	if ownerExists && registryRevision < previous.revision {
		return fmt.Errorf("%w: got %d, current %d", ErrStaleNativeBindingRevision, registryRevision, previous.revision)
	}
	for name := range pending {
		if _, exists := e.bindings[name]; !exists {
			continue
		}
		if _, owned := previous.names[name]; !owned {
			return fmt.Errorf("%w: %q", ErrDuplicateBinding, name)
		}
	}

	next := make(map[string]struct{}, len(pending))
	for name := range previous.names {
		if _, retained := pending[name]; !retained {
			delete(e.bindings, name)
		}
	}
	for name, value := range pending {
		e.bindings[name] = &binding{value: value, initialized: true}
		next[name] = struct{}{}
	}
	if e.nativeOwners == nil {
		e.nativeOwners = make(map[uint64]nativeBindingOwnership)
	}
	e.nativeOwners[owner] = nativeBindingOwnership{revision: registryRevision, names: next}
	if !ownerExists || previous.revision != registryRevision || len(previous.names) != 0 || len(next) != 0 {
		e.revision.Add(1)
	}
	return nil
}

// Declare reserves a local name without assigning a value. This supports
// mutually recursive let bindings: declare every name first, then initialize
// each slot. Reading a reserved slot before initialization returns
// ErrUninitializedBinding.
func (e *Environment) Declare(name string) error {
	if e == nil {
		return errors.New("cannot declare a binding in a nil environment")
	}
	if name == "" {
		return errors.New("binding name must not be empty")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, exists := e.bindings[name]; exists {
		return fmt.Errorf("%w: %q", ErrDuplicateBinding, name)
	}
	e.bindings[name] = &binding{}
	e.revision.Add(1)
	return nil
}

// Initialize assigns a previously declared local binding exactly once.
// It does not initialize a binding found only in a parent scope.
func (e *Environment) Initialize(name string, value Value) error {
	if e == nil {
		return errors.New("cannot initialize a binding in a nil environment")
	}
	e.mu.RLock()
	slot := e.bindings[name]
	e.mu.RUnlock()
	if slot == nil {
		return fmt.Errorf("%w: %q", ErrUnknownBinding, name)
	}
	slot.mu.Lock()
	defer slot.mu.Unlock()
	if slot.initialized {
		return fmt.Errorf("%w: %q", ErrAlreadyInitialized, name)
	}
	slot.value = value
	slot.initialized = true
	e.revision.Add(1)
	return nil
}

// InitializeThunk assigns a previously declared local binding a lazy
// computation exactly once. The thunk is not forced during initialization.
func (e *Environment) InitializeThunk(name string, thunk *Thunk) error {
	if e == nil {
		return errors.New("cannot initialize a binding in a nil environment")
	}
	if thunk == nil {
		return ErrInvalidThunk
	}
	e.mu.RLock()
	slot := e.bindings[name]
	e.mu.RUnlock()
	if slot == nil {
		return fmt.Errorf("%w: %q", ErrUnknownBinding, name)
	}
	slot.mu.Lock()
	defer slot.mu.Unlock()
	if slot.initialized {
		return fmt.Errorf("%w: %q", ErrAlreadyInitialized, name)
	}
	slot.thunk = thunk
	slot.initialized = true
	e.revision.Add(1)
	return nil
}

// Get resolves a name in the current scope and then each lexical parent.
// An uninitialized local declaration shadows any parent binding of the same
// name and therefore returns ErrUninitializedBinding.
func (e *Environment) Get(name string) (Value, error) {
	return e.GetWithContext(name, NewEvaluationContext())
}

// GetWithContext resolves a name and forces a lazy binding using context.
// Evaluators must forward the same context to nested GetWithContext calls so
// cyclic dependencies are detected across multiple bindings.
func (e *Environment) GetWithContext(name string, context *EvaluationContext) (Value, error) {
	if name == "" {
		return Value{}, fmt.Errorf("%w: empty name", ErrUnknownBinding)
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	for scope := e; scope != nil; scope = scope.parent {
		scope.mu.RLock()
		slot := scope.bindings[name]
		scope.mu.RUnlock()
		if slot == nil {
			continue
		}
		slot.mu.RLock()
		if !slot.initialized {
			slot.mu.RUnlock()
			return Value{}, fmt.Errorf("%w: %q", ErrUninitializedBinding, name)
		}
		value, thunk := slot.value, slot.thunk
		slot.mu.RUnlock()
		if thunk != nil {
			return thunk.Force(context)
		}
		return value, nil
	}
	return Value{}, fmt.Errorf("%w: %q", ErrUnknownBinding, name)
}

// Lookup is a convenience form of Get. It returns false for both absent and
// uninitialized names; callers that need to distinguish those cases should
// use Get.
func (e *Environment) Lookup(name string) (Value, bool) {
	value, err := e.Get(name)
	return value, err == nil
}

// HasLocal reports whether name is declared in this scope, regardless of
// whether the binding has been initialized.
func (e *Environment) HasLocal(name string) bool {
	if e == nil {
		return false
	}
	e.mu.RLock()
	_, exists := e.bindings[name]
	e.mu.RUnlock()
	return exists
}

// LocalNames returns the names declared directly in this scope in
// lexicographic order, providing deterministic inspection for tests/tools.
func (e *Environment) LocalNames() []string {
	if e == nil {
		return nil
	}
	e.mu.RLock()
	names := make([]string, 0, len(e.bindings))
	for name := range e.bindings {
		names = append(names, name)
	}
	e.mu.RUnlock()
	sortStrings(names)
	return names
}

func sortStrings(values []string) {
	// Insertion sort avoids introducing another package-level helper dependency
	// and keeps this small utility deterministic.
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}

// snapshotEnvironment copies the visible lexical binding tables while
// retaining immutable Values and lazy thunk identities. Linked M documents
// use this at evaluation time so bindings added to the caller later cannot
// silently enter the document's captured global environment.
func snapshotEnvironment(source *Environment) *Environment {
	if source == nil {
		return nil
	}

	// A lexical environment is a chain of independently mutable scopes.
	// Snapshotting each scope consistently is not enough: a parent may change
	// after its copy is made but before a child copy is published. Compare the
	// complete lineage fingerprint around the copy and retry if any scope
	// changed during the operation. Revisions are monotonic, so equality proves
	// that the copied chain corresponds to one stable observable version.
	for {
		before := source.Fingerprint()
		snapshot := snapshotEnvironmentOnce(source)
		if before == source.Fingerprint() {
			return snapshot
		}
	}
}

func snapshotEnvironmentOnce(source *Environment) *Environment {
	if source == nil {
		// A snapshot must reproduce the source lineage exactly, including its
		// termination at the root. A fresh root environment would add a scope
		// and change the fingerprint.
		return nil
	}
	parent := snapshotEnvironmentOnce(source.parent)
	snapshot := NewEnvironment(parent)
	snapshot.identity = source.identity

	for {
		revisionBefore := source.revision.Load()
		source.mu.RLock()
		copied := make(map[string]*binding, len(source.bindings))
		for name, slot := range source.bindings {
			slot.mu.RLock()
			copied[name] = &binding{
				value:       slot.value,
				thunk:       slot.thunk,
				initialized: slot.initialized,
			}
			slot.mu.RUnlock()
		}
		copiedNativeOwners := make(map[uint64]nativeBindingOwnership, len(source.nativeOwners))
		for owner, ownership := range source.nativeOwners {
			detached := make(map[string]struct{}, len(ownership.names))
			for name := range ownership.names {
				detached[name] = struct{}{}
			}
			copiedNativeOwners[owner] = nativeBindingOwnership{revision: ownership.revision, names: detached}
		}
		revisionAfter := source.revision.Load()
		source.mu.RUnlock()
		if revisionBefore != revisionAfter {
			continue
		}
		snapshot.bindings = copied
		snapshot.nativeOwners = copiedNativeOwners
		snapshot.revision.Store(revisionAfter)
		break
	}
	return snapshot
}

// Fingerprint identifies the lexical environment structure and its mutation
// revisions. It is stable across snapshots of the same environment and changes
// whenever any scope in the parent chain is mutated through Environment APIs.
func (e *Environment) Fingerprint() string {
	if e == nil {
		return "nil-environment"
	}
	var builder strings.Builder
	for scope := e; scope != nil; scope = scope.parent {
		if builder.Len() != 0 {
			builder.WriteByte('/')
		}
		builder.WriteString(strconv.FormatUint(scope.identity, 10))
		builder.WriteByte(':')
		builder.WriteString(strconv.FormatUint(scope.revision.Load(), 10))
	}
	return builder.String()
}
