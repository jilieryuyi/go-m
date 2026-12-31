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
	if err != nil {
		t.Fatalf("NewTable left: %v", err)
	}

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
					if index == 0 {
						cancel1()
					} else {
						cancel2()
					}
					// Cancellation must be returned as a transient callback error;
					// a successful callback result is intentionally memoized.
					return Value{}, context.Canceled
				}
				return TextValue([]string{"first", "second"}[index]), nil
			})},
		}))
	}
	right, err := NewTable([]TableColumn{
		{Name: "key", TypeName: "number"},
		{Name: "payload", TypeName: "text"},
	}, rightRows)
	if err != nil {
		t.Fatalf("NewTable right: %v", err)
	}

	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatal(err)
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

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host1)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next=(ok=%t, err=%v), want first-row cancellation", ok, err)
	}
	if payloadCalls[0] != 1 || payloadCalls[1] != 0 {
		t.Fatalf("payload calls after first cancellation=%v, want [1 0]", payloadCalls)
	}

	first, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("first-row retry=(ok=%t, err=%v), want row 1", ok, err)
	}
	firstPayload, found, err := first.FieldWithContext("payload", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("first payload found=%t err=%v", found, err)
	}
	if got, _ := firstPayload.Text(); got != "first" {
		t.Fatalf("first payload=%q, want first", got)
	}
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
	if err != nil || !ok {
		t.Fatalf("second-row retry=(ok=%t, err=%v), want row 2", ok, err)
	}
	secondPayload, found, err := second.FieldWithContext("payload", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("second payload found=%t err=%v", found, err)
	}
	if got, _ := secondPayload.Text(); got != "second" {
		t.Fatalf("second payload=%q, want second", got)
	}
	if payloadCalls[0] != 2 || payloadCalls[1] != 2 {
		t.Fatalf("final payload calls=%v, want [2 2]", payloadCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("final Next=(ok=%t, err=%v), want EOF", ok, err)
	}
}

// P10-1869 composes three distinct suspension points across the complete
// M NestedJoin -> Expand -> Filter -> Group execution chain.
func TestMSourceNestedJoinExpandFilterGroupResumesAcrossThreeContexts(t *testing.T) {
	hostExpand, cancelExpand := context.WithCancel(context.Background())
	defer cancelExpand()
	hostFilter, cancelFilter := context.WithCancel(context.Background())
	defer cancelFilter()
	hostGroup, cancelGroup := context.WithCancel(context.Background())
	defer cancelGroup()

	left, err := NewTable([]TableColumn{{Name: "id", TypeName: "number"}, {Name: "region", TypeName: "text"}}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)}, RecordField{Name: "region", Value: TextValue("North")}),
	})
	if err != nil {
		t.Fatalf("left table: %v", err)
	}
	payloadCalls := 0
	rightRow := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(7), nil })},
		{Name: "amount", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			payloadCalls++
			if payloadCalls == 1 {
				cancelExpand()
				// Model an interrupted field evaluation, not a completed callback.
				return Value{}, context.Canceled
			}
			return NumberFromInt64(9), nil
		})},
	})
	right, err := NewTable([]TableColumn{{Name: "key", TypeName: "number"}, {Name: "amount", TypeName: "number"}}, []Value{rightRow})
	if err != nil {
		t.Fatalf("right table: %v", err)
	}

	filterCalls, aggregateCalls := 0, 0
	gateFilter := FunctionValue(&NativeFunction{
		Name:       "P101869FilterGate",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			filterCalls++
			if filterCalls == 1 {
				cancelFilter()
			}
			return LogicalValue(true), nil
		},
	})
	gateAggregate := FunctionValue(&NativeFunction{
		Name:       "P101869AggregateGate",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			aggregateCalls++
			if aggregateCalls == 1 {
				cancelGroup()
			}
			return args[0], nil
		},
	})

	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatalf("install stdlib: %v", err)
	}
	for name, value := range map[string]Value{
		"left": TableValue(left), "right": TableValue(right),
		"GateFilter": gateFilter, "GateAggregate": gateAggregate,
	} {
		if err := environment.Define(name, value); err != nil {
			t.Fatalf("define %s: %v", name, err)
		}
	}
	program, diagnostics := parser.Parse(`let
		nested = Table.NestedJoin(left, {"id"}, right, {"key"}, "matches", JoinKind.LeftOuter),
		expanded = Table.ExpandTableColumn(nested, "matches", {"amount"}, {"amount"}),
		filtered = Table.SelectRows(expanded, each GateFilter([amount])),
		grouped = Table.Group(filtered, {"region"}, {
			{"rowCount", each GateAggregate(Table.RowCount(_))}
		})
	in
		grouped`)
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

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(hostExpand)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("expand boundary=(ok=%t, err=%v), want cancellation", ok, err)
	}
	if payloadCalls != 1 || filterCalls != 0 || aggregateCalls != 0 {
		t.Fatalf("after expand cancel payload/filter/aggregate=%d/%d/%d, want 1/0/0", payloadCalls, filterCalls, aggregateCalls)
	}

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(hostFilter)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("filter boundary=(ok=%t, err=%v), want cancellation", ok, err)
	}
	if payloadCalls != 2 || filterCalls != 1 || aggregateCalls != 0 {
		t.Fatalf("after filter cancel payload/filter/aggregate=%d/%d/%d, want 2/1/0", payloadCalls, filterCalls, aggregateCalls)
	}

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(hostGroup)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("group boundary=(ok=%t, err=%v), want cancellation", ok, err)
	}
	if filterCalls != 1 || aggregateCalls != 1 {
		t.Fatalf("after group cancel filter/aggregate=%d/%d, want 1/1", filterCalls, aggregateCalls)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("healthy retry=(ok=%t, err=%v), want grouped result", ok, err)
	}
	region, foundRegion, regionErr := row.FieldWithContext("region", NewEvaluationContext())
	count, foundCount, countErr := row.FieldWithContext("rowCount", NewEvaluationContext())
	if regionErr != nil || countErr != nil || !foundRegion || !foundCount {
		t.Fatalf("group result region=(%v,%t,%v) count=(%v,%t,%v)", region, foundRegion, regionErr, count, foundCount, countErr)
	}
	if got := region.String(); got != `"North"` {
		t.Fatalf("region=%s, want North", got)
	}
	if got := count.String(); got != "1" {
		t.Fatalf("rowCount=%s, want 1", got)
	}
	if payloadCalls != 2 || filterCalls != 1 || aggregateCalls != 1 {
		t.Fatalf("final callback counts payload/filter/aggregate=%d/%d/%d, want 2/1/1", payloadCalls, filterCalls, aggregateCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF=(ok=%t, err=%v), want clean exhaustion", ok, err)
	}
}

// P10-2403 verifies that NestedJoin publishes the nested table schema without
// eagerly revalidating every nested payload field. The right input has already
// been materialized for key matching; unrelated payload evaluation belongs to
// the later nested-table consumption boundary.
func TestNestedJoinDefersNestedPayloadValidationUntilConsumption(t *testing.T) {
	leftRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)})
	left, err := NewTable([]TableColumn{{Name: "id", TypeName: "number"}}, []Value{leftRow})
	if err != nil {
		t.Fatalf("NewTable left: %v", err)
	}

	payloadCalls := 0
	rightRow := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(7), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			payloadCalls++
			return TextValue("deferred"), nil
		})},
	})
	right, err := NewTable([]TableColumn{
		{Name: "key", TypeName: "number"},
		{Name: "payload", TypeName: "text"},
	}, []Value{rightRow})
	if err != nil {
		t.Fatalf("NewTable right: %v", err)
	}

	joined, err := left.NestedJoin(NewEvaluationContext(), right, []string{"id"}, []string{"key"}, "matches", JoinKindLeftOuter)
	if err != nil {
		t.Fatalf("NestedJoin: %v", err)
	}
	if payloadCalls != 0 {
		t.Fatalf("nested payload evaluated during NestedJoin: calls=%d, want 0", payloadCalls)
	}

	columns := joined.Columns()
	if len(columns) != 2 || columns[1].Name != "matches" || columns[1].Type == nil {
		t.Fatalf("NestedJoin output schema=%+v, want typed matches column", columns)
	}
	rows := joined.Rows()
	if len(rows) != 1 {
		t.Fatalf("NestedJoin rows=%d, want 1", len(rows))
	}
	nestedValue, found, err := rows[0].FieldWithContext("matches", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("matches field found=%t err=%v", found, err)
	}
	nested, ok := nestedValue.Table()
	if !ok {
		t.Fatalf("matches kind=%v, want table", nestedValue.Kind())
	}

	iterator, err := nested.Iterate()
	if err != nil {
		t.Fatalf("nested Iterate: %v", err)
	}
	defer iterator.Close()
	nestedRow, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("nested Next: ok=%t err=%v, want one row", ok, err)
	}
	payload, found, err := nestedRow.FieldWithContext("payload", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("payload field found=%t err=%v", found, err)
	}
	if got, _ := payload.Text(); got != "deferred" {
		t.Fatalf("payload=%q, want deferred", got)
	}
	if payloadCalls != 1 {
		t.Fatalf("nested payload evaluations=%d, want exactly 1", payloadCalls)
	}

	// An unmatched left row still publishes a typed empty nested table. Building
	// and enumerating that empty table must not force any right-side payload.
	unmatchedLeft, err := NewTable([]TableColumn{{Name: "id", TypeName: "number"}}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(8)}),
	})
	if err != nil {
		t.Fatalf("NewTable unmatched left: %v", err)
	}
	unmatchedJoin, err := unmatchedLeft.NestedJoin(NewEvaluationContext(), right, []string{"id"}, []string{"key"}, "matches", JoinKindLeftOuter)
	if err != nil {
		t.Fatalf("NestedJoin unmatched: %v", err)
	}
	unmatchedRows := unmatchedJoin.Rows()
	if len(unmatchedRows) != 1 {
		t.Fatalf("unmatched join rows=%d, want 1", len(unmatchedRows))
	}
	emptyValue, found, err := unmatchedRows[0].FieldWithContext("matches", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("empty matches field found=%t err=%v", found, err)
	}
	emptyNested, ok := emptyValue.Table()
	if !ok {
		t.Fatalf("empty matches kind=%v, want table", emptyValue.Kind())
	}
	emptyColumns := emptyNested.Columns()
	if len(emptyColumns) != 2 || emptyColumns[1].Name != "payload" || emptyColumns[1].TypeName != "text" {
		t.Fatalf("empty nested schema=%+v, want text payload column", emptyColumns)
	}
	emptyIterator, err := emptyNested.Iterate()
	if err != nil {
		t.Fatalf("empty nested Iterate: %v", err)
	}
	_, hasEmptyRow, emptyErr := emptyIterator.Next(NewEvaluationContext())
	if closeErr := emptyIterator.Close(); closeErr != nil {
		t.Fatalf("empty nested Close: %v", closeErr)
	}
	if emptyErr != nil || hasEmptyRow {
		t.Fatalf("empty nested Next=(ok=%t, err=%v), want EOF", hasEmptyRow, emptyErr)
	}
	if payloadCalls != 1 {
		t.Fatalf("payload evaluations after empty nested traversal=%d, want 1", payloadCalls)
	}
}
