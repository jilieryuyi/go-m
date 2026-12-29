package runtime

import (
	"context"
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

// P8-184 verifies cancellation recovery when a user-defined M aggregation
// function runs inside Table.Group and returns its value before cancellation
// is observed by the table iterator.
func TestMSourceGroupAggregationRetriesCanceledNativeFunction(t *testing.T) {
	rows := []Value{
		mustRecord(t,
			RecordField{Name: "region", Value: TextValue("North")},
			RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t,
			RecordField{Name: "region", Value: TextValue("North")},
			RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t,
			RecordField{Name: "region", Value: TextValue("South")},
			RecordField{Name: "id", Value: NumberFromInt64(3)}),
	}
	sourceIterator := &lifecycleTestIterator{rows: rows}
	source, err := NewLazyTable([]TableColumn{{Name: "region"}, {Name: "id"}}, func() (TableRowIterator, error) {
		return sourceIterator, nil
	})
	if err != nil {
		t.Fatalf("NewLazyTable: %v", err)
	}

	host, cancel := context.WithCancel(context.Background())
	gateCalls := 0
	postGateCalls := 0
	gateCallsByRowCount := make(map[string]int)
	postGateCallsByRowCount := make(map[string]int)
	var gateEvaluationContext *EvaluationContext
	var betweenGateAndAfterGateContext *EvaluationContext
	betweenGateAndAfterGateCalls := 0
	betweenGateAndAfterGate := FunctionValue(&NativeFunction{
		Name:       "BetweenGateAndAfterGate",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, context *EvaluationContext) (Value, error) {
			betweenGateAndAfterGateCalls++
			if betweenGateAndAfterGateContext == nil {
				betweenGateAndAfterGateContext = context
			}
			if len(args) != 1 {
				t.Fatalf("BetweenGateAndAfterGate arguments=%d, want 1", len(args))
			}
			return args[0], nil
		},
	})
	gate := FunctionValue(&NativeFunction{
		Name:       "Gate",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, context *EvaluationContext) (Value, error) {
			gateCalls++
			if gateEvaluationContext == nil {
				gateEvaluationContext = context
			}
			if len(args) == 1 {
				gateCallsByRowCount[args[0].String()]++
			}
			if context == nil || !context.postCancellationDeferred() {
				t.Errorf("Gate callback entered without the Group completion deferral")
			}
			if len(args) != 1 {
				t.Fatalf("Gate arguments=%d, want 1", len(args))
			}
			if gateCalls == 1 {
				cancel()
				// The Group-owned completion scope must remain active after the
				// user callback cancels the host. This distinguishes a lost outer
				// scope from a later nested-expression boundary rejecting it.
				if !context.postCancellationDeferred() {
					t.Errorf("Gate callback lost the Group completion deferral after cancellation")
				}
				if entryErr := checkInvocationContext(context); entryErr != nil {
					t.Errorf("nested invocation-entry check after Gate cancellation = %v, want nil inside Group completion scope", entryErr)
				}
			}
			return args[0], nil
		},
	})
	afterGate := FunctionValue(&NativeFunction{
		Name:       "AfterGate",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, evaluationContext *EvaluationContext) (Value, error) {
			postGateCalls++
			if len(args) == 1 {
				postGateCallsByRowCount[args[0].String()]++
			}
			if evaluationContext == nil || !evaluationContext.postCancellationDeferred() {
				t.Errorf("AfterGate callback entered without the Group completion deferral")
			}
			if evaluationContext == nil {
				t.Errorf("AfterGate callback received a nil EvaluationContext")
			} else if hostErr := evaluationContext.HostContext().Err(); !errors.Is(hostErr, context.Canceled) {
				var intermediateHostErr error
				var intermediateHostMatchesOriginal, intermediateContextMatchesGate bool
				if betweenGateAndAfterGateContext != nil {
					intermediateHostErr = betweenGateAndAfterGateContext.HostContext().Err()
					intermediateHostMatchesOriginal = betweenGateAndAfterGateContext.HostContext() == host
					intermediateContextMatchesGate = betweenGateAndAfterGateContext == gateEvaluationContext
				}
				t.Errorf("AfterGate callback did not observe Gate cancellation: host context error=%v, host context matches original=%t, EvaluationContext matches Gate=%t; intermediate callback calls=%d, host context error=%v, host context matches original=%t, EvaluationContext matches Gate=%t",
					hostErr, evaluationContext.HostContext() == host, evaluationContext == gateEvaluationContext,
					betweenGateAndAfterGateCalls, intermediateHostErr, intermediateHostMatchesOriginal, intermediateContextMatchesGate)
			}
			if len(args) != 1 {
				t.Fatalf("AfterGate arguments=%d, want 1", len(args))
			}
			return args[0], nil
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
	if err := environment.Define("AfterGate", afterGate); err != nil {
		t.Fatal(err)
	}
	if err := environment.Define("BetweenGateAndAfterGate", betweenGateAndAfterGate); err != nil {
		t.Fatal(err)
	}

	program, diagnostics := parser.Parse(`Table.Group(
		source,
		{"region"},
		{{"rowCount", each AfterGate(BetweenGateAndAfterGate(Gate(Table.RowCount(_))))}}
	)`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse M source: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, environment)
	if err != nil {
		t.Fatalf("evaluate M source: %v", err)
	}
	grouped, ok := value.Table()
	if !ok {
		t.Fatalf("M expression returned %v, want table", value.Kind())
	}
	iterator, err := grouped.Iterate()
	if err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	defer iterator.Close()

	if _, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(host)); ok ||
		!errors.Is(nextErr, context.Canceled) {
		t.Fatalf("canceled Next: ok=%t err=%v, want cancellation from M aggregation", ok, nextErr)
	}
	if gateCalls != 1 {
		t.Fatalf("Gate calls after canceled aggregation=%d, want 1", gateCalls)
	}
	if postGateCalls != 1 {
		t.Fatalf("AfterGate calls after canceled aggregation=%d, want 1; Gate returned but the M expression may have aborted before its next call", postGateCalls)
	}
	if betweenGateAndAfterGateCalls != 1 {
		t.Fatalf("intermediate callback calls after canceled aggregation=%d, want 1", betweenGateAndAfterGateCalls)
	}

	first, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry first group: ok=%t err=%v", ok, err)
	}
	region, foundRegion, fieldErr := first.FieldWithContext("region", NewEvaluationContext())
	count, foundCount, countErr := first.FieldWithContext("rowCount", NewEvaluationContext())
	if fieldErr != nil || countErr != nil || !foundRegion || !foundCount ||
		region.String() != `"North"` || count.String() != "2" {
		t.Fatalf("first group region=(%v,%t,%v) count=(%v,%t,%v), want North/2",
			region, foundRegion, fieldErr, count, foundCount, countErr)
	}
	// Group materializes all groups during its first successful initialization.
	// The retry must reuse North's completed aggregation and evaluate South once.
	if gateCalls != 2 || gateCallsByRowCount["2"] != 1 || gateCallsByRowCount["1"] != 1 {
		t.Fatalf("retry aggregation calls: total=%d by row count=%v, want total=2 with North(2)=1 and South(1)=1",
			gateCalls, gateCallsByRowCount)
	}
	if postGateCalls != 2 || postGateCallsByRowCount["2"] != 1 || postGateCallsByRowCount["1"] != 1 {
		t.Fatalf("retry M expression calls: total=%d by row count=%v, want total=2 with North(2)=1 and South(1)=1",
			postGateCalls, postGateCallsByRowCount)
	}

	second, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("second group: ok=%t err=%v", ok, err)
	}
	region, foundRegion, fieldErr = second.FieldWithContext("region", NewEvaluationContext())
	count, foundCount, countErr = second.FieldWithContext("rowCount", NewEvaluationContext())
	if fieldErr != nil || countErr != nil || !foundRegion || !foundCount ||
		region.String() != `"South"` || count.String() != "1" {
		t.Fatalf("second group region=(%v,%t,%v) count=(%v,%t,%v), want South/1",
			region, foundRegion, fieldErr, count, foundCount, countErr)
	}
	if gateCalls != 2 || gateCallsByRowCount["2"] != 1 || gateCallsByRowCount["1"] != 1 {
		t.Fatalf("Gate calls after second group: total=%d by row count=%v, want no replay", gateCalls, gateCallsByRowCount)
	}
	if postGateCalls != 2 || postGateCallsByRowCount["2"] != 1 || postGateCallsByRowCount["1"] != 1 {
		t.Fatalf("AfterGate calls after second group: total=%d by row count=%v, want no replay", postGateCalls, postGateCallsByRowCount)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF: ok=%t err=%v, want clean EOF", ok, err)
	}
	if sourceIterator.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly one", sourceIterator.closeCalls)
	}
}
