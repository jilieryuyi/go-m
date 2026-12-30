package runtime
import (
	"sync"
	"errors"
	"fmt"
	"reflect"
	"testing"
)

func TestEnvironmentParentLookupAndShadowing(t *testing.T) {
	root := NewEnvironment(nil)
	if err := root.Define("x", NumberFromInt64(1)); err != nil {
		t.Fatal(err)
	}
	child := root.Child()
	if got, err := child.Get("x"); err != nil || got.String() != "1" {
		t.Fatalf("parent lookup = %v, %v", got, err)
	}
	if err := child.Define("x", NumberFromInt64(2)); err != nil {
		t.Fatal(err)
	}
	if got, err := child.Get("x"); err != nil || got.String() != "2" {
		t.Fatalf("shadowed lookup = %v, %v", got, err)
	}
	if got, err := root.Get("x"); err != nil || got.String() != "1" {
		t.Fatalf("parent changed by child definition: %v, %v", got, err)
	}
}

func TestEnvironmentUnknownAndCaseSensitiveNames(t *testing.T) {
	env := NewEnvironment(nil)
	if _, err := env.Get("missing"); !errors.Is(err, ErrUnknownBinding) {
		t.Fatalf("unknown lookup error = %v", err)
	}
	if err := env.Define("Name", TextValue("upper")); err != nil {
		t.Fatal(err)
	}
	if _, err := env.Get("name"); !errors.Is(err, ErrUnknownBinding) {
		t.Fatalf("case-folded lookup unexpectedly succeeded: %v", err)
	}
}

func TestEnvironmentRejectsDuplicateLocalButAllowsParentShadowing(t *testing.T) {
	parent := NewEnvironment(nil)
	_ = parent.Define("a", NumberFromInt64(1))
	child := parent.Child()
	if err := child.Define("a", NumberFromInt64(2)); err != nil {
		t.Fatalf("parent shadowing rejected: %v", err)
	}
	if err := child.Define("a", NumberFromInt64(3)); !errors.Is(err, ErrDuplicateBinding) {
		t.Fatalf("duplicate local error = %v", err)
	}
}

func TestEnvironmentRecursiveDeclarations(t *testing.T) {
	env := NewEnvironment(nil)
	if err := env.Declare("first"); err != nil {
		t.Fatal(err)
	}
	if err := env.Declare("second"); err != nil {
		t.Fatal(err)
	}
	if _, err := env.Get("first"); !errors.Is(err, ErrUninitializedBinding) {
		t.Fatalf("uninitialized lookup error = %v", err)
	}
	if err := env.Initialize("first", TextValue("one")); err != nil {
		t.Fatal(err)
	}
	if err := env.Initialize("second", TextValue("two")); err != nil {
		t.Fatal(err)
	}
	if got, err := env.Get("first"); err != nil || got.String() != "\"one\"" {
		t.Fatalf("initialized first = %v, %v", got, err)
	}
	if err := env.Initialize("first", NullValue()); !errors.Is(err, ErrAlreadyInitialized) {
		t.Fatalf("second initialization error = %v", err)
	}
	if err := env.Initialize("absent", NullValue()); !errors.Is(err, ErrUnknownBinding) {
		t.Fatalf("missing initialization error = %v", err)
	}
}

func TestEnvironmentUninitializedLocalShadowsParent(t *testing.T) {
	parent := NewEnvironment(nil)
	_ = parent.Define("x", NumberFromInt64(7))
	child := parent.Child()
	if err := child.Declare("x"); err != nil {
		t.Fatal(err)
	}
	if _, err := child.Get("x"); !errors.Is(err, ErrUninitializedBinding) {
		t.Fatalf("lookup should stop at local declaration, got %v", err)
	}
}

func TestEnvironmentInspectionIsDeterministic(t *testing.T) {
	env := NewEnvironment(nil)
	_ = env.Define("z", NullValue())
	_ = env.Declare("a")
	_ = env.Define("m", NullValue())
	if got, want := env.LocalNames(), []string{"a", "m", "z"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("LocalNames() = %v, want %v", got, want)
	}
	if !env.HasLocal("a") || env.Child().HasLocal("a") {
		t.Fatal("HasLocal must inspect only the current scope")
	}
}

func TestEnvironmentNilReceiver(t *testing.T) {
	var env *Environment
	if _, err := env.Get("x"); !errors.Is(err, ErrUnknownBinding) {
		t.Fatalf("nil environment lookup error = %v", err)
	}
	if env.HasLocal("x") || env.Parent() != nil || env.LocalNames() != nil {
		t.Fatal("nil environment inspection should be empty")
	}
}


func TestEnvironmentLazyBindingEvaluatesOnFirstRead(t *testing.T) {
	env := NewEnvironment(nil)
	calls := 0
	thunk := NewThunk(func(*EvaluationContext) (Value, error) {
		calls++
		return NumberFromInt64(17), nil
	})
	if err := env.DefineThunk("lazy", thunk); err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatalf("lazy binding evaluated during definition: %d", calls)
	}
	for i := 0; i < 2; i++ {
		value, err := env.Get("lazy")
		if err != nil || value.String() != "17" {
			t.Fatalf("lazy lookup = %v, %v", value, err)
		}
	}
	if calls != 1 {
		t.Fatalf("lazy evaluator calls = %d, want 1", calls)
	}
}

func TestEnvironmentInitializeThunkAndUninitializedShadow(t *testing.T) {
	parent := NewEnvironment(nil)
	if err := parent.Define("x", NumberFromInt64(1)); err != nil {
		t.Fatal(err)
	}
	child := parent.Child()
	if err := child.Declare("x"); err != nil {
		t.Fatal(err)
	}
	if _, err := child.Get("x"); !errors.Is(err, ErrUninitializedBinding) {
		t.Fatalf("uninitialized local should shadow parent: %v", err)
	}
	calls := 0
	if err := child.InitializeThunk("x", NewThunk(func(*EvaluationContext) (Value, error) {
		calls++
		return NumberFromInt64(2), nil
	})); err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatal("InitializeThunk eagerly evaluated its thunk")
	}
	if got, err := child.Get("x"); err != nil || got.String() != "2" {
		t.Fatalf("initialized lazy shadow = %v, %v", got, err)
	}
	if got, err := parent.Get("x"); err != nil || got.String() != "1" {
		t.Fatalf("parent binding changed: %v, %v", got, err)
	}
	if err := child.InitializeThunk("x", NewThunk(nil)); !errors.Is(err, ErrAlreadyInitialized) {
		t.Fatalf("second lazy initialization error = %v", err)
	}
}

func TestEnvironmentDetectsMutuallyRecursiveLazyBindings(t *testing.T) {
	env := NewEnvironment(nil)
	if err := env.Declare("a"); err != nil {
		t.Fatal(err)
	}
	if err := env.Declare("b"); err != nil {
		t.Fatal(err)
	}
	if err := env.InitializeThunk("a", NewThunk(func(context *EvaluationContext) (Value, error) {
		return env.GetWithContext("b", context)
	})); err != nil {
		t.Fatal(err)
	}
	if err := env.InitializeThunk("b", NewThunk(func(context *EvaluationContext) (Value, error) {
		return env.GetWithContext("a", context)
	})); err != nil {
		t.Fatal(err)
	}
	_, err := env.Get("a")
	if !errors.Is(err, ErrCyclicThunk) {
		t.Fatalf("mutually recursive lookup error = %v, want ErrCyclicThunk", err)
	}
}

func TestEnvironmentLazyBindingErrorIsMemoized(t *testing.T) {
	env := NewEnvironment(nil)
	want := errors.New("lazy failure")
	calls := 0
	if err := env.DefineThunk("bad", NewThunk(func(*EvaluationContext) (Value, error) {
		calls++
		return Value{}, want
	})); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := env.Get("bad"); !errors.Is(err, want) {
			t.Fatalf("lazy lookup error = %v, want %v", err, want)
		}
	}
	if calls != 1 {
		t.Fatalf("lazy evaluator calls = %d, want 1", calls)
	}
}


func BenchmarkEnvironmentGetLexicalDepth(b *testing.B) {
	for _, depth := range []int{1, 8, 32, 128} {
		b.Run(fmt.Sprintf("depth_%d", depth), func(b *testing.B) {
			root := NewEnvironment(nil)
			if err := root.Define("target", NumberFromInt64(42)); err != nil {
				b.Fatal(err)
			}
			env := root
			for i := 0; i < depth; i++ {
				env = env.Child()
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := env.Get("target"); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}


func TestEnvironmentDefineThunksIsAtomic(t *testing.T) {
	env := NewEnvironment(nil)
	if err := env.Define("existing", NumberFromInt64(1)); err != nil {
		t.Fatal(err)
	}
	names := []string{"new", "existing"}
	thunks := []*Thunk{
		NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(2), nil }),
		NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(3), nil }),
	}
	if err := env.DefineThunks(names, thunks); !errors.Is(err, ErrDuplicateBinding) {
		t.Fatalf("batch with existing name error = %v", err)
	}
	if env.HasLocal("new") {
		t.Fatal("failed batch partially modified the environment")
	}
	if err := env.DefineThunks([]string{"a", "b"}, thunks); err != nil {
		t.Fatal(err)
	}
	if got, err := env.Get("a"); err != nil || got.String() != "2" {
		t.Fatalf("batch binding a = %v, %v", got, err)
	}
	if got, err := env.Get("b"); err != nil || got.String() != "3" {
		t.Fatalf("batch binding b = %v, %v", got, err)
	}
}

func TestEnvironmentDefineThunksRejectsDuplicateAndNilEntries(t *testing.T) {
	env := NewEnvironment(nil)
	thunk := NewThunk(func(*EvaluationContext) (Value, error) { return NullValue(), nil })
	if err := env.DefineThunks([]string{"x", "x"}, []*Thunk{thunk, thunk}); !errors.Is(err, ErrDuplicateBinding) {
		t.Fatalf("duplicate batch name error = %v", err)
	}
	if err := env.DefineThunks([]string{"x"}, []*Thunk{nil}); !errors.Is(err, ErrInvalidThunk) {
		t.Fatalf("nil thunk error = %v", err)
	}
	if env.HasLocal("x") {
		t.Fatal("invalid batch modified the environment")
	}
}


func TestEnvironmentFingerprintTracksAncestorMutations(t *testing.T) {
	parent := NewEnvironment(nil)
	child := parent.Child()
	initial := child.Fingerprint()
	snapshot := snapshotEnvironment(child)
	if got := snapshot.Fingerprint(); got != initial {
		t.Fatalf("snapshot fingerprint = %q, want %q", got, initial)
	}

	if err := parent.Define("base", NumberFromInt64(10)); err != nil {
		t.Fatal(err)
	}
	updated := child.Fingerprint()
	if updated == initial {
		t.Fatal("child fingerprint did not change after parent mutation")
	}
	snapshot = snapshotEnvironment(child)
	if got := snapshot.Fingerprint(); got != updated {
		t.Fatalf("updated snapshot fingerprint = %q, want %q", got, updated)
	}
	if got, err := snapshot.Get("base"); err != nil || got.String() != "10" {
		t.Fatalf("snapshot parent lookup = %v, %v; want 10", got, err)
	}
}

func TestSnapshotEnvironmentPreservesUninitializedParentBinding(t *testing.T) {
	parent := NewEnvironment(nil)
	if err := parent.Declare("pending"); err != nil {
		t.Fatal(err)
	}
	child := parent.Child()
	snapshot := snapshotEnvironment(child)
	if _, err := snapshot.Get("pending"); !errors.Is(err, ErrUninitializedBinding) {
		t.Fatalf("snapshot lookup error = %v; want ErrUninitializedBinding", err)
	}
	if err := parent.Initialize("pending", NumberFromInt64(7)); err != nil {
		t.Fatal(err)
	}
	if _, err := snapshot.Get("pending"); !errors.Is(err, ErrUninitializedBinding) {
		t.Fatalf("snapshot changed after source initialization: %v", err)
	}
	if got, err := snapshotEnvironment(child).Get("pending"); err != nil || got.String() != "7" {
		t.Fatalf("new snapshot lookup = %v, %v; want 7", got, err)
	}
}


func TestSnapshotEnvironmentConcurrentWithParentInitialization(t *testing.T) {
	parent := NewEnvironment(nil)
	if err := parent.Declare("ready"); err != nil {
		t.Fatal(err)
	}
	child := parent.Child()

	start := make(chan struct{})
	errs := make(chan error, 1)
	const readers = 16
	var workers sync.WaitGroup
	workers.Add(readers)
	for i := 0; i < readers; i++ {
		go func() {
			defer workers.Done()
			<-start
			for attempt := 0; attempt < 100; attempt++ {
				snapshot := snapshotEnvironment(child)
				value, err := snapshot.Get("ready")
				if err == nil {
					if value.String() != "1" {
						select { case errs <- fmt.Errorf("snapshot value = %v; want 1", value): default: }
						return
					}
					continue
				}
				if !errors.Is(err, ErrUninitializedBinding) {
					select { case errs <- fmt.Errorf("snapshot lookup error = %w", err): default: }
					return
				}
			}
		}()
	}
	close(start)
	if err := parent.Initialize("ready", NumberFromInt64(1)); err != nil {
		t.Fatal(err)
	}
	workers.Wait()
	select {
	case err := <-errs:
		t.Fatal(err)
	default:
	}
}

func TestSnapshotEnvironmentConcurrentAcrossMultipleScopesIsGenerationConsistent(t *testing.T) {
	parent := NewEnvironment(nil)
	child := parent.Child()
	start := make(chan struct{})
	done := make(chan struct{})
	errs := make(chan error, 2)
	var writers sync.WaitGroup
	writers.Add(2)
	go func() {
		defer writers.Done()
		<-start
		for index := 0; index < 200; index++ {
			if err := parent.Define(fmt.Sprintf("parent_%03d", index), NumberFromInt64(int64(index))); err != nil {
				select { case errs <- err: default: }
				return
			}
		}
	}()
	go func() {
		defer writers.Done()
		<-start
		for index := 0; index < 200; index++ {
			if err := child.Define(fmt.Sprintf("child_%03d", index), NumberFromInt64(int64(index))); err != nil {
				select { case errs <- err: default: }
				return
			}
		}
	}()
	go func() {
		writers.Wait()
		close(done)
	}()

	close(start)
	checkSnapshot := func(snapshot *Environment) {
		t.Helper()
		if snapshot == nil || snapshot.parent == nil {
			t.Fatal("snapshot lost child/parent scope topology")
		}
		for label, scope := range map[string]*Environment{"child": snapshot, "parent": snapshot.parent} {
			revision := scope.revision.Load()
			if revision != uint64(len(scope.bindings)) {
				t.Fatalf("%s snapshot mixed revisions: revision=%d local bindings=%d", label, revision, len(scope.bindings))
			}
		}
	}
	for {
		select {
		case <-done:
			checkSnapshot(snapshotEnvironment(child))
			select {
			case err := <-errs:
				t.Fatal(err)
			default:
			}
			return
		default:
			checkSnapshot(snapshotEnvironment(child))
		}
	}
}

func TestEnvironmentDefineValuesIsAtomic(t *testing.T) {
	env := NewEnvironment(nil)
	if err := env.Define("occupied", NumberFromInt64(9)); err != nil {
		t.Fatal(err)
	}
	err := env.DefineValues(
		[]string{"new", "occupied"},
		[]Value{NumberFromInt64(1), NumberFromInt64(2)},
	)
	if !errors.Is(err, ErrDuplicateBinding) {
		t.Fatalf("batch conflict error = %v, want ErrDuplicateBinding", err)
	}
	if env.HasLocal("new") {
		t.Fatal("failed batch partially installed a value")
	}
	if got, err := env.Get("occupied"); err != nil || got.String() != "9" {
		t.Fatalf("existing value changed: %v, %v", got, err)
	}
	if err := env.DefineValues(
		[]string{"first", "second"},
		[]Value{NumberFromInt64(1), NumberFromInt64(2)},
	); err != nil {
		t.Fatal(err)
	}
	if got, err := env.Get("second"); err != nil || got.String() != "2" {
		t.Fatalf("second batch value = %v, %v", got, err)
	}
}

func TestEnvironmentDefineValuesRejectsMalformedBatch(t *testing.T) {
	env := NewEnvironment(nil)
	for _, test := range []struct {
		name string
		names []string
		values []Value
		want error
	}{
		{name: "count mismatch", names: []string{"x"}, values: nil},
		{name: "empty name", names: []string{""}, values: []Value{NullValue()}},
		{name: "duplicate names", names: []string{"x", "x"}, values: []Value{NullValue(), NullValue()}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := env.DefineValues(test.names, test.values); err == nil {
				t.Fatal("malformed batch unexpectedly succeeded")
			}
			if len(env.LocalNames()) != 0 {
				t.Fatalf("malformed batch modified environment: %v", env.LocalNames())
			}
		})
	}
}

func TestEnvironmentDefineValuesAllowsParentShadowing(t *testing.T) {
	parent := NewEnvironment(nil)
	if err := parent.Define("shared", NumberFromInt64(1)); err != nil {
		t.Fatal(err)
	}
	child := parent.Child()
	if err := child.DefineValues([]string{"shared"}, []Value{NumberFromInt64(2)}); err != nil {
		t.Fatal(err)
	}
	if got, err := child.Get("shared"); err != nil || got.String() != "2" {
		t.Fatalf("child shadow = %v, %v", got, err)
	}
	if got, err := parent.Get("shared"); err != nil || got.String() != "1" {
		t.Fatalf("parent binding changed = %v, %v", got, err)
	}
}
