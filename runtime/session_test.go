package runtime

import (
	"context"
	"fmt"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/parser"
	"github.com/jilieryuyi/go-m/semantic"
)

func parseSessionProgram(t *testing.T, source string) *ast.Program {
	t.Helper()
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse program: %v", diagnostics)
	}
	return program
}

func TestEvaluationSessionSnapshotsProgramAndEnvironment(t *testing.T) {
	program := parseSessionProgram(t, `section Snapshot; shared Result = Base + 1;`)
	environment := NewEnvironment(nil)
	if err := environment.Define("Base", NumberFromInt64(10)); err != nil {
		t.Fatal(err)
	}
	session, err := NewEvaluationSession(nil, program, environment, 17)
	if err != nil {
		t.Fatal(err)
	}
	if session.Revision() != 17 {
		t.Fatalf("revision = %d, want 17", session.Revision())
	}

	// Both caller-owned inputs may change after session construction. The
	// session must continue to execute the exact source and bindings it captured.
	program.Sections[0].Members[0].Value.(*ast.BinaryExpr).Right.(*ast.Literal).Value = "100"
	if err := environment.Define("Late", NumberFromInt64(500)); err != nil {
		t.Fatal(err)
	}
	program.Sections[0].Members[0].Value.(*ast.BinaryExpr).Left.(*ast.Identifier).Name = "Late"

	value, err := session.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	got, found, err := value.FieldWithContext("Result", NewEvaluationContext())
	if err != nil || !found || got.String() != "11" {
		t.Fatalf("snapshot result = %v, %v, %v; want 11", got, found, err)
	}
}

func TestEvaluationSessionMemoizesProgramInitialization(t *testing.T) {
	program := parseSessionProgram(t, `section Demo; shared Result = Host + 1;`)
	environment := NewEnvironment(nil)
	var calls atomic.Int32
	if err := environment.DefineThunk("Host", NewThunk(func(*EvaluationContext) (Value, error) {
		calls.Add(1)
		return NumberFromInt64(41), nil
	})); err != nil {
		t.Fatal(err)
	}
	session, err := NewEvaluationSession(nil, program, environment, 1)
	if err != nil {
		t.Fatal(err)
	}
	first, err := session.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	second, err := session.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	if first.Kind() != second.Kind() {
		t.Fatalf("repeated session result kinds differ: %v and %v", first.Kind(), second.Kind())
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("program initialization forced lazy Host %d times; want 0", got)
	}
	for _, value := range []Value{first, second} {
		result, found, err := value.FieldWithContext("Result", NewEvaluationContext())
		if err != nil || !found || result.String() != "42" {
			t.Fatalf("Result = %v, %v, %v; want 42", result, found, err)
		}
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("Host thunk calls = %d, want 1", got)
	}
}

func TestEvaluationSessionCanceledOwnerCanRetry(t *testing.T) {
	program := parseSessionProgram(t, `42`)
	session, err := NewEvaluationSession(nil, program, NewEnvironment(nil), 3)
	if err != nil {
		t.Fatal(err)
	}
	host, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := session.EvaluateWithContext(NewEvaluationContextWithContext(host)); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled evaluation error = %v, want context.Canceled", err)
	}
	value, err := session.Evaluate()
	if err != nil || value.String() != "42" {
		t.Fatalf("retry = %v, %v; want 42", value, err)
	}
}

func TestNewEvaluationSessionRejectsInvalidProgram(t *testing.T) {
	if _, err := NewEvaluationSession(nil, nil, nil, 0); !errors.Is(err, ErrProgramHasNoExpression) {
		t.Fatalf("nil program error = %v", err)
	}
	program, diagnostics := parser.Parse(`if true then 1 else`)
	if len(diagnostics) == 0 { t.Fatal("expected syntax diagnostics") }
	if _, err := NewEvaluationSession(nil, program, nil, 0); !errors.Is(err, ErrProgramHasSyntaxErrors) {
		t.Fatalf("syntax-error program error = %v", err)
	}
}


func TestEvaluationSessionForwardsExpressionContextAndRetriesBudgetFailure(t *testing.T) {
	program := parseSessionProgram(t, `Host`)
	environment := NewEnvironment(nil)
	var attempts atomic.Int32
	if err := environment.DefineThunk("Host", NewThunk(func(context *EvaluationContext) (Value, error) {
		attempts.Add(1)
		if err := context.consumeRows(2); err != nil {
			return Value{}, err
		}
		return NumberFromInt64(42), nil
	})); err != nil {
		t.Fatal(err)
	}
	session, err := NewEvaluationSession(nil, program, environment, 4)
	if err != nil {
		t.Fatal(err)
	}
	limited := NewEvaluationContextWithRowLimit(context.Background(), 1)
	if _, err := session.EvaluateWithContext(limited); !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("limited evaluation error = %v, want ErrEvaluationRowLimit", err)
	}
	value, err := session.Evaluate()
	if err != nil || value.String() != "42" {
		t.Fatalf("retry result = %v, %v; want 42", value, err)
	}
	if got := attempts.Load(); got != 2 {
		t.Fatalf("Host attempts = %d, want 2", got)
	}
}


type memberCacheTestCallable struct{}

func (memberCacheTestCallable) Call([]Value) Value { return NullValue() }

func TestMemberValueCacheAcceptsOnlyDetachedScalarValues(t *testing.T) {
	cache := NewMemberValueCache()
	identity := semantic.MemberIdentity{Section: "Main", Member: "N"}
	if err := cache.Store(identity, NumberFromInt64(42)); err != nil {
		t.Fatalf("store number: %v", err)
	}
	got, ok := cache.Lookup(identity)
	if !ok || got.String() != "42" {
		t.Fatalf("lookup = %v, %v; want 42", got, ok)
	}
	if err := cache.Store(semantic.MemberIdentity{Section: "Main", Member: "List"}, ListValue(NumberFromInt64(1))); !errors.Is(err, ErrValueNotReusable) {
		t.Fatalf("list cache error = %v, want ErrValueNotReusable", err)
	}
	if err := cache.Store(semantic.MemberIdentity{Section: "Main", Member: "Function"}, FunctionValue(memberCacheTestCallable{})); !errors.Is(err, ErrValueNotReusable) {
		t.Fatalf("function cache error = %v, want ErrValueNotReusable", err)
	}
}

func TestEvaluationSessionSeedsCachedSectionScalars(t *testing.T) {
	program := parseSessionProgram(t, `section Main; shared A = 1; shared B = 2;`)
	environment := NewEnvironment(nil)
	cache := NewMemberValueCache().BindEnvironment(environment)
	if err := cache.Store(semantic.MemberIdentity{Section: "Main", Member: "A"}, NumberFromInt64(99)); err != nil {
		t.Fatal(err)
	}
	session, err := NewEvaluationSessionWithMemberCache(nil, program, environment, 2, cache)
	if err != nil {
		t.Fatal(err)
	}
	value, err := session.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	got, found, err := value.FieldWithContext("A", NewEvaluationContext())
	if err != nil || !found || got.String() != "99" {
		t.Fatalf("seeded A = %v, %v, %v; want 99", got, found, err)
	}
	got, found, err = value.FieldWithContext("B", NewEvaluationContext())
	if err != nil || !found || got.String() != "2" {
		t.Fatalf("unseeded B = %v, %v, %v; want 2", got, found, err)
	}
}

func TestMemberValueCacheRetainsOnlyUnaffectedCurrentMembers(t *testing.T) {
	oldProgram := parseSessionProgram(t, `section Main; shared A = 1; shared B = 2;`)
	newProgram := parseSessionProgram(t, `section Main; shared A = 3; shared B = 2; shared C = 4;`)
	oldGraph := semantic.BuildDependencyGraph(oldProgram, semantic.Resolve(oldProgram))
	newGraph := semantic.BuildDependencyGraph(newProgram, semantic.Resolve(newProgram))
	diff := semantic.CompareDependencyGraphs(oldGraph, newGraph)
	cache := NewMemberValueCache().BindEnvironment(nil)
	for name, value := range map[string]Value{"A": NumberFromInt64(1), "B": NumberFromInt64(2)} {
		if err := cache.Store(semantic.MemberIdentity{Section: "Main", Member: name}, value); err != nil {
			t.Fatal(err)
		}
	}
	retained := cache.RetainUnchanged(diff, oldGraph, newGraph)
	if _, ok := retained.Lookup(semantic.MemberIdentity{Section: "Main", Member: "A"}); ok {
		t.Fatal("modified A must not be retained")
	}
	if value, ok := retained.Lookup(semantic.MemberIdentity{Section: "Main", Member: "B"}); !ok || value.String() != "2" {
		t.Fatalf("unchanged B cache = %v, %v; want 2", value, ok)
	}
	if _, ok := retained.Lookup(semantic.MemberIdentity{Section: "Main", Member: "C"}); ok {
		t.Fatal("new C must not be present in previous cache")
	}
}


func TestMemberValueCacheInvalidatesConsumersTransitively(t *testing.T) {
	oldProgram := parseSessionProgram(t, `section Main; shared A = B + 1; shared B = 1; shared C = 7;`)
	newProgram := parseSessionProgram(t, `section Main; shared A = B + 1; shared B = 2; shared C = 7;`)
	oldGraph := semantic.BuildDependencyGraph(oldProgram, semantic.Resolve(oldProgram))
	newGraph := semantic.BuildDependencyGraph(newProgram, semantic.Resolve(newProgram))
	diff := semantic.CompareDependencyGraphs(oldGraph, newGraph)
	cache := NewMemberValueCache().BindEnvironment(nil)
	for name, value := range map[string]Value{"A": NumberFromInt64(2), "B": NumberFromInt64(1), "C": NumberFromInt64(7)} {
		if err := cache.Store(semantic.MemberIdentity{Section: "Main", Member: name}, value); err != nil {
			t.Fatal(err)
		}
	}
	retained := cache.RetainUnchanged(diff, oldGraph, newGraph)
	for _, name := range []string{"A", "B"} {
		if _, ok := retained.Lookup(semantic.MemberIdentity{Section: "Main", Member: name}); ok {
			t.Fatalf("changed member or transitive consumer %s was retained", name)
		}
	}
	if value, ok := retained.Lookup(semantic.MemberIdentity{Section: "Main", Member: "C"}); !ok || value.String() != "7" {
		t.Fatalf("unrelated C cache = %v, %v; want 7", value, ok)
	}
}


func TestEnvironmentFingerprintChangesAfterHostBindingMutation(t *testing.T) {
	environment := NewEnvironment(nil)
	before := environment.Fingerprint()
	if err := environment.Define("Base", NumberFromInt64(10)); err != nil {
		t.Fatal(err)
	}
	after := environment.Fingerprint()
	if before == after {
		t.Fatal("environment fingerprint did not change after Define")
	}
	snapshot := snapshotEnvironment(environment)
	if snapshot.Fingerprint() != after {
		t.Fatalf("snapshot fingerprint = %q, want %q", snapshot.Fingerprint(), after)
	}
}

func TestEvaluationSessionRejectsCacheFromMutatedEnvironment(t *testing.T) {
	environment := NewEnvironment(nil)
	if err := environment.Define("Base", NumberFromInt64(10)); err != nil {
		t.Fatal(err)
	}
	cache := NewMemberValueCache().BindEnvironment(environment)
	identity := semantic.MemberIdentity{Section: "Main", Member: "A"}
	if err := cache.Store(identity, NumberFromInt64(99)); err != nil {
		t.Fatal(err)
	}
	if err := environment.Define("Other", NumberFromInt64(20)); err != nil {
		t.Fatal(err)
	}
	program := parseSessionProgram(t, `section Main; shared A = 1;`)
	session, err := NewEvaluationSessionWithMemberCache(nil, program, environment, 3, cache)
	if err != nil {
		t.Fatal(err)
	}
	value, err := session.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	got, found, err := value.FieldWithContext("A", NewEvaluationContext())
	if err != nil || !found || got.String() != "1" {
		t.Fatalf("cache should be rejected after host mutation: %v, %v, %v", got, found, err)
	}
}

func TestMemberValueCacheRequiresEnvironmentBinding(t *testing.T) {
	cache := NewMemberValueCache()
	identity := semantic.MemberIdentity{Section: "Main", Member: "A"}
	if err := cache.Store(identity, NumberFromInt64(99)); err != nil {
		t.Fatal(err)
	}
	program := parseSessionProgram(t, `section Main; shared A = 1;`)
	session, err := NewEvaluationSessionWithMemberCache(nil, program, nil, 4, cache)
	if err != nil {
		t.Fatal(err)
	}
	value, err := session.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	got, found, err := value.FieldWithContext("A", NewEvaluationContext())
	if err != nil || !found || got.String() != "1" {
		t.Fatalf("unbound cache should be rejected: %v, %v, %v", got, found, err)
	}
}


func TestEvaluationSessionExportsOnlyCompletedScalarMembers(t *testing.T) {
	environment := NewEnvironment(nil)
	program := parseSessionProgram(t, `section Main; shared A = 10; shared B = 20;`)
	session, err := NewEvaluationSession(nil, program, environment, 10)
	if err != nil {
		t.Fatal(err)
	}
	value, err := session.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	if _, found, err := value.FieldWithContext("A", NewEvaluationContext()); err != nil || !found {
		t.Fatalf("force A: found=%v err=%v", found, err)
	}
	cache := session.ExportCompletedMemberValues()
	if got, ok := cache.Lookup(semantic.MemberIdentity{Section: "Main", Member: "A"}); !ok || got.String() != "10" {
		t.Fatalf("exported A = %v, %v; want 10", got, ok)
	}
	if _, ok := cache.Lookup(semantic.MemberIdentity{Section: "Main", Member: "B"}); ok {
		t.Fatal("pending B must not be forced or exported")
	}
}

func TestExportedMemberCacheFeedsNextSessionAfterGraphDiff(t *testing.T) {
	environment := NewEnvironment(nil)
	oldProgram := parseSessionProgram(t, `section Main; shared A = 10; shared B = 20;`)
	newProgram := parseSessionProgram(t, `section Main; shared A = 10; shared B = 30;`)
	oldSession, err := NewEvaluationSession(nil, oldProgram, environment, 1)
	if err != nil {
		t.Fatal(err)
	}
	oldValue, err := oldSession.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := oldValue.FieldWithContext("A", NewEvaluationContext()); err != nil {
		t.Fatal(err)
	}
	cache := oldSession.ExportCompletedMemberValues()
	oldGraph := semantic.BuildDependencyGraph(oldProgram, semantic.Resolve(oldProgram))
	newGraph := semantic.BuildDependencyGraph(newProgram, semantic.Resolve(newProgram))
	cache = cache.RetainUnchanged(semantic.CompareDependencyGraphs(oldGraph, newGraph), oldGraph, newGraph)

	newSession, err := NewEvaluationSessionWithMemberCache(nil, newProgram, environment, 2, cache)
	if err != nil {
		t.Fatal(err)
	}
	newValue, err := newSession.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	got, found, err := newValue.FieldWithContext("A", NewEvaluationContext())
	if err != nil || !found || got.String() != "10" {
		t.Fatalf("reused A = %v, %v, %v; want 10", got, found, err)
	}
	got, found, err = newValue.FieldWithContext("B", NewEvaluationContext())
	if err != nil || !found || got.String() != "30" {
		t.Fatalf("recomputed B = %v, %v, %v; want 30", got, found, err)
	}
}


func TestNilEnvironmentSessionExportsReusableCache(t *testing.T) {
	program := parseSessionProgram(t, `section Main; shared A = 5;`)
	first, err := NewEvaluationSession(nil, program, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	value, err := first.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := value.FieldWithContext("A", NewEvaluationContext()); err != nil {
		t.Fatal(err)
	}
	cache := first.ExportCompletedMemberValues()
	if !cache.MatchesEnvironment(nil) {
		t.Fatal("exported cache should match nil host environment")
	}
	second, err := NewEvaluationSessionWithMemberCache(nil, program, nil, 2, cache)
	if err != nil {
		t.Fatal(err)
	}
	secondValue, err := second.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	got, found, err := secondValue.FieldWithContext("A", NewEvaluationContext())
	if err != nil || !found || got.String() != "5" {
		t.Fatalf("nil-environment reuse = %v, %v, %v; want 5", got, found, err)
	}
}


func TestMemberValueCacheRejectsDifferentEnvironmentLineage(t *testing.T) {
	first := NewEnvironment(nil)
	second := NewEnvironment(nil)
	if err := first.Define("Base", NumberFromInt64(10)); err != nil {
		t.Fatal(err)
	}
	if err := second.Define("Base", NumberFromInt64(10)); err != nil {
		t.Fatal(err)
	}
	cache := NewMemberValueCache().BindEnvironment(first)
	if cache.MatchesEnvironment(second) {
		t.Fatal("different environment lineages must not share a cache")
	}
}


func TestNewIncrementalEvaluationSessionComputesDiffAndReusesSafeMembers(t *testing.T) {
	environment := NewEnvironment(nil)
	oldProgram := parseSessionProgram(t, `section Main; shared A = 10; shared B = 20;`)
	newProgram := parseSessionProgram(t, `section Main; shared A = 10; shared B = 30;`)
	previous, err := NewEvaluationSession(nil, oldProgram, environment, 1)
	if err != nil {
		t.Fatal(err)
	}
	oldValue, err := previous.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := oldValue.FieldWithContext("A", NewEvaluationContext()); err != nil {
		t.Fatal(err)
	}
	next, diff, err := NewIncrementalEvaluationSession(previous, newProgram, environment, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(diff.Modified) != 1 || diff.Modified[0].Identity.Member != "B" {
		t.Fatalf("diff modified = %#v; want only B", diff.Modified)
	}
	newValue, err := next.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	got, found, err := newValue.FieldWithContext("A", NewEvaluationContext())
	if err != nil || !found || got.String() != "10" {
		t.Fatalf("incremental A = %v, %v, %v; want 10", got, found, err)
	}
	got, found, err = newValue.FieldWithContext("B", NewEvaluationContext())
	if err != nil || !found || got.String() != "30" {
		t.Fatalf("incremental B = %v, %v, %v; want 30", got, found, err)
	}
}


func TestNewIncrementalEvaluationSessionRejectsCacheAfterHostMutation(t *testing.T) {
	environment := NewEnvironment(nil)
	if err := environment.Define("Host", NumberFromInt64(10)); err != nil {
		t.Fatal(err)
	}
	program := parseSessionProgram(t, `section Main; shared A = Host + 1;`)
	previous, err := NewEvaluationSession(nil, program, environment, 1)
	if err != nil {
		t.Fatal(err)
	}
	value, err := previous.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	got, found, err := value.FieldWithContext("A", NewEvaluationContext())
	if err != nil || !found || got.String() != "11" {
		t.Fatalf("previous A = %v, %v, %v; want 11", got, found, err)
	}

	nextEnvironment := NewEnvironment(environment)
	if err := nextEnvironment.Define("Host", NumberFromInt64(20)); err != nil {
		t.Fatal(err)
	}
	next, diff, err := NewIncrementalEvaluationSession(previous, program, nextEnvironment, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(diff.Modified) != 0 {
		t.Fatalf("source-only diff unexpectedly modified members: %#v", diff.Modified)
	}
	nextValue, err := next.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	got, found, err = nextValue.FieldWithContext("A", NewEvaluationContext())
	if err != nil || !found || got.String() != "21" {
		t.Fatalf("incremental A after host mutation = %v, %v, %v; want 21", got, found, err)
	}
}

func TestNewIncrementalEvaluationSessionValidatesInputs(t *testing.T) {
	program := parseSessionProgram(t, `section Main; shared A = 1;`)
	if _, _, err := NewIncrementalEvaluationSession(nil, program, nil, 1); !errors.Is(err, ErrNilPreviousSession) {
		t.Fatalf("nil previous session error = %v; want ErrNilPreviousSession", err)
	}
	previous, err := NewEvaluationSession(nil, program, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := NewIncrementalEvaluationSession(previous, nil, nil, 2); !errors.Is(err, ErrProgramHasNoExpression) {
		t.Fatalf("nil next program error = %v; want ErrProgramHasNoExpression", err)
	}
	invalid, diagnostics := parser.Parse(`section Main; shared A = if true then 1 else;`)
	if len(diagnostics) == 0 {
		t.Fatal("expected syntax diagnostics")
	}
	if _, _, err := NewIncrementalEvaluationSession(previous, invalid, nil, 2); !errors.Is(err, ErrProgramHasSyntaxErrors) {
		t.Fatalf("invalid next program error = %v; want ErrProgramHasSyntaxErrors", err)
	}
}


func TestEvaluationSessionConcurrentReadersShareLazyMemberResult(t *testing.T) {
	const workers = 24
	program := parseSessionProgram(t, `section Main; shared Result = Host + 1;`)
	environment := NewEnvironment(nil)
	var hostCalls atomic.Int32
	if err := environment.DefineThunk("Host", NewThunk(func(*EvaluationContext) (Value, error) {
		hostCalls.Add(1)
		return NumberFromInt64(41), nil
	})); err != nil {
		t.Fatal(err)
	}
	session, err := NewEvaluationSession(nil, program, environment, 1)
	if err != nil {
		t.Fatal(err)
	}

	type outcome struct {
		value string
		err   error
	}
	results := make(chan outcome, workers)
	start := make(chan struct{})
	for worker := 0; worker < workers; worker++ {
		go func() {
			<-start
			value, evalErr := session.EvaluateWithContext(NewEvaluationContext())
			if evalErr != nil {
				results <- outcome{err: evalErr}
				return
			}
			field, found, fieldErr := value.FieldWithContext("Result", NewEvaluationContext())
			if fieldErr != nil {
				results <- outcome{err: fieldErr}
				return
			}
			if !found {
				results <- outcome{err: errors.New("Result field was not found")}
				return
			}
			results <- outcome{value: field.String()}
		}()
	}
	close(start)
	for worker := 0; worker < workers; worker++ {
		select {
		case got := <-results:
			if got.err != nil {
				t.Fatalf("concurrent session reader: %v", got.err)
			}
			if got.value != "42" {
				t.Fatalf("concurrent Result = %q; want 42", got.value)
			}
		}
	}
	if got := hostCalls.Load(); got != 1 {
		t.Fatalf("Host thunk calls = %d; want exactly one shared evaluation", got)
	}
}

func TestEvaluationSessionExposesDetachedDependencyComponents(t *testing.T) {
	program := parseSessionProgram(t, `section Main; shared A = B; shared B = A; shared C = B; shared D = 1;`)
	session, err := NewEvaluationSession(nil, program, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	components := session.DependencyComponents()
	position := make(map[semantic.MemberIdentity]int)
	for componentIndex, component := range components {
		for _, identity := range component {
			if previous, exists := position[identity]; exists {
				t.Fatalf("identity %s occurs in components %d and %d", identity, previous, componentIndex)
			}
			position[identity] = componentIndex
		}
	}
	a := semantic.MemberIdentity{Section: "Main", Member: "A"}
	b := semantic.MemberIdentity{Section: "Main", Member: "B"}
	c := semantic.MemberIdentity{Section: "Main", Member: "C"}
	d := semantic.MemberIdentity{Section: "Main", Member: "D"}
	if len(position) != 4 {
		t.Fatalf("dependency plan contains %d members; want A, B, C, and D", len(position))
	}
	for _, identity := range []semantic.MemberIdentity{a, b, c, d} {
		if _, exists := position[identity]; !exists {
			t.Fatalf("dependency plan is missing %s", identity)
		}
	}
	if position[a] != position[b] {
		t.Fatalf("mutual dependency A/B split: %d and %d", position[a], position[b])
	}
	if position[b] >= position[c] {
		t.Fatalf("dependency B component %d must precede C component %d", position[b], position[c])
	}
	if len(components) == 0 || len(components[0]) == 0 {
		t.Fatal("dependency components unexpectedly empty")
	}
	components[0][0] = semantic.MemberIdentity{}
	second := session.DependencyComponents()
	for _, component := range second {
		for _, identity := range component {
			if identity == (semantic.MemberIdentity{}) {
				t.Fatal("caller mutation changed the session dependency plan")
			}
		}
	}
}

func TestExpressionSessionHasNoSectionDependencyComponents(t *testing.T) {
	program := parseSessionProgram(t, `1 + 2`)
	session, err := NewEvaluationSession(nil, program, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got := session.DependencyComponents(); got != nil {
		t.Fatalf("expression dependency components = %#v; want nil", got)
	}
}

func TestEvaluationSessionStatsTrackReuseCompletionAndCalls(t *testing.T) {
	environment := NewEnvironment(nil)
	oldProgram := parseSessionProgram(t, `section Main; shared A = 10; shared B = A + 1;`)
	previous, err := NewEvaluationSession(nil, oldProgram, environment, 1)
	if err != nil {
		t.Fatal(err)
	}
	initial := previous.Stats()
	if initial.TotalMembers != 2 || initial.DependencyComponents != 2 || initial.ReusedMembers != 0 || initial.CompletedMembers != 0 || initial.EvaluationCalls != 0 {
		t.Fatalf("initial stats = %+v", initial)
	}
	value, err := previous.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	if _, found, err := value.FieldWithContext("B", NewEvaluationContext()); err != nil || !found {
		t.Fatalf("force B: found=%v err=%v", found, err)
	}
	completed := previous.Stats()
	if completed.CompletedMembers != 2 || completed.EvaluationCalls != 1 || completed.EvaluationFailures != 0 {
		t.Fatalf("completed stats = %+v; want 2 completed, 1 call, 0 failures", completed)
	}
	newProgram := parseSessionProgram(t, `section Main; shared A = 10; shared B = A + 2;`)
	next, _, err := NewIncrementalEvaluationSession(previous, newProgram, environment, 2)
	if err != nil {
		t.Fatal(err)
	}
	nextStats := next.Stats()
	if nextStats.ReusedMembers != 1 || nextStats.CompletedMembers != 1 || nextStats.TotalMembers != 2 {
		t.Fatalf("incremental stats = %+v; want one reused member out of two", nextStats)
	}
}

func TestEvaluationSessionMemberStatusesAreNonForcingAndTrackLifecycle(t *testing.T) {
	program := parseSessionProgram(t, `section Main; shared A = 10; shared B = A + 1; shared C = Missing;`)
	session, err := NewEvaluationSession(nil, program, NewEnvironment(nil), 1)
	if err != nil {
		t.Fatal(err)
	}
	statuses := session.MemberStatuses()
	var wantOrder []semantic.MemberIdentity
	for _, component := range session.dependencyGraph.DependencyOrder() {
		for _, member := range component {
			if identity, ok := session.dependencyGraph.IdentityOf(member); ok {
				wantOrder = append(wantOrder, identity)
			}
		}
	}
	if len(statuses) != len(wantOrder) {
		t.Fatalf("member status count = %d; dependency order has %d identities", len(statuses), len(wantOrder))
	}
	for i := range wantOrder {
		if statuses[i].Identity != wantOrder[i] {
			t.Fatalf("member status order[%d] = %+v; want %+v", i, statuses[i].Identity, wantOrder[i])
		}
	}
	if got := session.Stats().TotalMembers; got != len(wantOrder) {
		t.Fatalf("Stats().TotalMembers = %d; want %d", got, len(wantOrder))
	}
	if len(statuses) != 3 {
		t.Fatalf("initial member statuses = %#v; want three members", statuses)
	}
	for _, status := range statuses {
		if status.State != ThunkPending || status.Reused {
			t.Fatalf("initial member status = %+v; want pending and not reused", status)
		}
	}
	value, err := session.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	if _, found, err := value.FieldWithContext("B", NewEvaluationContext()); err != nil || !found {
		t.Fatalf("force B: found=%v err=%v", found, err)
	}
	if _, found, err := value.FieldWithContext("C", NewEvaluationContext()); err == nil || !found {
		t.Fatalf("force C: found=%v err=%v; want unresolved-name error", found, err)
	}
	byName := make(map[string]MemberEvaluationStatus)
	for _, status := range session.MemberStatuses() {
		byName[status.Identity.Member] = status
	}
	if byName["A"].State != ThunkCompleted || byName["B"].State != ThunkCompleted || byName["C"].State != ThunkFailed {
		t.Fatalf("member lifecycle statuses = %#v", byName)
	}
}

func TestIncrementalMemberStatusesIdentifyReusedMembers(t *testing.T) {
	environment := NewEnvironment(nil)
	previousProgram := parseSessionProgram(t, `section Main; shared A = 10; shared B = A + 1;`)
	previous, err := NewEvaluationSession(nil, previousProgram, environment, 1)
	if err != nil {
		t.Fatal(err)
	}
	value, err := previous.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	if _, found, err := value.FieldWithContext("B", NewEvaluationContext()); err != nil || !found {
		t.Fatalf("force B: found=%v err=%v", found, err)
	}
	currentProgram := parseSessionProgram(t, `section Main; shared A = 10; shared B = A + 2;`)
	next, _, err := NewIncrementalEvaluationSession(previous, currentProgram, environment, 2)
	if err != nil {
		t.Fatal(err)
	}
	statuses := next.MemberStatuses()
	if len(statuses) != 2 {
		t.Fatalf("incremental statuses = %#v; want two members", statuses)
	}
	for _, status := range statuses {
		switch status.Identity.Member {
		case "A":
			if !status.Reused || status.State != ThunkCompleted {
				t.Fatalf("A status = %+v; want completed reused value", status)
			}
		case "B":
			if status.Reused || status.State != ThunkPending {
				t.Fatalf("B status = %+v; want pending recomputation", status)
			}
		default:
			t.Fatalf("unexpected member status: %+v", status)
		}
	}
}

func TestEvaluationSessionAffectedDependencyComponentsPreserveSCCs(t *testing.T) {
	program := parseSessionProgram(t, `section Main; shared A = B; shared B = A; shared C = B; shared D = 1; shared E = D + 1;`)
	session, err := NewEvaluationSession(nil, program, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	a := semantic.MemberIdentity{Section: "Main", Member: "A"}
	b := semantic.MemberIdentity{Section: "Main", Member: "B"}
	c := semantic.MemberIdentity{Section: "Main", Member: "C"}
	d := semantic.MemberIdentity{Section: "Main", Member: "D"}
	e := semantic.MemberIdentity{Section: "Main", Member: "E"}
	unknown := semantic.MemberIdentity{Section: "Other", Member: "Missing"}
	components := session.AffectedDependencyComponents(a, a, unknown)
	if len(components) != 2 {
		t.Fatalf("affected components = %#v; want SCC(A,B) and C", components)
	}
	if len(components[0]) != 2 {
		t.Fatalf("first affected component = %#v; want complete A/B SCC", components[0])
	}
	first := map[semantic.MemberIdentity]bool{}
	for _, identity := range components[0] { first[identity] = true }
	if !first[a] || !first[b] {
		t.Fatalf("first component = %#v; want A and B together", components[0])
	}
	if len(components[1]) != 1 || components[1][0] != c {
		t.Fatalf("second affected component = %#v; want only C", components[1])
	}
	components[0][0] = unknown
	second := session.AffectedDependencyComponents(a)
	if len(second) != 2 { t.Fatalf("second plan = %#v; want two components", second) }
	for _, component := range second {
		for _, identity := range component {
			if identity == unknown { t.Fatal("caller mutation corrupted affected plan") }
		}
	}
	if got := session.AffectedDependencyComponents(unknown); len(got) != 0 {
		t.Fatalf("unknown-only affected plan = %#v; want empty", got)
	}
	if got := session.AffectedDependencyComponents(d); len(got) != 2 || got[0][0] != d || got[1][0] != e {
		t.Fatalf("D affected plan = %#v; want D then E", got)
	}
}

func TestEvaluationSessionMemberDependenciesExposeDirectInputs(t *testing.T) {
	program := parseSessionProgram(t, `section Source; shared Value = 1; section Consumer; shared Result = Source!Value; shared Total = Result + Source!Value; shared Independent = 9;`)
	session, err := NewEvaluationSession(nil, program, nil, 1)
	if err != nil { t.Fatal(err) }
	dependencies := session.MemberDependencies()
	got := make(map[semantic.MemberIdentity][]semantic.MemberIdentity, len(dependencies))
	for _, snapshot := range dependencies {
		if _, duplicate := got[snapshot.Identity]; duplicate { t.Fatalf("duplicate snapshot identity %s", snapshot.Identity) }
		got[snapshot.Identity] = snapshot.Dependencies
	}
	value := semantic.MemberIdentity{Section: "Source", Member: "Value"}
	result := semantic.MemberIdentity{Section: "Consumer", Member: "Result"}
	total := semantic.MemberIdentity{Section: "Consumer", Member: "Total"}
	independent := semantic.MemberIdentity{Section: "Consumer", Member: "Independent"}
	if len(got) != 4 { t.Fatalf("dependency snapshots contain %d members; want 4", len(got)) }
	if inputs := got[result]; len(inputs) != 1 || inputs[0] != value { t.Fatalf("Result inputs = %#v; want Source!Value", inputs) }
	if inputs := got[total]; len(inputs) != 2 || !containsMemberIdentity(inputs, result) || !containsMemberIdentity(inputs, value) {
		t.Fatalf("Total inputs = %#v; want Result and Source!Value", inputs)
	}
	if inputs := got[independent]; len(inputs) != 0 { t.Fatalf("Independent inputs = %#v; want none", inputs) }
	for index := range dependencies {
		if dependencies[index].Identity == result { dependencies[index].Dependencies[0] = independent }
	}
	for _, snapshot := range session.MemberDependencies() {
		if snapshot.Identity == result && (len(snapshot.Dependencies) != 1 || snapshot.Dependencies[0] != value) {
			t.Fatalf("caller mutation changed Result dependency snapshot: %#v", snapshot.Dependencies)
		}
	}
}

func containsMemberIdentity(identities []semantic.MemberIdentity, target semantic.MemberIdentity) bool {
	for _, identity := range identities {
		if identity == target {
			return true
		}
	}
	return false
}


func TestEvaluationSessionExposesDetachedDirectMemberDependents(t *testing.T) {
	program := parseSessionProgram(t, `section Main;
		shared A = 1;
		shared B = A + 1;
		shared C = A + 2;
		shared D = B + C;`)
	session, err := NewEvaluationSession(nil, program, nil, 1)
	if err != nil {
		t.Fatal(err)
	}

	snapshots := session.MemberDependents()
	byMember := make(map[string][]semantic.MemberIdentity, len(snapshots))
	for _, snapshot := range snapshots {
		byMember[snapshot.Identity.Member] = snapshot.Dependents
	}
	want := map[string][]string{
		"A": {"B", "C"},
		"B": {"D"},
		"C": {"D"},
		"D": nil,
	}
	if len(byMember) != len(want) {
		t.Fatalf("dependent snapshot count = %d; want %d: %#v", len(byMember), len(want), byMember)
	}
	for member, names := range want {
		got := byMember[member]
		if len(got) != len(names) {
			t.Fatalf("%s dependents = %#v; want %v", member, got, names)
		}
		for index, name := range names {
			if got[index] != (semantic.MemberIdentity{Section: "Main", Member: name}) {
				t.Fatalf("%s dependent[%d] = %v; want %s", member, index, got[index], name)
			}
		}
	}

	// Returned slices must not alias the graph's reverse index.
	for index := range snapshots {
		if snapshots[index].Identity.Member == "A" && len(snapshots[index].Dependents) != 0 {
			snapshots[index].Dependents[0] = semantic.MemberIdentity{}
		}
	}
	again := session.MemberDependents()
	for _, snapshot := range again {
		for _, dependent := range snapshot.Dependents {
			if dependent == (semantic.MemberIdentity{}) {
				t.Fatal("caller mutation changed the session's dependent snapshot")
			}
		}
	}
}

func TestExpressionSessionHasNoDirectMemberDependents(t *testing.T) {
	session, err := NewEvaluationSession(nil, parseSessionProgram(t, `1 + 2`), nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got := session.MemberDependents(); got != nil {
		t.Fatalf("expression dependent snapshots = %#v; want nil", got)
	}
}


func TestEvaluationSessionForwardAndReverseSnapshotsAreConsistentAndNonForcing(t *testing.T) {
	program := parseSessionProgram(t, `section Main;
		shared A = B + C;
		shared B = D;
		shared C = D;
		shared D = 1;
		shared E = A + C;`)
	session, err := NewEvaluationSession(nil, program, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	dependencies := session.MemberDependencies()
	dependents := session.MemberDependents()
	forward := make(map[semantic.MemberIdentity]map[semantic.MemberIdentity]bool, len(dependencies))
	reverse := make(map[semantic.MemberIdentity]map[semantic.MemberIdentity]bool, len(dependents))
	for _, snapshot := range dependencies {
		forward[snapshot.Identity] = make(map[semantic.MemberIdentity]bool, len(snapshot.Dependencies))
		for _, dependency := range snapshot.Dependencies {
			forward[snapshot.Identity][dependency] = true
		}
	}
	for _, snapshot := range dependents {
		reverse[snapshot.Identity] = make(map[semantic.MemberIdentity]bool, len(snapshot.Dependents))
		for _, dependent := range snapshot.Dependents {
			reverse[snapshot.Identity][dependent] = true
		}
	}
	if len(forward) != len(reverse) {
		t.Fatalf("forward snapshot members = %d; reverse = %d", len(forward), len(reverse))
	}
	for consumer, inputs := range forward {
		for dependency := range inputs {
			if !reverse[dependency][consumer] {
				t.Fatalf("forward edge %s -> %s is missing from reverse snapshot", consumer, dependency)
			}
		}
	}
	for dependency, consumers := range reverse {
		for consumer := range consumers {
			if !forward[consumer][dependency] {
				t.Fatalf("reverse edge %s <- %s is missing from forward snapshot", dependency, consumer)
			}
		}
	}
	for _, status := range session.MemberStatuses() {
		if status.State != ThunkPending || status.Reused {
			t.Fatalf("dependency inspection forced or reused %s: %+v", status.Identity, status)
		}
	}
}


func TestEvaluationSessionSchedulesAffectedComponentsFromIncrementalDiff(t *testing.T) {
	environment := NewEnvironment(nil)
	previousProgram := parseSessionProgram(t, `section Main;
		shared A = B;
		shared B = A;
		shared C = B;
		shared D = 1;`)
	previous, err := NewEvaluationSession(nil, previousProgram, environment, 1)
	if err != nil { t.Fatal(err) }
	currentProgram := parseSessionProgram(t, `section Main;
		shared A = B + 1;
		shared B = A;
		shared C = B;
		shared D = 1;`)
	current, diff, err := NewIncrementalEvaluationSession(previous, currentProgram, environment, 2)
	if err != nil { t.Fatal(err) }

	components := current.AffectedDependencyComponentsForDiff(previous, diff)
	if len(components) != 2 {
		t.Fatalf("affected components = %#v; want A/B SCC then C", components)
	}
	a := semantic.MemberIdentity{Section: "Main", Member: "A"}
	b := semantic.MemberIdentity{Section: "Main", Member: "B"}
	c := semantic.MemberIdentity{Section: "Main", Member: "C"}
	first := make(map[semantic.MemberIdentity]bool)
	for _, identity := range components[0] { first[identity] = true }
	if len(first) != 2 || !first[a] || !first[b] {
		t.Fatalf("first component = %#v; want complete A/B SCC", components[0])
	}
	if len(components[1]) != 1 || components[1][0] != c {
		t.Fatalf("second component = %#v; want C", components[1])
	}
}


func TestEvaluationSessionStatusTracksPendingCancellationAndCompletion(t *testing.T) {
	session, err := NewEvaluationSession(nil, parseSessionProgram(t, "1 + 2"), nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got := session.EvaluationStatus(); got != ThunkPending {
		t.Fatalf("initial session status = %v; want pending", got)
	}

	host, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := session.EvaluateWithContext(NewEvaluationContextWithContext(host)); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled evaluation error = %v; want context.Canceled", err)
	}
	if got := session.EvaluationStatus(); got != ThunkPending {
		t.Fatalf("status after caller cancellation = %v; want retryable pending", got)
	}

	value, err := session.Evaluate()
	if err != nil || value.String() != "3" {
		t.Fatalf("retry evaluation = %v, %v; want 3", value, err)
	}
	if got := session.EvaluationStatus(); got != ThunkCompleted {
		t.Fatalf("status after successful evaluation = %v; want completed", got)
	}
}

func TestEvaluationSessionStatusTracksEvaluatingAndFailed(t *testing.T) {
	environment := NewEnvironment(nil)
	started := make(chan struct{})
	release := make(chan struct{})
	if err := environment.DefineThunk("Host", NewThunk(func(*EvaluationContext) (Value, error) {
		close(started)
		<-release
		return NumberFromInt64(7), nil
	})); err != nil {
		t.Fatal(err)
	}
	session, err := NewEvaluationSession(nil, parseSessionProgram(t, "Host + 1"), environment, 1)
	if err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		_, evalErr := session.Evaluate()
		result <- evalErr
	}()
	<-started
	if got := session.EvaluationStatus(); got != ThunkEvaluating {
		t.Fatalf("in-flight session status = %v; want evaluating", got)
	}
	close(release)
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	if got := session.EvaluationStatus(); got != ThunkCompleted {
		t.Fatalf("completed session status = %v; want completed", got)
	}

	failed, err := NewEvaluationSession(nil, parseSessionProgram(t, "Missing"), nil, 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := failed.Evaluate(); err == nil {
		t.Fatal("expected unresolved identifier failure")
	}
	if got := failed.EvaluationStatus(); got != ThunkFailed {
		t.Fatalf("failed session status = %v; want failed", got)
	}
}

func TestNilEvaluationSessionStatusIsFailed(t *testing.T) {
	var session *EvaluationSession
	if got := session.EvaluationStatus(); got != ThunkFailed {
		t.Fatalf("nil session status = %v; want failed sentinel", got)
	}
}


func TestMemberValueCacheRetentionReportClassifiesEveryOutcome(t *testing.T) {
	oldProgram := parseSessionProgram(t, `section Main; shared A = 1; shared B = 1; shared C = 1; shared E = 1;`)
	newProgram := parseSessionProgram(t, `section Main; shared A = 1; shared A = 2; shared B = 2; shared E = 1;`)
	oldGraph := semantic.BuildDependencyGraph(oldProgram, semantic.Resolve(oldProgram))
	newGraph := semantic.BuildDependencyGraph(newProgram, semantic.Resolve(newProgram))
	diff := semantic.CompareDependencyGraphs(oldGraph, newGraph)

	cache := NewMemberValueCache().BindEnvironment(nil)
	for name, value := range map[string]Value{
		"A": NumberFromInt64(1),
		"B": NumberFromInt64(1),
		"C": NumberFromInt64(1),
		"D": NumberFromInt64(1),
		"E": NumberFromInt64(1),
	} {
		if err := cache.Store(semantic.MemberIdentity{Section: "Main", Member: name}, value); err != nil {
			t.Fatal(err)
		}
	}
	retained, report := cache.RetainUnchangedWithReport(diff, oldGraph, newGraph)
	if report.PreviousValues != 5 || report.Retained != 1 || report.Invalidated != 1 ||
		report.MissingCurrent != 1 || report.Ambiguous != 1 || report.MissingPrevious != 1 {
		t.Fatalf("retention report = %+v; want 5 total split into retained/invalidated/missing-current/ambiguous/missing-previous", report)
	}
	if value, ok := retained.Lookup(semantic.MemberIdentity{Section: "Main", Member: "E"}); !ok || value.String() != "1" {
		t.Fatalf("unchanged E was not retained: %v, %v", value, ok)
	}
	for _, name := range []string{"A", "B", "C", "D"} {
		if _, ok := retained.Lookup(semantic.MemberIdentity{Section: "Main", Member: name}); ok {
			t.Fatalf("ineligible member %s was retained", name)
		}
	}
	if cacheSize := len(cache.values); cacheSize != 5 {
		t.Fatalf("source cache mutated; size = %d, want 5", cacheSize)
	}
}


func TestIncrementalSessionReturnsCacheRetentionReport(t *testing.T) {
	environment := NewEnvironment(nil)
	oldProgram := parseSessionProgram(t, `section Main; shared A = 10; shared B = 20;`)
	newProgram := parseSessionProgram(t, `section Main; shared A = 10; shared B = 30;`)
	previous, err := NewEvaluationSession(nil, oldProgram, environment, 1)
	if err != nil {
		t.Fatal(err)
	}
	oldValue, err := previous.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := oldValue.FieldWithContext("A", NewEvaluationContext()); err != nil {
		t.Fatal(err)
	}
	next, diff, report, err := NewIncrementalEvaluationSessionWithReport(previous, newProgram, environment, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(diff.Modified) != 1 || diff.Modified[0].Identity.Member != "B" {
		t.Fatalf("modified diff = %#v; want B", diff.Modified)
	}
	if report.PreviousValues != 1 || report.Retained != 1 || report.Invalidated != 0 ||
		!report.EnvironmentMatched || report.EnvironmentRejected != 0 {
		t.Fatalf("cache retention report = %+v; want one retained value and matching environment", report)
	}
	if stats := next.Stats(); stats.ReusedMembers != 1 {
		t.Fatalf("next session reused members = %d; want 1", stats.ReusedMembers)
	}
}


func TestIncrementalSessionReportsEnvironmentCacheRejection(t *testing.T) {
	environment := NewEnvironment(nil)
	if err := environment.Define("Host", NumberFromInt64(1)); err != nil {
		t.Fatal(err)
	}
	program := parseSessionProgram(t, `section Main; shared A = 10;`)
	previous, err := NewEvaluationSession(nil, program, environment, 1)
	if err != nil {
		t.Fatal(err)
	}
	value, err := previous.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := value.FieldWithContext("A", NewEvaluationContext()); err != nil {
		t.Fatal(err)
	}
	if err := environment.Define("Later", NumberFromInt64(2)); err != nil {
		t.Fatal(err)
	}

	next, _, report, err := NewIncrementalEvaluationSessionWithReport(previous, program, environment, 2)
	if err != nil {
		t.Fatal(err)
	}
	if report.PreviousValues != 1 || report.Retained != 0 {
		t.Fatalf("structural retention report = %+v; want zero merged values", report)
	}
	if len(report.CandidateReports) != 1 || report.CandidateReports[0].Retained != 1 ||
		report.CandidateReports[0].Merged != 0 {
		t.Fatalf("candidate retention report = %+v; want one structurally eligible value not merged", report.CandidateReports)
	}
	if report.EnvironmentMatched || report.EnvironmentRejected != 1 {
		t.Fatalf("environment rejection report = %+v; want mismatch and one rejected value", report)
	}
	if got := next.Stats().ReusedMembers; got != 0 {
		t.Fatalf("reused members = %d; want 0 after environment mutation", got)
	}
}

func TestIncrementalSessionReportsMatchingEnvironment(t *testing.T) {
	environment := NewEnvironment(nil)
	program := parseSessionProgram(t, `section Main; shared A = 10;`)
	previous, err := NewEvaluationSession(nil, program, environment, 1)
	if err != nil {
		t.Fatal(err)
	}
	value, err := previous.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := value.FieldWithContext("A", NewEvaluationContext()); err != nil {
		t.Fatal(err)
	}
	next, _, report, err := NewIncrementalEvaluationSessionWithReport(previous, program, environment, 2)
	if err != nil {
		t.Fatal(err)
	}
	if !report.EnvironmentMatched || report.EnvironmentRejected != 0 || report.Retained != 1 {
		t.Fatalf("environment match report = %+v; want matching environment and one retained value", report)
	}
	if got := next.Stats().ReusedMembers; got != 1 {
		t.Fatalf("reused members = %d; want 1", got)
	}
}


func TestIncrementalSessionReusesValueFromOlderCompatibleAncestor(t *testing.T) {
	environment := NewEnvironment(nil)
	v1Program := parseSessionProgram(t, `section Main; shared A = 10;`)
	v1, err := NewEvaluationSession(nil, v1Program, environment, 1)
	if err != nil {
		t.Fatal(err)
	}
	value, err := v1.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := value.FieldWithContext("A", NewEvaluationContext()); err != nil {
		t.Fatal(err)
	}

	// Version 2 changes A, so it cannot inherit v1's value.
	v2Program := parseSessionProgram(t, `section Main; shared A = 20;`)
	v2, _, report2, err := NewIncrementalEvaluationSessionWithReport(v1, v2Program, environment, 2)
	if err != nil {
		t.Fatal(err)
	}
	if report2.Retained != 0 {
		t.Fatalf("v2 retained = %d; want 0", report2.Retained)
	}

	// Reverting to v1's source makes v1's cached value valid again, even though
	// the immediate parent v2 never evaluated A.
	v3Program := parseSessionProgram(t, `section Main; shared A = 10;`)
	v3, _, report3, err := NewIncrementalEvaluationSessionWithReport(v2, v3Program, environment, 3)
	if err != nil {
		t.Fatal(err)
	}
	if report3.SourceRevision != 1 || report3.InheritanceDepth != 1 ||
		report3.CandidatesExamined != 2 || report3.Retained != 1 {
		t.Fatalf("v3 ancestor report = %+v; want v1 at depth 1 and one retained value", report3)
	}
	if got := v3.Stats().ReusedMembers; got != 1 {
		t.Fatalf("v3 reused members = %d; want 1", got)
	}
}

func TestIncrementalSessionCacheHistoryIsBounded(t *testing.T) {
	environment := NewEnvironment(nil)
	program := parseSessionProgram(t, `section Main; shared A = 10;`)
	session, err := NewEvaluationSession(nil, program, environment, 0)
	if err != nil {
		t.Fatal(err)
	}
	for revision := uint64(1); revision <= maxMemberValueCacheHistory+4; revision++ {
		session, _, _, err = NewIncrementalEvaluationSessionWithReport(session, program, environment, revision)
		if err != nil {
			t.Fatal(err)
		}
		value, err := session.Evaluate()
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := value.FieldWithContext("A", NewEvaluationContext()); err != nil {
			t.Fatal(err)
		}
		if got := len(session.cacheHistory); got > maxMemberValueCacheHistory {
			t.Fatalf("history length = %d; maximum %d", got, maxMemberValueCacheHistory)
		}
	}
	if got := len(session.cacheHistory); got != maxMemberValueCacheHistory {
		t.Fatalf("history length = %d; want capped length %d", got, maxMemberValueCacheHistory)
	}
	stats := session.Stats()
	if stats.CacheHistoryVersions != maxMemberValueCacheHistory || stats.CacheHistoryEntries == 0 || stats.CacheHistoryEstimatedBytes == 0 {
		t.Fatalf("history footprint stats = %+v; want bounded versions and nonzero payload", stats)
	}
}

func TestIncrementalSessionConcurrentChildrenDoNotShareMutableCacheState(t *testing.T) {
	environment := NewEnvironment(nil)
	program := parseSessionProgram(t, `section Main; shared A = 10;`)
	parent, err := NewEvaluationSession(nil, program, environment, 1)
	if err != nil {
		t.Fatal(err)
	}
	value, err := parent.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := value.FieldWithContext("A", NewEvaluationContext()); err != nil {
		t.Fatal(err)
	}

	const children = 8
	grandchildProgram := parseSessionProgram(t, `section Main; shared A = 11;`)
	var wait sync.WaitGroup
	errors := make(chan error, children*2)
	for i := 0; i < children; i++ {
		wait.Add(1)
		go func(revision uint64) {
			defer wait.Done()
			child, _, report, err := NewIncrementalEvaluationSessionWithReport(parent, program, environment, revision)
			if err != nil {
				errors <- err
				return
			}
			if report.Retained != 1 || child.Stats().ReusedMembers != 1 {
				errors <- fmt.Errorf("revision %d: report=%+v stats=%+v", revision, report, child.Stats())
			}
			// Mutating a child through a later version must not affect siblings
			// or the common parent cache.
			grandchild, _, _, err := NewIncrementalEvaluationSessionWithReport(child, grandchildProgram, environment, revision+100)
			if err != nil {
				errors <- err
				return
			}
			if grandchild.Stats().ReusedMembers != 0 {
				errors <- fmt.Errorf("revision %d: changed grandchild reused %d members", revision, grandchild.Stats().ReusedMembers)
			}
		}(uint64(i + 2))
	}
	wait.Wait()
	close(errors)
	for err := range errors {
		t.Error(err)
	}
	if got := parent.Stats().ReusedMembers; got != 0 {
		t.Fatalf("parent reused count = %d; want 0 (parent cache is completed, not inherited)", got)
	}
	if _, ok := parent.ExportCompletedMemberValues().Lookup(semantic.MemberIdentity{Section: "Main", Member: "A"}); !ok {
		t.Fatal("parent's exported cache was mutated by child sessions")
	}
}


func TestIncrementalSessionMergesValuesFromMultipleAncestors(t *testing.T) {
	environment := NewEnvironment(nil)
	v1Program := parseSessionProgram(t, `section Main; shared A = 10; shared B = 1;`)
	v1, err := NewEvaluationSession(nil, v1Program, environment, 1)
	if err != nil { t.Fatal(err) }
	value, err := v1.Evaluate()
	if err != nil { t.Fatal(err) }
	if _, _, err := value.FieldWithContext("A", NewEvaluationContext()); err != nil { t.Fatal(err) }

	v2Program := parseSessionProgram(t, `section Main; shared A = 20; shared B = 2;`)
	v2, _, _, err := NewIncrementalEvaluationSessionWithReport(v1, v2Program, environment, 2)
	if err != nil { t.Fatal(err) }
	value, err = v2.Evaluate()
	if err != nil { t.Fatal(err) }
	if _, _, err := value.FieldWithContext("B", NewEvaluationContext()); err != nil { t.Fatal(err) }

	v3Program := parseSessionProgram(t, `section Main; shared A = 10; shared B = 2;`)
	v3, _, report, err := NewIncrementalEvaluationSessionWithReport(v2, v3Program, environment, 3)
	if err != nil { t.Fatal(err) }
	if report.Retained != 2 || report.CandidatesExamined != 2 {
		t.Fatalf("merged retention report = %+v; want two values merged from two candidates", report)
	}
	if report.SourceRevision != 2 || report.InheritanceDepth != 0 {
		t.Fatalf("primary cache source = revision %d depth %d; want nearest contributing revision 2 depth 0", report.SourceRevision, report.InheritanceDepth)
	}
	if got := v3.Stats().ReusedMembers; got != 2 {
		t.Fatalf("v3 reused members = %d; want 2", got)
	}
}

func TestMemberValueCacheStatsEstimateScalarPayload(t *testing.T) {
	cache := NewMemberValueCache()
	cache.Store(semantic.MemberIdentity{Section: "S", Member: "Flag"}, LogicalValue(true))
	cache.Store(semantic.MemberIdentity{Section: "S", Member: "Label"}, TextValue("hello"))
	stats := cache.Stats()
	if stats.Entries != 2 || stats.EstimatedBytes == 0 {
		t.Fatalf("cache stats = %+v; want two entries and nonzero estimated payload", stats)
	}
}


func TestEvaluationSessionStatsUsesCachedDependencyComponentCount(t *testing.T) {
	program := parseSessionProgram(t, `section Components;
shared First = 1;
shared Second = First + 1;
shared Third = 3;
`)
	session, err := NewEvaluationSession(nil, program, NewEnvironment(nil), 1)
	if err != nil {
		t.Fatal(err)
	}
	want := len(session.dependencyGraph.DependencyOrder())
	if session.dependencyComponents != want {
		t.Fatalf("cached dependency components = %d, want %d", session.dependencyComponents, want)
	}
	for i := 0; i < 5; i++ {
		if got := session.Stats().DependencyComponents; got != want {
			t.Fatalf("Stats().DependencyComponents = %d, want %d", got, want)
		}
	}
}


func TestIncrementalSessionEditRevertRespectsAncestorHistoryEviction(t *testing.T) {
	t.Run("reuses compatible value before eviction", func(t *testing.T) {
		environment := NewEnvironment(nil)
		options := EvaluationSessionOptions{MaxCacheHistoryVersions: 3}
		original := parseSessionProgram(t, `section Main; shared A = 10;`)
		session, err := NewEvaluationSession(nil, original, environment, 1)
		if err != nil {
			t.Fatal(err)
		}
		value, err := session.Evaluate()
		if err != nil {
			t.Fatal(err)
		}
		if _, found, err := value.FieldWithContext("A", NewEvaluationContext()); err != nil || !found {
			t.Fatalf("force original A: found=%v err=%v", found, err)
		}

		for _, edit := range []struct { revision uint64; literal string }{{2, "20"}, {3, "30"}} {
			revision, literal := edit.revision, edit.literal
			edited := parseSessionProgram(t, fmt.Sprintf(`section Main; shared A = %s;`, literal))
			session, _, _, err = NewIncrementalEvaluationSessionWithOptions(session, edited, environment, revision, options)
			if err != nil {
				t.Fatalf("create revision %d: %v", revision, err)
			}
		}

		reverted := parseSessionProgram(t, `section Main; shared A = 10;`)
		restored, _, report, err := NewIncrementalEvaluationSessionWithOptions(session, reverted, environment, 4, options)
		if err != nil {
			t.Fatal(err)
		}
		if report.SourceRevision != 1 || report.InheritanceDepth != 2 || report.Retained != 1 {
			t.Fatalf("revert inheritance report = %+v; want revision 1 at depth 2 with one retained value", report)
		}
		if got := restored.Stats().ReusedMembers; got != 1 {
			t.Fatalf("restored reused members = %d; want 1", got)
		}
		if got := len(restored.CacheHistory()); got > options.MaxCacheHistoryVersions {
			t.Fatalf("restored history length = %d; limit %d", got, options.MaxCacheHistoryVersions)
		}
	})

	t.Run("does not reuse value after eviction", func(t *testing.T) {
		environment := NewEnvironment(nil)
		options := EvaluationSessionOptions{MaxCacheHistoryVersions: 2}
		original := parseSessionProgram(t, `section Main; shared A = 10;`)
		session, err := NewEvaluationSession(nil, original, environment, 1)
		if err != nil {
			t.Fatal(err)
		}
		value, err := session.Evaluate()
		if err != nil {
			t.Fatal(err)
		}
		if _, found, err := value.FieldWithContext("A", NewEvaluationContext()); err != nil || !found {
			t.Fatalf("force original A: found=%v err=%v", found, err)
		}

		for _, edit := range []struct { revision uint64; literal string }{{2, "20"}, {3, "30"}, {4, "40"}} {
			revision, literal := edit.revision, edit.literal
			edited := parseSessionProgram(t, fmt.Sprintf(`section Main; shared A = %s;`, literal))
			session, _, _, err = NewIncrementalEvaluationSessionWithOptions(session, edited, environment, revision, options)
			if err != nil {
				t.Fatalf("create revision %d: %v", revision, err)
			}
			if got := len(session.CacheHistory()); got > options.MaxCacheHistoryVersions {
				t.Fatalf("revision %d history length = %d; limit %d", revision, got, options.MaxCacheHistoryVersions)
			}
		}

		reverted := parseSessionProgram(t, `section Main; shared A = 10;`)
		restored, _, report, err := NewIncrementalEvaluationSessionWithOptions(session, reverted, environment, 5, options)
		if err != nil {
			t.Fatal(err)
		}
		if report.Retained != 0 || restored.Stats().ReusedMembers != 0 {
			t.Fatalf("revert after eviction unexpectedly reused a value: report=%+v stats=%+v",
				report, restored.Stats())
		}
		if got := len(restored.CacheHistory()); got != options.MaxCacheHistoryVersions {
			t.Fatalf("restored history length = %d; want limit %d", got, options.MaxCacheHistoryVersions)
		}
	})
}
