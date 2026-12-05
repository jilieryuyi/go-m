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
