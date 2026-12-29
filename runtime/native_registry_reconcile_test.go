package runtime

import (
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func evaluateNativeTestSource(t *testing.T, source string, environment *Environment) (Value, error) {
	t.Helper()
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse %q: %v", source, diagnostics)
	}
	return NewEvaluator().Evaluate(program.Expression, environment)
}

func nativeReturning(name string, number int64) *NativeFunction {
	return &NativeFunction{
		Name: name,
		Implementation: func([]Value) (Value, error) {
			return NumberFromInt64(number), nil
		},
	}
}

func TestNativeRegistryReconcileReplacesAndRemovesOwnedBindings(t *testing.T) {
	registry := NewNativeRegistry()
	if err := registry.RegisterBatch([]*NativeFunction{
		nativeReturning("alpha", 1),
		nativeReturning("beta", 2),
	}); err != nil {
		t.Fatal(err)
	}
	parent := NewEnvironment(nil)
	if err := parent.Define("parentValue", NumberFromInt64(90)); err != nil {
		t.Fatal(err)
	}
	environment := NewEnvironment(parent)
	if err := environment.Define("hostValue", NumberFromInt64(80)); err != nil {
		t.Fatal(err)
	}
	if revision, err := registry.ReconcileVersioned(environment); err != nil || revision != 1 {
		t.Fatalf("initial reconcile = revision %d, error %v", revision, err)
	}

	if err := registry.ReplaceBatch([]*NativeFunction{
		nativeReturning("alpha", 10),
		nativeReturning("gamma", 3),
	}); err != nil {
		t.Fatal(err)
	}
	if err := registry.Unregister("beta"); err != nil {
		t.Fatal(err)
	}
	if revision, err := registry.ReconcileVersioned(environment); err != nil || revision != 3 {
		t.Fatalf("second reconcile = revision %d, error %v", revision, err)
	}

	for name, want := range map[string]string{"alpha()": "10", "gamma()": "3", "hostValue": "80", "parentValue": "90"} {
		value, err := evaluateNativeTestSource(t, name, environment)
		if err != nil || value.String() != want {
			t.Fatalf("%s = %v, %v; want %s", name, value, err, want)
		}
	}
	if _, err := environment.Get("beta"); !errors.Is(err, ErrUnknownBinding) {
		t.Fatalf("removed native binding error = %v, want ErrUnknownBinding", err)
	}
}

func TestNativeRegistryReconcileConflictIsAtomic(t *testing.T) {
	registry := NewNativeRegistry()
	if err := registry.RegisterBatch([]*NativeFunction{
		nativeReturning("managed", 1),
		nativeReturning("occupied", 2),
	}); err != nil {
		t.Fatal(err)
	}
	environment := NewEnvironment(nil)
	if err := environment.Define("occupied", NumberFromInt64(99)); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.ReconcileVersioned(environment); !errors.Is(err, ErrDuplicateBinding) {
		t.Fatalf("reconcile conflict = %v, want ErrDuplicateBinding", err)
	}
	if environment.HasLocal("managed") {
		t.Fatal("failed reconcile partially installed managed binding")
	}
	value, err := environment.Get("occupied")
	if err != nil || value.String() != "99" {
		t.Fatalf("host binding after failed reconcile = %v, %v", value, err)
	}
}

func TestNativeRegistryReconcileTracksOwnershipAcrossRegistries(t *testing.T) {
	first := NewNativeRegistry()
	second := NewNativeRegistry()
	if err := first.Register(nativeReturning("shared", 1)); err != nil {
		t.Fatal(err)
	}
	if err := second.Register(nativeReturning("shared", 2)); err != nil {
		t.Fatal(err)
	}
	environment := NewEnvironment(nil)
	if _, err := first.ReconcileVersioned(environment); err != nil {
		t.Fatal(err)
	}
	if _, err := second.ReconcileVersioned(environment); !errors.Is(err, ErrDuplicateBinding) {
		t.Fatalf("second registry should not overwrite first registry: %v", err)
	}
	if err := first.Unregister("shared"); err != nil {
		t.Fatal(err)
	}
	if _, err := first.ReconcileVersioned(environment); err != nil {
		t.Fatal(err)
	}
	if environment.HasLocal("shared") {
		t.Fatal("first registry did not remove its stale binding")
	}
	if _, err := second.ReconcileVersioned(environment); err != nil {
		t.Fatalf("second registry could not claim released name: %v", err)
	}
	value, err := evaluateNativeTestSource(t, "shared()", environment)
	if err != nil || value.String() != "2" {
		t.Fatalf("second registry callable = %v, %v; want 2", value, err)
	}
}

func TestNativeRegistryReconcileEmptySnapshotRemovesOwnedBindings(t *testing.T) {
	registry := NewNativeRegistry()
	if err := registry.Register(nativeReturning("temporary", 7)); err != nil {
		t.Fatal(err)
	}
	environment := NewEnvironment(nil)
	if _, err := registry.ReconcileVersioned(environment); err != nil {
		t.Fatal(err)
	}
	if err := registry.Unregister("temporary"); err != nil {
		t.Fatal(err)
	}
	if revision, err := registry.ReconcileVersioned(environment); err != nil || revision != 2 {
		t.Fatalf("empty reconcile = revision %d, error %v", revision, err)
	}
	if environment.HasLocal("temporary") {
		t.Fatal("empty snapshot left stale native binding")
	}
}

func TestNativeRegistryReconcileRejectsOutOfOrderSnapshot(t *testing.T) {
	registry := NewNativeRegistry()
	if err := registry.Register(nativeReturning("versioned", 1)); err != nil {
		t.Fatal(err)
	}
	oldSnapshot := registry.VersionedSnapshot()
	environment := NewEnvironment(nil)
	oldNames := []string{oldSnapshot.Functions[0].Name}
	oldValues := []Value{FunctionValue(oldSnapshot.Functions[0])}
	if err := environment.ReplaceNativeValues(registry.registryIdentity(), oldSnapshot.Revision, oldNames, oldValues); err != nil {
		t.Fatal(err)
	}

	if err := registry.ReplaceBatch([]*NativeFunction{nativeReturning("versioned", 2)}); err != nil {
		t.Fatal(err)
	}
	if revision, err := registry.ReconcileVersioned(environment); err != nil || revision != 2 {
		t.Fatalf("new snapshot reconcile = revision %d, error %v", revision, err)
	}
	if err := environment.ReplaceNativeValues(registry.registryIdentity(), oldSnapshot.Revision, oldNames, oldValues); !errors.Is(err, ErrStaleNativeBindingRevision) {
		t.Fatalf("out-of-order snapshot error = %v, want ErrStaleNativeBindingRevision", err)
	}
	value, err := evaluateNativeTestSource(t, "versioned()", environment)
	if err != nil || value.String() != "2" {
		t.Fatalf("stale snapshot overwrote newer callable: %v, %v", value, err)
	}
}

func TestNativeRegistryReconcileSurvivesEnvironmentSnapshot(t *testing.T) {
	registry := NewNativeRegistry()
	if err := registry.RegisterBatch([]*NativeFunction{
		nativeReturning("before", 1),
		nativeReturning("removed", 2),
	}); err != nil {
		t.Fatal(err)
	}
	original := NewEnvironment(nil)
	if _, err := registry.ReconcileVersioned(original); err != nil {
		t.Fatal(err)
	}
	snapshot := snapshotEnvironment(original)

	if err := registry.ReplaceBatch([]*NativeFunction{
		nativeReturning("before", 10),
		nativeReturning("after", 3),
	}); err != nil {
		t.Fatal(err)
	}
	if err := registry.Unregister("removed"); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.ReconcileVersioned(snapshot); err != nil {
		t.Fatal(err)
	}

	for name, want := range map[string]string{"before()": "10", "after()": "3"} {
		value, err := evaluateNativeTestSource(t, name, snapshot)
		if err != nil || value.String() != want {
			t.Fatalf("snapshot %s = %v, %v; want %s", name, value, err, want)
		}
	}
	if snapshot.HasLocal("removed") {
		t.Fatal("snapshot retained stale registry binding")
	}
	for name, want := range map[string]string{"before()": "1", "removed()": "2"} {
		value, err := evaluateNativeTestSource(t, name, original)
		if err != nil || value.String() != want {
			t.Fatalf("original %s = %v, %v; want %s", name, value, err, want)
		}
	}
}
