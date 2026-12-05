package runtime

import (
	"context"
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

// P8-183 checks that a contextual native function called from an M each
// expression preserves lazy Filter progress when the host cancels immediately
// after the predicate returns its decision.
func TestMSourceLazyFilterRetriesCanceledNativePredicate(t *testing.T) {
	sourceRows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	}
	sourceIterator := &lifecycleTestIterator{rows: sourceRows}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return sourceIterator, nil
	})
	if err != nil {
		t.Fatalf("NewLazyTable: %v", err)
	}

	host, cancel := context.WithCancel(context.Background())
	predicateCalls := 0
	gate := FunctionValue(&NativeFunction{
		Name:       "Gate",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, ctx *EvaluationContext) (Value, error) {
			predicateCalls++
			if len(args) != 1 {
				t.Fatalf("Gate received %d arguments, want 1", len(args))
			}
			if predicateCalls == 1 {
				cancel()
			}
			return LogicalValue(true), nil
		},
	})

	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatalf("InstallStandardLibrary: %v", err)
	}
	if err := environment.Define("source", TableValue(source)); err != nil {
		t.Fatal(err)
	}
	if err := environment.Define("Gate", gate); err != nil {
		t.Fatal(err)
	}
	program, diagnostics := parser.Parse(`Table.SelectRows(source, each Gate([id]))`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse M source: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, environment)
	if err != nil {
		t.Fatalf("evaluate M source: %v", err)
	}
	filtered, ok := value.Table()
	if !ok {
		t.Fatalf("M expression returned %v, want table", value.Kind())
	}
	iterator, err := filtered.Iterate()
	if err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	defer iterator.Close()

	if _, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(host)); ok ||
		!errors.Is(nextErr, context.Canceled) {
		t.Fatalf("canceled Next: ok=%t err=%v, want context cancellation", ok, nextErr)
	}
	if predicateCalls != 1 || sourceIterator.nextCalls != 1 {
		t.Fatalf("after canceled predicate: predicate calls=%d source pulls=%d, want 1/1",
			predicateCalls, sourceIterator.nextCalls)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("healthy retry: ok=%t err=%v, want first retained row", ok, err)
	}
	id, found, err := row.FieldWithContext("id", NewEvaluationContext())
	if err != nil || !found || id.String() != "1" {
		t.Fatalf("retried row id=(%v, found=%t, err=%v), want 1", id, found, err)
	}
	if predicateCalls != 1 || sourceIterator.nextCalls != 1 {
		t.Fatalf("retry replayed predicate or source: predicate calls=%d source pulls=%d, want 1/1",
			predicateCalls, sourceIterator.nextCalls)
	}

	second, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("second row: ok=%t err=%v", ok, err)
	}
	id, found, err = second.FieldWithContext("id", NewEvaluationContext())
	if err != nil || !found || id.String() != "2" {
		t.Fatalf("second row id=(%v, found=%t, err=%v), want 2", id, found, err)
	}
	if predicateCalls != 2 || sourceIterator.nextCalls != 2 {
		t.Fatalf("second row counters: predicate=%d source pulls=%d, want 2/2",
			predicateCalls, sourceIterator.nextCalls)
	}

	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF: ok=%t err=%v, want clean EOF", ok, err)
	}
	if sourceIterator.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly one", sourceIterator.closeCalls)
	}
}
