package runtime

import (
	"context"
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

// P8-191 exercises the M NestedJoin -> ExpandTableColumn path while a lazy
// nested payload fails transiently. Expansion must retain the nested row and
// retry the field without rebuilding or replaying the join.
func TestMSourceNestedJoinExpandRetriesTransientNestedPayload(t *testing.T) {
	leftRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)})
	left, err := NewTable([]TableColumn{{Name: "id", TypeName: "number"}}, []Value{leftRow})
	if err != nil {
		t.Fatalf("NewTable left: %v", err)
	}

	host, cancel := context.WithCancel(context.Background())
	payloadCalls := 0
	rightRow := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(7), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			payloadCalls++
			if payloadCalls == 1 {
				cancel()
				return Value{}, context.Canceled
			}
			return TextValue("retained"), nil
		})},
	})
	right, err := NewTable([]TableColumn{
		{Name: "key", TypeName: "number"},
		{Name: "payload", TypeName: "text"},
	}, []Value{rightRow})
	if err != nil {
		t.Fatalf("NewTable right: %v", err)
	}

	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatalf("InstallStandardLibrary: %v", err)
	}
	if err := environment.Define("left", TableValue(left)); err != nil {
		t.Fatal(err)
	}
	if err := environment.Define("right", TableValue(right)); err != nil {
		t.Fatal(err)
	}
	program, diagnostics := parser.Parse(`Table.ExpandTableColumn(
		Table.NestedJoin(left, {"id"}, right, {"key"}, "matches", JoinKind.LeftOuter),
		"matches",
		{"payload"}
	)`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse M source: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, environment)
	if err != nil {
		t.Fatalf("evaluate M source: %v", err)
	}
	expanded, ok := value.Table()
	if !ok {
		t.Fatalf("M expression returned %v, want table", value.Kind())
	}
	iterator, err := expanded.Iterate()
	if err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	defer iterator.Close()

	if _, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(host)); ok ||
		!errors.Is(nextErr, context.Canceled) {
		t.Fatalf("first Next: ok=%t err=%v, want transient cancellation", ok, nextErr)
	}
	if payloadCalls != 1 {
		t.Fatalf("payload evaluations after cancellation=%d, want 1", payloadCalls)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("healthy retry: ok=%t err=%v, want retained expanded row", ok, err)
	}
	payload, found, err := row.FieldWithContext("payload", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("payload found=%t err=%v", found, err)
	}
	if got, _ := payload.Text(); got != "retained" {
		t.Fatalf("payload=%q, want retained", got)
	}
	if payloadCalls != 2 {
		t.Fatalf("payload evaluations after retry=%d, want 2", payloadCalls)
	}

	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF: ok=%t err=%v, want clean exhaustion", ok, err)
	}
	if payloadCalls != 2 {
		t.Fatalf("payload replayed after successful expansion: calls=%d, want 2", payloadCalls)
	}
}


// P10-1867 exercises two independent cancellation boundaries in one
// NestedJoin -> ExpandTableColumn iterator. The first row must be delivered
// exactly once before the second row is allowed to suspend and resume.
func TestMSourceNestedJoinExpandResumesAcrossRepeatedContextCancellations(t *testing.T) {
	leftRows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	}
	left, err := NewTable([]TableColumn{{Name: "id", TypeName: "number"}}, leftRows)
	if err != nil { t.Fatalf("NewTable left: %v", err) }

	host1, cancel1 := context.WithCancel(context.Background())
	host2, cancel2 := context.WithCancel(context.Background())
	defer cancel1()
	defer cancel2()
	payloadCalls := []int{0, 0}
	rightRows := make([]Value, 0, 2)
	for i, key := range []int64{1, 2} {
		index := i
		rightRows = append(rightRows, lazyRecordValue([]LazyRecordField{
			{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				return NumberFromInt64(key), nil
			})},
			{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				payloadCalls[index]++
				if payloadCalls[index] == 1 {
					if index == 0 { cancel1() } else { cancel2() }
				}
				return TextValue([]string{"first", "second"}[index]), nil
			})},
		}))
	}
	right, err := NewTable([]TableColumn{
		{Name: "key", TypeName: "number"},
		{Name: "payload", TypeName: "text"},
	}, rightRows)
	if err != nil { t.Fatalf("NewTable right: %v", err) }

	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil { t.Fatal(err) }
	if err := environment.Define("left", TableValue(left)); err != nil { t.Fatal(err) }
	if err := environment.Define("right", TableValue(right)); err != nil { t.Fatal(err) }
	program, diagnostics := parser.Parse(`Table.ExpandTableColumn(
		Table.NestedJoin(left, {"id"}, right, {"key"}, "matches", JoinKind.LeftOuter),
		"matches",
		{"payload"}
	)`)
	if len(diagnostics) != 0 { t.Fatalf("parse M source: %v", diagnostics) }
	value, err := NewEvaluator().Evaluate(program.Expression, environment)
	if err != nil { t.Fatalf("evaluate M source: %v", err) }
	expanded, ok := value.Table()
	if !ok { t.Fatalf("M expression returned %v, want table", value.Kind()) }
	iterator, err := expanded.Iterate()
	if err != nil { t.Fatalf("Iterate: %v", err) }
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host1)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next=(ok=%t, err=%v), want first-row cancellation", ok, err)
	}
	if payloadCalls[0] != 1 || payloadCalls[1] != 0 {
		t.Fatalf("payload calls after first cancellation=%v, want [1 0]", payloadCalls)
	}

	first, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("first-row retry=(ok=%t, err=%v), want row 1", ok, err) }
	firstPayload, found, err := first.FieldWithContext("payload", NewEvaluationContext())
	if err != nil || !found { t.Fatalf("first payload found=%t err=%v", found, err) }
	if got, _ := firstPayload.Text(); got != "first" { t.Fatalf("first payload=%q, want first", got) }
	if payloadCalls[0] != 2 || payloadCalls[1] != 0 {
		t.Fatalf("payload calls after first row=%v, want [2 0]", payloadCalls)
	}

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host2)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("second Next=(ok=%t, err=%v), want second-row cancellation", ok, err)
	}
	if payloadCalls[0] != 2 || payloadCalls[1] != 1 {
		t.Fatalf("payload calls after second cancellation=%v, want [2 1]", payloadCalls)
	}

	second, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("second-row retry=(ok=%t, err=%v), want row 2", ok, err) }
	secondPayload, found, err := second.FieldWithContext("payload", NewEvaluationContext())
	if err != nil || !found { t.Fatalf("second payload found=%t err=%v", found, err) }
	if got, _ := secondPayload.Text(); got != "second" { t.Fatalf("second payload=%q, want second", got) }
	if payloadCalls[0] != 2 || payloadCalls[1] != 2 {
		t.Fatalf("final payload calls=%v, want [2 2]", payloadCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("final Next=(ok=%t, err=%v), want EOF", ok, err)
	}
}
