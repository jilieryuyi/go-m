package runtime

import (
	"errors"
	"sync"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/parser"
)

func compileSource(t *testing.T, source string) (*ExecutionPlan, *ast.Program) {
	t.Helper()
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("Parse(%q) diagnostics: %v", source, diagnostics)
	}
	plan, err := NewEvaluator().CompileExpression(program.Expression)
	if err != nil {
		t.Fatalf("CompileExpression(%q): %v", source, err)
	}
	return plan, program
}

func TestExecutionPlanSnapshotsSourceAST(t *testing.T) {
	plan, program := compileSource(t, "40 + 2")
	binary := program.Expression.(*ast.BinaryExpr)
	binary.Left.(*ast.Literal).Value = "100"
	binary.Right.(*ast.Literal).Value = "200"

	got, err := plan.Evaluate(NewEnvironment(nil))
	if err != nil || got.String() != "42" {
		t.Fatalf("plan result after source AST mutation = %v, %v; want 42", got, err)
	}
}

func TestExecutionPlanCanBeReusedAcrossEnvironments(t *testing.T) {
	plan, _ := compileSource(t, "input + 1")
	for _, test := range []struct {
		input int64
		want  string
	}{{41, "42"}, {9, "10"}, {-1, "0"}} {
		environment := NewEnvironment(nil)
		if err := environment.Define("input", NumberFromInt64(test.input)); err != nil {
			t.Fatal(err)
		}
		got, err := plan.Evaluate(environment)
		if err != nil || got.String() != test.want {
			t.Fatalf("plan with input %d = %v, %v; want %s", test.input, got, err, test.want)
		}
	}
}

func TestExecutionPlanPreservesLazyLetEvaluation(t *testing.T) {
	plan, _ := compileSource(t, "let unused = missing in 42")
	got, err := plan.Evaluate(NewEnvironment(nil))
	if err != nil || got.String() != "42" {
		t.Fatalf("lazy plan result = %v, %v; want 42", got, err)
	}
}

func TestExecutionPlanPreservesLazyListElements(t *testing.T) {
	plan, _ := compileSource(t, "{42, missing}")
	got, err := plan.Evaluate(NewEnvironment(nil))
	if err != nil {
		t.Fatalf("evaluating list plan eagerly forced an item: %v", err)
	}
	first, err := got.ListItem(nil, 0)
	if err != nil || first.String() != "42" {
		t.Fatalf("first list item = %v, %v; want 42", first, err)
	}
	if _, err := got.ListItem(nil, 1); err == nil {
		t.Fatal("expected forcing the second list item to fail")
	}
}

func TestExecutionPlanRejectsNilAndTypedNilExpressions(t *testing.T) {
	evaluator := NewEvaluator()
	if _, err := evaluator.CompileExpression(nil); err == nil {
		t.Fatal("CompileExpression(nil) unexpectedly succeeded")
	}
	var expression ast.Expr = (*ast.BinaryExpr)(nil)
	if _, err := evaluator.CompileExpression(expression); err == nil {
		t.Fatal("CompileExpression(typed nil) unexpectedly succeeded")
	}
	var nilEvaluator *Evaluator
	if _, err := nilEvaluator.CompileExpression(&ast.Literal{}); err == nil {
		t.Fatal("nil evaluator unexpectedly compiled an expression")
	}
}

func TestExecutionPlanRejectsNilReceiver(t *testing.T) {
	var plan *ExecutionPlan
	if _, err := plan.Evaluate(NewEnvironment(nil)); err == nil {
		t.Fatal("nil plan unexpectedly evaluated")
	}
}

func TestExecutionPlanConcurrentReuseWithIndependentEnvironments(t *testing.T) {
	plan, _ := compileSource(t, "input * 2")
	const workers = 16
	var wait sync.WaitGroup
	errors := make(chan string, workers)
	for i := 0; i < workers; i++ {
		wait.Add(1)
		go func(input int64) {
			defer wait.Done()
			environment := NewEnvironment(nil)
			if err := environment.Define("input", NumberFromInt64(input)); err != nil {
				errors <- err.Error()
				return
			}
			got, err := plan.Evaluate(environment)
			if err != nil {
				errors <- err.Error()
				return
			}
			want := NumberFromInt64(input * 2).String()
			if got.String() != want {
				errors <- got.String() + " != " + want
			}
		}(int64(i + 1))
	}
	wait.Wait()
	close(errors)
	for err := range errors {
		t.Error(err)
	}
}

// BenchmarkExecutionPlanReuse compares compile-once execution with cloning
// the AST into a fresh plan on every iteration. It intentionally excludes
// parsing so the measured difference is plan snapshot amortization.
func BenchmarkExecutionPlanReuse(b *testing.B) {
	program, diagnostics := parser.Parse("let increment = (x) => x + 1 in increment(41)")
	if len(diagnostics) != 0 {
		b.Fatal(diagnostics)
	}
	evaluator := NewEvaluator()
	environment := NewEnvironment(nil)
	b.ReportAllocs()
	b.Run("compile-once", func(b *testing.B) {
		plan, err := evaluator.CompileExpression(program.Expression)
		if err != nil { b.Fatal(err) }
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if _, err := plan.Evaluate(environment); err != nil { b.Fatal(err) }
		}
	})
	b.Run("compile-every-iteration", func(b *testing.B) {
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			plan, err := evaluator.CompileExpression(program.Expression)
			if err != nil { b.Fatal(err) }
			if _, err := plan.Evaluate(environment); err != nil { b.Fatal(err) }
		}
	})
}

func TestExecutionPlanMatchesInterpreterForCompiledExpressions(t *testing.T) {
	sources := []string{
		"1 + 2 * 3",
		"not false",
		"-(-7)",
		"if true then 10 else missing",
		"false and missing",
		"true or missing",
		"1 < 2",
		"1 = 1",
		"\"left\" & \"right\"",
		"null ?? 9",
		"(3 + 4) * 2",
	}
	for _, source := range sources {
		t.Run(source, func(t *testing.T) {
			_, program := compileSource(t, source)
			evaluator := NewEvaluator()
			environment := NewEnvironment(nil)
			want, err := evaluator.Evaluate(program.Expression, environment)
			if err != nil { t.Fatalf("interpreter: %v", err) }
			plan, err := evaluator.CompileExpression(program.Expression)
			if err != nil { t.Fatalf("compile: %v", err) }
			got, err := plan.Evaluate(NewEnvironment(nil))
			if err != nil { t.Fatalf("plan: %v", err) }
			if got.String() != want.String() || got.Kind() != want.Kind() {
				t.Fatalf("plan = %v (%v), interpreter = %v (%v)", got, got.Kind(), want, want.Kind())
			}
		})
	}
}

func TestExecutionPlanFallsBackForLazyAndClosureForms(t *testing.T) {
	for _, source := range []string{
		"let unused = missing in 42",
		"let f = (x) => x + 1 in f(41)",
		"{42, missing}",
	} {
		t.Run(source, func(t *testing.T) {
			plan, _ := compileSource(t, source)
			got, err := plan.Evaluate(NewEnvironment(nil))
			if err != nil { t.Fatalf("plan evaluation: %v", err) }
			if source == "{42, missing}" {
				first, err := got.ListItem(nil, 0)
				if err != nil || first.String() != "42" { t.Fatalf("first item = %v, %v", first, err) }
				if _, err := got.ListItem(nil, 1); err == nil { t.Fatal("second item should fail when forced") }
			} else if source == "let unused = missing in 42" && got.String() != "42" {
				t.Fatalf("got %v, want 42", got)
			} else if source == "let f = (x) => x + 1 in f(41)" && got.String() != "42" {
				t.Fatalf("got %v, want 42", got)
			}
		})
	}
}

func TestExecutionPlanRejectsNestedTypedNilExpression(t *testing.T) {
	expression := &ast.BinaryExpr{
		Left:  (*ast.Literal)(nil),
		Right: &ast.Literal{},
	}
	plan, err := NewEvaluator().CompileExpression(expression)
	if err != nil {
		t.Fatalf("CompileExpression should safely snapshot malformed nested node: %v", err)
	}
	if _, err := plan.Evaluate(NewEnvironment(nil)); err == nil {
		t.Fatal("evaluating a plan with a nested typed-nil node should fail")
	}
}

func TestExecutionPlanCompilesLetWithForwardReferences(t *testing.T) {
	plan, _ := compileSource(t, "let first = second, second = 40 + 2 in first")
	got, err := plan.Evaluate(NewEnvironment(nil))
	if err != nil || got.String() != "42" {
		t.Fatalf("compiled let = %v, %v; want 42", got, err)
	}
}

func TestExecutionPlanCompiledLetPreservesUnusedLazyBinding(t *testing.T) {
	plan, _ := compileSource(t, "let unused = missing, answer = 42 in answer")
	got, err := plan.Evaluate(NewEnvironment(nil))
	if err != nil || got.String() != "42" {
		t.Fatalf("compiled let forced an unused binding: %v, %v", got, err)
	}
}

func TestExecutionPlanCompiledLetDetectsCyclicBinding(t *testing.T) {
	plan, _ := compileSource(t, "let first = second, second = first in first")
	_, err := plan.Evaluate(NewEnvironment(nil))
	if !errors.Is(err, ErrCyclicThunk) {
		t.Fatalf("compiled recursive binding error = %v; want ErrCyclicThunk", err)
	}
}

func TestExecutionPlanCompiledLetMatchesInterpreter(t *testing.T) {
	sources := []string{
		"let x = 1, y = 2 in x + y",
		"let x = y, y = 42 in x",
		"let unused = missing in 7",
		"let f = (x) => x + 1 in f(41)",
	}
	for _, source := range sources {
		t.Run(source, func(t *testing.T) {
			_, program := compileSource(t, source)
			evaluator := NewEvaluator()
			want, wantErr := evaluator.Evaluate(program.Expression, NewEnvironment(nil))
			plan, err := evaluator.CompileExpression(program.Expression)
			if err != nil { t.Fatal(err) }
			got, gotErr := plan.Evaluate(NewEnvironment(nil))
			if (wantErr == nil) != (gotErr == nil) {
				t.Fatalf("error mismatch: interpreter=%v plan=%v", wantErr, gotErr)
			}
			if wantErr == nil && (want.Kind() != got.Kind() || want.String() != got.String()) {
				t.Fatalf("plan=%v (%v), interpreter=%v (%v)", got, got.Kind(), want, want.Kind())
			}
			if wantErr != nil && errors.Is(wantErr, ErrCyclicThunk) != errors.Is(gotErr, ErrCyclicThunk) {
				t.Fatalf("cycle error mismatch: interpreter=%v plan=%v", wantErr, gotErr)
			}
		})
	}
}

func TestExecutionPlanCompilesFunctionBodies(t *testing.T) {
	plan, _ := compileSource(t, "let increment = (x) => x + 1 in increment(41)")
	got, err := plan.Evaluate(NewEnvironment(nil))
	if err != nil || got.String() != "42" {
		t.Fatalf("compiled function result = %v, %v; want 42", got, err)
	}
}

func TestExecutionPlanCompiledFunctionPreservesLazyArguments(t *testing.T) {
	plan, _ := compileSource(t, "let ignore = (x) => 42 in ignore(missing)")
	got, err := plan.Evaluate(NewEnvironment(nil))
	if err != nil || got.String() != "42" {
		t.Fatalf("compiled function forced an unused argument: %v, %v", got, err)
	}
}

func TestExecutionPlanCompiledFunctionSupportsRecursiveClosure(t *testing.T) {
	plan, _ := compileSource(t, "let factorial = (n) => if n = 0 then 1 else n * factorial(n - 1) in factorial(5)")
	got, err := plan.Evaluate(NewEnvironment(nil))
	if err != nil || got.String() != "120" {
		t.Fatalf("compiled recursive function = %v, %v; want 120", got, err)
	}
}

func TestExecutionPlanCompiledFunctionMatchesInterpreter(t *testing.T) {
	sources := []string{
		"let f = (x) => x + 1 in f(41)",
		"let f = (x) => 42 in f(missing)",
		"let f = (x) => let y = x + 1 in y * 2 in f(20)",
		"let f = (x) => if x > 0 then x else -x in f(-7)",
		"let f = (x) => x + 1 in f(1)",
	}
	for _, source := range sources {
		t.Run(source, func(t *testing.T) {
			_, program := compileSource(t, source)
			evaluator := NewEvaluator()
			want, wantErr := evaluator.Evaluate(program.Expression, NewEnvironment(nil))
			plan, err := evaluator.CompileExpression(program.Expression)
			if err != nil { t.Fatal(err) }
			got, gotErr := plan.Evaluate(NewEnvironment(nil))
			if (wantErr == nil) != (gotErr == nil) {
				t.Fatalf("error mismatch: interpreter=%v plan=%v", wantErr, gotErr)
			}
			if wantErr == nil && (want.Kind() != got.Kind() || want.String() != got.String()) {
				t.Fatalf("plan=%v (%v), interpreter=%v (%v)", got, got.Kind(), want, want.Kind())
			}
		})
	}
}

func TestExecutionPlanCompilesEachAndTryExpressions(t *testing.T) {
	sources := []string{
		"let increment = each _ + 1 in increment(41)",
		"try 42",
		"try error \"boom\"",
		"try error \"boom\" otherwise 42",
		"try error \"boom\" catch (e) => 42",
		"try 42 otherwise missing",
	}
	for _, source := range sources {
		t.Run(source, func(t *testing.T) {
			_, program := compileSource(t, source)
			evaluator := NewEvaluator()
			want, wantErr := evaluator.Evaluate(program.Expression, NewEnvironment(nil))
			plan, err := evaluator.CompileExpression(program.Expression)
			if err != nil {
				t.Fatalf("compile: %v", err)
			}
			got, gotErr := plan.Evaluate(NewEnvironment(nil))
			if (wantErr == nil) != (gotErr == nil) {
				t.Fatalf("error mismatch: interpreter=%v plan=%v", wantErr, gotErr)
			}
			if wantErr == nil && (want.Kind() != got.Kind() || want.String() != got.String()) {
				t.Fatalf("plan=%v (%v), interpreter=%v (%v)", got, got.Kind(), want, want.Kind())
			}
			if wantErr != nil && (errors.Is(wantErr, ErrCyclicThunk) != errors.Is(gotErr, ErrCyclicThunk)) {
				t.Fatalf("error classification mismatch: interpreter=%v plan=%v", wantErr, gotErr)
			}
		})
	}
}

func TestExecutionPlanCompiledEachPreservesClosureCapture(t *testing.T) {
	plan, _ := compileSource(t, "let offset = 10, addOffset = each _ + offset in addOffset(32)")
	got, err := plan.Evaluate(NewEnvironment(nil))
	if err != nil || got.String() != "42" {
		t.Fatalf("compiled each closure = %v, %v; want 42", got, err)
	}
}

func TestExecutionPlanCompiledTryCatchReceivesErrorRecord(t *testing.T) {
	plan, _ := compileSource(t, "try error \"boom\" catch (e) => if e[Reason] = \"boom\" then 42 else 0")
	got, err := plan.Evaluate(NewEnvironment(nil))
	if err != nil || got.String() != "42" {
		t.Fatalf("compiled try/catch = %v, %v; want 42", got, err)
	}
}

func TestExecutionPlanCompilesClosureInvocationWithSharedBinding(t *testing.T) {
	sources := []string{
		"let addOne = (x) => x + 1 in addOne(41)",
		"let combine = (left, right) => left in combine(right = 9, left = 4)",
		`let choose = (first, second) => first in choose(second = error "unused", first = 7)`,
		`let identity = (optional value as number) => value in identity()`,
		"let factorial = (n) => if n = 0 then 1 else n * factorial(n - 1) in factorial(6)",
	}
	for _, source := range sources {
		t.Run(source, func(t *testing.T) {
			_, program := compileSource(t, source)
			evaluator := NewEvaluator()
			want, wantErr := evaluator.Evaluate(program.Expression, NewEnvironment(nil))
			plan, err := evaluator.CompileExpression(program.Expression)
			if err != nil {
				t.Fatalf("compile: %v", err)
			}
			got, gotErr := plan.Evaluate(NewEnvironment(nil))
			if (wantErr == nil) != (gotErr == nil) {
				t.Fatalf("error mismatch: interpreter=%v plan=%v", wantErr, gotErr)
			}
			if wantErr == nil && (want.Kind() != got.Kind() || want.String() != got.String()) {
				t.Fatalf("plan=%v (%v), interpreter=%v (%v)", got, got.Kind(), want, want.Kind())
			}
		})
	}
}

func TestExecutionPlanCompiledInvocationDoesNotForceUnusedNamedArgument(t *testing.T) {
	plan, _ := compileSource(t, `let choose = (first, second) => first in choose(second = error "unused", first = 7)`)
	got, err := plan.Evaluate(NewEnvironment(nil))
	if err != nil || got.String() != "7" {
		t.Fatalf("compiled invocation forced unused named argument: %v, %v", got, err)
	}
}

func TestExecutionPlanCompiledInvocationRejectsInvalidNamedArgumentsLikeInterpreter(t *testing.T) {
	for _, tc := range []struct {
		source        string
		parseRejected bool
	}{
		{source: "let f = (x) => x in f(unknown = 1)"},
		{source: "let f = (x) => x in f(x = 1, x = 2)", parseRejected: true},
		{source: "let f = (x) => x in f()"},
	} {
		t.Run(tc.source, func(t *testing.T) {
			program, diagnostics := parser.Parse(tc.source)
			if tc.parseRejected {
				if len(diagnostics) == 0 {
					t.Fatalf("expected duplicate named argument to be rejected during parsing")
				}
				return
			}
			if len(diagnostics) != 0 {
				t.Fatalf("parse %q: %v", tc.source, diagnostics)
			}
			evaluator := NewEvaluator()
			_, wantErr := evaluator.Evaluate(program.Expression, NewEnvironment(nil))
			plan, err := evaluator.CompileExpression(program.Expression)
			if err != nil { t.Fatal(err) }
			_, gotErr := plan.Evaluate(NewEnvironment(nil))
			if wantErr == nil || gotErr == nil {
				t.Fatalf("expected both paths to reject call: interpreter=%v plan=%v", wantErr, gotErr)
			}
		})
	}
}

func TestExecutionPlanCompilesFieldAndItemAccess(t *testing.T) {
	sources := []string{
		"let record = [answer = 42] in record[answer]",
		"{10, 20, 30}{1}",
		"let record = [nested = [answer = 42]] in record[nested][answer]",
	}
	for _, source := range sources {
		t.Run(source, func(t *testing.T) {
			_, program := compileSource(t, source)
			evaluator := NewEvaluator()
			want, wantErr := evaluator.Evaluate(program.Expression, NewEnvironment(nil))
			plan, err := evaluator.CompileExpression(program.Expression)
			if err != nil { t.Fatalf("compile: %v", err) }
			got, gotErr := plan.Evaluate(NewEnvironment(nil))
			if (wantErr == nil) != (gotErr == nil) {
				t.Fatalf("error mismatch: interpreter=%v plan=%v", wantErr, gotErr)
			}
			if wantErr == nil && (want.Kind() != got.Kind() || want.String() != got.String()) {
				t.Fatalf("plan=%v (%v), interpreter=%v (%v)", got, got.Kind(), want, want.Kind())
			}
		})
	}
}

func TestExecutionPlanCompiledFieldAndItemAccessPreserveOptionalAndLazySemantics(t *testing.T) {
	sources := []string{
		"let record = [present = 42] in record[present]",
		"let values = {42, missing} in values{0}",
		"let values = {missing, 42} in values{1}",
	}
	for _, source := range sources {
		t.Run(source, func(t *testing.T) {
			_, program := compileSource(t, source)
			evaluator := NewEvaluator()
			want, wantErr := evaluator.Evaluate(program.Expression, NewEnvironment(nil))
			plan, err := evaluator.CompileExpression(program.Expression)
			if err != nil { t.Fatal(err) }
			got, gotErr := plan.Evaluate(NewEnvironment(nil))
			if (wantErr == nil) != (gotErr == nil) {
				t.Fatalf("error mismatch: interpreter=%v plan=%v", wantErr, gotErr)
			}
			if wantErr == nil && (want.Kind() != got.Kind() || want.String() != got.String()) {
				t.Fatalf("plan=%v, interpreter=%v", got, want)
			}
		})
	}
}

func TestExecutionPlanCompilesProjectionAndPreservesLazyFields(t *testing.T) {
	sources := []string{
		"let r = [unused = missing, keep = 5, other = alsoMissing] in r[[keep]][keep]",
		"([a = 1])[[a], [missing]]?[missing]",
		"let r = [a = 1, b = 2] in r[[b, a]][a]",
	}
	for _, source := range sources {
		t.Run(source, func(t *testing.T) {
			_, program := compileSource(t, source)
			evaluator := NewEvaluator()
			want, wantErr := evaluator.Evaluate(program.Expression, NewEnvironment(nil))
			plan, err := evaluator.CompileExpression(program.Expression)
			if err != nil { t.Fatalf("compile: %v", err) }
			got, gotErr := plan.Evaluate(NewEnvironment(nil))
			if (wantErr == nil) != (gotErr == nil) {
				t.Fatalf("error mismatch: interpreter=%v plan=%v", wantErr, gotErr)
			}
			if wantErr == nil && (want.Kind() != got.Kind() || want.String() != got.String()) {
				t.Fatalf("plan=%v (%v), interpreter=%v (%v)", got, got.Kind(), want, want.Kind())
			}
		})
	}
}

func TestExecutionPlanCompilesSectionAccessAndTypeValues(t *testing.T) {
	t.Run("section access", func(t *testing.T) {
		plan, _ := compileSource(t, "Section1!Member")
		environment := NewEnvironment(nil)
		section, err := RecordValue(RecordField{Name: "Member", Value: NumberFromInt64(42)})
		if err != nil { t.Fatal(err) }
		if err := environment.Define("Section1", section); err != nil { t.Fatal(err) }
		got, err := plan.Evaluate(environment)
		if err != nil || got.String() != "42" { t.Fatalf("section member = %v, %v", got, err) }
	})
	t.Run("type value", func(t *testing.T) {
		plan, _ := compileSource(t, "type number")
		got, err := plan.Evaluate(NewEnvironment(nil))
		if err != nil || got.Kind() != KindType { t.Fatalf("type value = %v, %v", got, err) }
	})
}

func TestExecutionPlanCompilesLazyListAndRecordConstructors(t *testing.T) {
	sources := []string{
		"let xs = {missing, 7, alsoMissing} in xs{1}",
		"let r = [unused = missing, answer = 42] in r[answer]",
		"let r = [nested = [answer = 42]] in r[nested][answer]",
		"{10..12}{1}",
		"{1..1}{0}",
	}
	for _, source := range sources {
		t.Run(source, func(t *testing.T) {
			_, program := compileSource(t, source)
			evaluator := NewEvaluator()
			want, wantErr := evaluator.Evaluate(program.Expression, NewEnvironment(nil))
			plan, err := evaluator.CompileExpression(program.Expression)
			if err != nil { t.Fatalf("compile: %v", err) }
			got, gotErr := plan.Evaluate(NewEnvironment(nil))
			if (wantErr == nil) != (gotErr == nil) {
				t.Fatalf("error mismatch: interpreter=%v plan=%v", wantErr, gotErr)
			}
			if wantErr == nil && (want.Kind() != got.Kind() || want.String() != got.String()) {
				t.Fatalf("plan=%v (%v), interpreter=%v (%v)", got, got.Kind(), want, want.Kind())
			}
		})
	}
}

func TestExecutionPlanLazyConstructorsDoNotForceUnselectedValues(t *testing.T) {
	for _, source := range []string{
		"let xs = {error \"unused\", 9} in xs{1}",
		"let r = [unused = error \"unused\", keep = 9] in r[keep]",
	} {
		t.Run(source, func(t *testing.T) {
			plan, _ := compileSource(t, source)
			got, err := plan.Evaluate(NewEnvironment(nil))
			if err != nil || got.String() != "9" {
				t.Fatalf("lazy compiled constructor = %v, %v", got, err)
			}
		})
	}
}

func TestExecutionPlanCompiledConstructorsRejectDuplicateFields(t *testing.T) {
	source := "[a = 1, a = 2]"
	if _, diagnostics := parser.Parse(source); len(diagnostics) == 0 {
		t.Fatalf("expected duplicate record fields to be rejected during parsing")
	}
}

func TestExecutionPlanCompilesMetadataExpressions(t *testing.T) {
	for _, source := range []string{
		"42 meta [Source = \"unit\", Rank = 3]",
		"let x = 10 meta [Tag = \"kept\"] in x",
	} {
		t.Run(source, func(t *testing.T) {
			_, program := compileSource(t, source)
			evaluator := NewEvaluator()
			want, wantErr := evaluator.Evaluate(program.Expression, NewEnvironment(nil))
			plan, err := evaluator.CompileExpression(program.Expression)
			if err != nil { t.Fatalf("compile: %v", err) }
			got, gotErr := plan.Evaluate(NewEnvironment(nil))
			if (wantErr == nil) != (gotErr == nil) {
				t.Fatalf("error mismatch: interpreter=%v plan=%v", wantErr, gotErr)
			}
			if wantErr == nil {
				if want.Kind() != got.Kind() || want.String() != got.String() {
					t.Fatalf("plan=%v (%v), interpreter=%v (%v)", got, got.Kind(), want, want.Kind())
				}
				wantMetadata, wantHas := want.Metadata()
				gotMetadata, gotHas := got.Metadata()
				if wantHas != gotHas { t.Fatalf("metadata presence mismatch: interpreter=%v plan=%v", wantHas, gotHas) }
				if wantHas && wantMetadata.String() != gotMetadata.String() {
					t.Fatalf("metadata mismatch: interpreter=%v plan=%v", wantMetadata, gotMetadata)
				}
			}
		})
	}
}

func TestExecutionPlanPreservesMetadataAndDeclaredTypeTogether(t *testing.T) {
	source := `Value.ReplaceMetadata(Value.ReplaceType(42, type number), [Origin = "compiled"])`
	_, program := compileSource(t, source)
	evaluator := NewEvaluator()
	interpretedEnvironment := NewEnvironment(nil)
	if err := InstallStandardLibrary(interpretedEnvironment); err != nil {
		t.Fatal(err)
	}
	interpreted, err := evaluator.Evaluate(program.Expression, interpretedEnvironment)
	if err != nil { t.Fatalf("interpret: %v", err) }
	plan, err := evaluator.CompileExpression(program.Expression)
	if err != nil { t.Fatalf("compile: %v", err) }
	compiledEnvironment := NewEnvironment(nil)
	if err := InstallStandardLibrary(compiledEnvironment); err != nil {
		t.Fatal(err)
	}
	compiled, err := plan.Evaluate(compiledEnvironment)
	if err != nil { t.Fatalf("compiled evaluate: %v", err) }
	for label, value := range map[string]Value{"interpreter": interpreted, "compiled": compiled} {
		metadata, found := value.Metadata()
		if !found {
			t.Errorf("%s metadata missing", label)
			continue
		}
		origin, originFound, err := metadata.FieldWithContext("Origin", NewEvaluationContext())
		if err != nil || !originFound || origin.String() != `"compiled"` {
			t.Errorf("%s metadata Origin = %v found=%v err=%v", label, origin, originFound, err)
		}
		declared, found := value.DeclaredType()
		if !found || declared.String() != "number" { t.Errorf("%s declared type=%v found=%v", label, declared, found) }
	}
}
