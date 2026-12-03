package runtime

import (
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func evaluateProgramSource(t *testing.T, source string) (Value, error) {
	t.Helper()
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse program: %v", diagnostics)
	}
	return NewEvaluator().EvaluateProgram(program, NewEnvironment(nil))
}

func TestSectionRuntimeExportsSharedMembersLazily(t *testing.T) {
	value, err := evaluateProgramSource(t, `section Sales;
		shared Total = Taxed + 10;
		Taxed = Base * 2;
		Base = 15;
		Unused = Missing;
	`)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok, err := value.FieldWithContext("Total", NewEvaluationContext()); err != nil || !ok || got.String() != "40" {
		t.Fatalf("Total = %v, %v, %v", got, ok, err)
	}
	if _, ok, _ := value.FieldWithContext("Taxed", NewEvaluationContext()); ok {
		t.Fatal("private member was exported")
	}
	if _, ok, _ := value.FieldWithContext("Unused", NewEvaluationContext()); ok {
		t.Fatal("unshared unused member was exported")
	}
}

func TestSectionRuntimeSupportsForwardReferencesAndDetectsCycles(t *testing.T) {
	value, err := evaluateProgramSource(t, `section Demo;
		shared Result = Later + 1;
		Later = 8;
	`)
	if err != nil {
		t.Fatal(err)
	}
	got, ok, err := value.FieldWithContext("Result", NewEvaluationContext())
	if err != nil || !ok || got.String() != "9" {
		t.Fatalf("forward reference result = %v, %v, %v", got, ok, err)
	}

	value, err = evaluateProgramSource(t, `section Cycle;
		shared A = B;
		B = A;
	`)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = value.FieldWithContext("A", NewEvaluationContext())
	if !errors.Is(err, ErrCyclicThunk) {
		t.Fatalf("cycle error = %v, want ErrCyclicThunk", err)
	}
}

func TestSectionRuntimeMultipleSectionsAndDuplicateMembers(t *testing.T) {
	value, err := evaluateProgramSource(t, `section First;
		shared Value = 1;
		section Second;
		shared Value = 2;
	`)
	if err != nil {
		t.Fatal(err)
	}
	first, ok := value.Field("First")
	if !ok { t.Fatal("missing First section") }
	second, ok := value.Field("Second")
	if !ok { t.Fatal("missing Second section") }
	if got, ok, _ := first.FieldWithContext("Value", NewEvaluationContext()); !ok || got.String() != "1" {
		t.Fatalf("First.Value = %v", got)
	}
	if got, ok, _ := second.FieldWithContext("Value", NewEvaluationContext()); !ok || got.String() != "2" {
		t.Fatalf("Second.Value = %v", got)
	}

	program, diagnostics := parser.Parse(`section Bad; shared A = 1; A = 2;`)
	if len(diagnostics) != 0 { t.Fatal(diagnostics) }
	if _, err := NewEvaluator().EvaluateProgram(program, NewEnvironment(nil)); err == nil {
		t.Fatal("expected duplicate member error")
	}
}

func TestSectionRuntimeCrossSectionAccess(t *testing.T) {
	value, err := evaluateProgramSource(t, `section First;
		shared Answer = Second!Value + 2;
		section Second;
		shared Value = 40;
	`)
	if err != nil { t.Fatal(err) }
	first, ok := value.Field("First")
	if !ok { t.Fatal("missing First") }
	got, found, err := first.FieldWithContext("Answer", NewEvaluationContext())
	if err != nil || !found || got.String() != "42" {
		t.Fatalf("cross-section member = %v, %v, %v", got, found, err)
	}
}


func TestSectionRuntimeDetectsCrossSectionCycles(t *testing.T) {
	value, err := evaluateProgramSource(t, `section First;
		shared Value = Second!Value;
		section Second;
		shared Value = First!Value;
	`)
	if err != nil {
		t.Fatalf("initializing mutually dependent sections should remain lazy: %v", err)
	}
	first, ok := value.Field("First")
	if !ok {
		t.Fatal("missing First section")
	}
	_, found, err := first.FieldWithContext("Value", NewEvaluationContext())
	if !found {
		t.Fatal("First.Value was not exported")
	}
	if !errors.Is(err, ErrCyclicThunk) {
		t.Fatalf("cross-section cycle error = %v, want ErrCyclicThunk", err)
	}
}

func TestSectionRuntimeForwardReferenceAcrossThreeSections(t *testing.T) {
	value, err := evaluateProgramSource(t, `section Alpha;
		shared Result = Beta!Intermediate + 1;
		section Beta;
		shared Intermediate = Gamma!Base * 2;
		section Gamma;
		shared Base = 20;
	`)
	if err != nil {
		t.Fatalf("initializing forward-referencing sections: %v", err)
	}
	alpha, ok := value.Field("Alpha")
	if !ok {
		t.Fatal("missing Alpha section")
	}
	got, found, err := alpha.FieldWithContext("Result", NewEvaluationContext())
	if err != nil || !found || got.String() != "41" {
		t.Fatalf("Alpha.Result = %v, %v, %v; want 41, true, nil", got, found, err)
	}
}

func TestSectionRuntimeRejectsDuplicateSectionNames(t *testing.T) {
	program, diagnostics := parser.Parse(`section Repeated; shared A = 1; section Repeated; shared B = 2;`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse duplicate sections: %v", diagnostics)
	}
	if _, err := NewEvaluator().EvaluateProgram(program, NewEnvironment(nil)); err == nil {
		t.Fatal("expected duplicate section name to be rejected")
	}
}
