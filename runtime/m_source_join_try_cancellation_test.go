package runtime

import (
	"context"
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

// P8-187 exercises cancellation in the eager Table.Join materialization
// boundary from M source. The left key is lazy and cancels after computing;
// M try must not convert that host cancellation into an ordinary error record.
func TestMSourceTableJoinPropagatesHostCancellationThroughTry(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	keyCalls := 0
	leftRow := lazyRecordValue([]LazyRecordField{{
		Name: "id",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			keyCalls++
			cancel()
			return NumberFromInt64(7), nil
		}),
	}})
	leftIterator := &lifecycleTestIterator{rows: []Value{leftRow}}
	left, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return leftIterator, nil
	})
	if err != nil {
		t.Fatalf("NewLazyTable left: %v", err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t,
			RecordField{Name: "key", Value: NumberFromInt64(7)},
			RecordField{Name: "label", Value: TextValue("match")}),
	})
	if err != nil {
		t.Fatalf("TableFromRecords right: %v", err)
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
	program, diagnostics := parser.Parse(`try Table.Join(left, "id", right, "key")`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse M source: %v", diagnostics)
	}

	_, err = NewEvaluator().EvaluateWithContext(
		program.Expression,
		environment,
		NewEvaluationContextWithContext(host),
	)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("M Table.Join error=%v, want context cancellation", err)
	}
	if keyCalls != 1 {
		t.Fatalf("left key thunk calls=%d, want exactly one", keyCalls)
	}
	if leftIterator.closeCalls != 1 {
		t.Fatalf("left source Close calls=%d, want exactly one", leftIterator.closeCalls)
	}
}
