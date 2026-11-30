package runtime

import (
	"errors"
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
