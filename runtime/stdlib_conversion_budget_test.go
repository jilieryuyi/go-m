package runtime

import (
    "errors"
    "strings"
    "testing"
    "unsafe"

    "github.com/jilieryuyi/go-m/parser"
)

func evalBudgetedM(t *testing.T, source string, ctx *EvaluationContext) (Value, error) {
    t.Helper()
    program, diagnostics := parser.Parse(source)
    if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
    env := NewEnvironment(nil)
    if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
    return NewEvaluator().EvaluateWithContext(program.Expression, env, ctx)
}

func TestListBufferChargesOutputStorage(t *testing.T) {
    // Construct the source outside the measured evaluation so this assertion
    // covers only List.Buffer's independent output allocation.
    program, diagnostics := parser.Parse("List.Buffer(input)")
    if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
    environment := NewEnvironment(nil)
    if err := InstallStandardLibrary(environment); err != nil { t.Fatal(err) }
    if err := environment.Define("input", ListValue(NumberFromInt64(1), NumberFromInt64(2))); err != nil { t.Fatal(err) }

    valueSize := int64(unsafe.Sizeof(Value{}))
    ctx := NewEvaluationContextWithLimits(nil, 10, valueSize)
    var byteCharges []evaluationContextByteBudgetObservation
    restoreObserver := setEvaluationContextByteBudgetObserver(func(observation evaluationContextByteBudgetObservation) {
        if observation.context == ctx {
            byteCharges = append(byteCharges, observation)
        }
    })
    defer restoreObserver()

    _, err := NewEvaluator().EvaluateWithContext(program.Expression, environment, ctx)
    if !errors.Is(err, ErrEvaluationByteLimit) { t.Fatalf("error = %v, want byte budget error", err) }
    if got := ctx.BytesConsumed(); got != valueSize {
        t.Fatalf("bytes consumed = %d, want %d (first backing allocation only); error=%v; successful byte charges=%+v", got, valueSize, err, byteCharges)
    }
}

func TestTableFromRowsChargesOutputStorage(t *testing.T) {
    ctx := NewEvaluationContextWithLimits(nil, 100, 100)
    _, err := evalBudgetedM(t, "Table.FromRows({{1, 2}, {3, 4}})", ctx)
    if !errors.Is(err, ErrEvaluationByteLimit) { t.Fatalf("error = %v, want byte budget error", err) }
    if got := ctx.BytesConsumed(); got != 0 { t.Fatalf("bytes consumed = %d, want 0 after FromRows transaction rollback", got) }
}

func TestTableFromColumnsChargesOutputStorage(t *testing.T) {
    ctx := NewEvaluationContextWithLimits(nil, 100, 100)
    _, err := evalBudgetedM(t, "Table.FromColumns({{1, 2}, {3, 4}})", ctx)
    if !errors.Is(err, ErrEvaluationByteLimit) { t.Fatalf("error = %v, want byte budget error", err) }
    if got := ctx.BytesConsumed(); got != 0 { t.Fatalf("bytes consumed = %d, want 0 after FromColumns transaction rollback", got) }
}

func TestTableFromListChargesOutputStorage(t *testing.T) {
    ctx := NewEvaluationContextWithLimits(nil, 100, 100)
    _, err := evalBudgetedM(t, `Table.FromList({"a,b", "c,d"})`, ctx)
    if !errors.Is(err, ErrEvaluationByteLimit) { t.Fatalf("error = %v, want byte budget error", err) }
    if got := ctx.BytesConsumed(); got != 0 { t.Fatalf("bytes consumed = %d, want 0 after rejected reservation", got) }
}

func TestTableToConversionsChargeOutputStorage(t *testing.T) {
    input := evalWithStandardLibrary(t, `Table.FromRows({{"1", "a"}, {"2", "b"}}, {"id", "name"})`)
    for _, function := range []string{"Table.ToRows", "Table.ToColumns", "Table.ToList"} {
        t.Run(function, func(t *testing.T) {
            env := NewEnvironment(nil)
            if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
            if err := env.Define("input", input); err != nil { t.Fatal(err) }
            program, diagnostics := parser.Parse(function + "(input)")
            if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
            ctx := NewEvaluationContextWithLimits(nil, 100, 111)
            _, err := NewEvaluator().EvaluateWithContext(program.Expression, env, ctx)
            if !errors.Is(err, ErrEvaluationByteLimit) { t.Fatalf("error = %v, want byte limit", err) }
            if got := ctx.BytesConsumed(); got != 0 { t.Fatalf("bytes consumed = %d, want 0 for rejected first row", got) }
        })
    }
}

func TestListRangeAndSplitChargeOutputStorage(t *testing.T) {
	// Range mutations use the runtime's 24-byte logical output-slot budget;
	// List.Split owns both its outer page slice and each page's Value slice,
	// and therefore charges their actual backing storage.
	const logicalValueSlotBytes int64 = 24
	actualValueSlotBytes := int64(unsafe.Sizeof(Value{}))
	tests := []struct {
		name, source string
		outputBytes int64
	}{
		{name: "insert", source: "List.InsertRange({1, 2}, 1, {3})", outputBytes: 3 * logicalValueSlotBytes},
		{name: "remove", source: "List.RemoveRange({1, 2, 3}, 1, 1)", outputBytes: 2 * logicalValueSlotBytes},
		{name: "replace", source: "List.ReplaceRange({1, 2, 3}, 1, 1, {4, 5})", outputBytes: 4 * logicalValueSlotBytes},
		{name: "split", source: "List.Split({1, 2}, 1)", outputBytes: 4 * actualValueSlotBytes},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := NewEvaluationContextWithLimits(nil, 100, test.outputBytes-1)
			_, err := evalBudgetedM(t, test.source, ctx)
			if !errors.Is(err, ErrEvaluationByteLimit) {
				t.Fatalf("one-byte-below output budget error = %v, want byte budget error", err)
			}
			if got := ctx.BytesConsumed(); got != 0 {
				t.Fatalf("bytes consumed after rejected output = %d, want 0", got)
			}

			ctx = NewEvaluationContextWithLimits(nil, 100, test.outputBytes)
			if _, err := evalBudgetedM(t, test.source, ctx); err != nil {
				t.Fatalf("exact output budget %d failed: %v", test.outputBytes, err)
			}
			if got := ctx.BytesConsumed(); got != test.outputBytes {
				t.Fatalf("bytes consumed = %d, want exact output budget %d", got, test.outputBytes)
			}
		})
	}
}

func TestTableFromRowsReservesExactResultSlots(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 150)
	_, err := evalBudgetedM(t, "Table.FromRows({{1, 2}, {3, 4}})", ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("error = %v, want byte budget error before row materialization", err)
	}
	// One two-column output row reserves 64 bytes of row overhead plus
	// 24 bytes per value. The second row must be rejected before allocation.
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed = %d, want 0 after FromRows transaction rollback", got)
	}
}

func TestTableFromColumnsReservesExactResultSlots(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 220)
	_, err := evalBudgetedM(t, "Table.FromColumns({{1, 2}, {3, 4}})", ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("error = %v, want byte budget error before row materialization", err)
	}
	// The first two-column record consumes 112 bytes. The second record
	// must be rejected before its RecordField slice is allocated.
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed = %d, want 0 after FromColumns transaction rollback", got)
	}
}

func TestTableFromListReservesOutputIncrementally(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 150)
	_, err := evalBudgetedM(t, `Table.FromList({"a,b", "c,d"})`, ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("error = %v, want byte budget error on second row", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed = %d, want 0 after failed row releases its splitter scratch", got)
	}
}

func TestTableFromListExtraValuesListChargesRetainedOverflow(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 200)
	_, err := evalBudgetedM(t, `Table.FromList({"a,b,c"}, null, {"first", "rest"}, null, ExtraValues.List)`, ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("error = %v, want byte budget error for retained overflow list", err)
	}
	// The two-column record is admitted; the nested overflow list must be
	// rejected before its backing slice is allocated.
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed = %d, want 0 after failed row releases its splitter scratch", got)
	}
}


func TestTableToListChargesRetainedResultItems(t *testing.T) {
	input := evalWithStandardLibrary(t, `Table.FromRows({{"1", "a"}}, {"id", "name"})`)
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
	if err := env.Define("input", input); err != nil { t.Fatal(err) }
	program, diagnostics := parser.Parse("Table.ToList(input)")
	if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }

	ctx := NewEvaluationContextWithLimits(nil, 100, 170)
	_, err := NewEvaluator().EvaluateWithContext(program.Expression, env, ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("error = %v, want byte limit for retained result-list item", err)
	}
	// The 24-byte result capacity, 3-byte joined text and 112-byte row-value
	// scratch are admitted. The 32-byte text-parts scratch reaches a 171-byte
	// peak and is rejected. The failed conversion rolls back all reservations.
	if !strings.Contains(err.Error(), "limit 170, already consumed 139, requested 32") {
		t.Fatalf("error = %v, want exact 171-byte peak boundary", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed = %d, want 0 after failed conversion rollback", got)
	}
}

func TestTableToListChargesEachRetainedResultItem(t *testing.T) {
	input := evalWithStandardLibrary(t, `Table.FromRows({{"1", "a"}, {"2", "b"}}, {"id", "name"})`)
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
	if err := env.Define("input", input); err != nil { t.Fatal(err) }
	program, diagnostics := parser.Parse("Table.ToList(input)")
	if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }

	ctx := NewEvaluationContextWithLimits(nil, 100, 197)
	_, err := NewEvaluator().EvaluateWithContext(program.Expression, env, ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("error = %v, want byte limit while processing second result-list item", err)
	}
	// The two-slot result capacity and first joined string remain retained.
	// On row two, its 112-byte values slice and 3-byte output are admitted;
	// adding 32-byte text-parts scratch reaches a 198-byte peak and is rejected.
	if !strings.Contains(err.Error(), "limit 197, already consumed 166, requested 32") {
		t.Fatalf("error = %v, want exact 198-byte second-item peak boundary", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed = %d, want 0 after failed conversion rollback", got)
	}
}

func TestTableToRowsChargesRetainedResultItems(t *testing.T) {
	input := evalWithStandardLibrary(t, `Table.FromRows({{1, "a"}}, {"id", "name"})`)
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
	if err := env.Define("input", input); err != nil { t.Fatal(err) }
	program, diagnostics := parser.Parse("Table.ToRows(input)")
	if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }

	ctx := NewEvaluationContextWithLimits(nil, 100, 130)
	_, err := NewEvaluator().EvaluateWithContext(program.Expression, env, ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("error = %v, want byte limit for retained result row", err)
	}
	// The two-column row storage is admitted; the outer result-list slot
	// is rejected before append. The conversion reservation rolls back both.
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed = %d, want 0 after FromRows transaction rollback", got)
	}
}

func TestTableToColumnsChargesOuterColumnStorage(t *testing.T) {
	input := evalWithStandardLibrary(t, `Table.FromRows({{1, "a"}}, {"id", "name"})`)
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
	if err := env.Define("input", input); err != nil { t.Fatal(err) }
	program, diagnostics := parser.Parse("Table.ToColumns(input)")
	if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }

	ctx := NewEvaluationContextWithLimits(nil, 100, 111)
	_, err := NewEvaluator().EvaluateWithContext(program.Expression, env, ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("error = %v, want byte limit for outer column storage", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed = %d, want 0 for rejected outer column allocation", got)
	}
}

func TestTableToColumnsReservesOuterColumnsBeforeRows(t *testing.T) {
	input := evalWithStandardLibrary(t, `Table.FromRows({{1, "a"}}, {"id", "name"})`)
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
	if err := env.Define("input", input); err != nil { t.Fatal(err) }
	program, diagnostics := parser.Parse("Table.ToColumns(input)")
	if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }

	ctx := NewEvaluationContextWithLimits(nil, 100, 223)
	_, err := NewEvaluator().EvaluateWithContext(program.Expression, env, ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("error = %v, want byte limit before first row", err)
	}
	// Materialized output reserves the outer column slices and exact
	// per-column backing capacities together, before allocating either.
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed = %d, want 0 for rejected atomic reservation", got)
	}
}


func TestTableFromColumnsReservesStagingArraysBeforeAllocation(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 32)
	_, err := evalBudgetedM(t, "Table.FromColumns({{1}})", ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("error = %v, want byte limit for staging arrays", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed = %d, want 0 after rejected staging reservation", got)
	}
}

func TestTableFromColumnsRetainsStagingReservationInOperationBudget(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 120)
	_, err := evalBudgetedM(t, "Table.FromColumns({{1}})", ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("error = %v, want byte limit after staging reservation", err)
	}
	// One source column reserves 33 bytes for the three staging arrays.
	// The subsequent one-cell output row needs another 88 bytes and cannot
	// fit into the remaining 87-byte budget.
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed = %d, want 0 after FromColumns transaction rollback", got)
	}
}


func TestTableFromRowsChargesRetainedOuterRowSlot(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 135)
	_, err := evalBudgetedM(t, "Table.FromRows({{1, 2}})", ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("error = %v, want byte limit for retained outer row slot", err)
	}
	// The pre-reserved outer slot plus row record exceed the limit; the
	// constructor transaction releases both reservations.
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed = %d, want 0 after FromRows transaction rollback", got)
	}
}

func TestListOutputReservationRejectsArithmeticOverflow(t *testing.T) {
	maxInt64 := int64(^uint64(0) >> 1)
	if err := reserveListOutputBytesScaled(nil, maxInt64, 2, "test"); err == nil {
		t.Fatal("scaled reservation should reject multiplication overflow")
	}
	if err := reserveListOutputBytes(nil, maxInt64, "test"); err == nil {
		t.Fatal("reservation should reject byte-size overflow")
	}
	if _, err := checkedListOutputCount(maxInt64, 1, 1, "test"); err == nil {
		t.Fatal("combined output count should reject addition overflow")
	}
	if _, err := checkedListOutputCount(0, maxInt64, 2, "test"); err == nil {
		t.Fatal("combined output count should reject scaled overflow")
	}
}



func TestTableToColumnsReservesExactMaterializedCapacity(t *testing.T) {
	input := evalWithStandardLibrary(t, `Table.FromRows({{1, "a"}}, {"id", "name"})`)
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
	if err := env.Define("input", input); err != nil { t.Fatal(err) }
	program, diagnostics := parser.Parse("Table.ToColumns(input)")
	if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }

	// The conversion's peak includes 256 bytes of temporary schema lookup
	// and snapshot storage plus 224 bytes for the exact materialized output.
	// The schema staging is released before return, leaving only 224 bytes.
	ctx := NewEvaluationContextWithLimits(nil, 100, 480)
	value, err := NewEvaluator().EvaluateWithContext(program.Expression, env, ctx)
	if err != nil { t.Fatalf("exact-budget conversion: %v", err) }
	if got := ctx.BytesConsumed(); got != 224 {
		t.Fatalf("retained bytes = %d, want 224 after schema staging release", got)
	}
	if got, want := value.String(), `{{1}, {"a"}}`; got != want {
		t.Fatalf("Table.ToColumns = %s, want %s", got, want)
	}

	// One byte below the exact peak must reject the atomic output reservation
	// and roll back both temporary schema storage and the unpublished result.
	ctx = NewEvaluationContextWithLimits(nil, 100, 479)
	_, err = NewEvaluator().EvaluateWithContext(program.Expression, env, ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("479-byte peak budget error = %v, want byte limit", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed after rejected exact-capacity conversion = %d, want 0", got)
	}
}


func TestTableFromListReservesDefaultSplitterScratchBeforeSplitting(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 146)
	_, err := evalBudgetedM(t, `Table.FromList({"a,b"})`, ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("error = %v, want byte limit for splitter scratch", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed = %d, want 0 after atomic scratch rejection", got)
	}

	ctx = NewEvaluationContextWithLimits(nil, 100, 147)
	_, err = evalBudgetedM(t, `Table.FromList({"a,b"})`, ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("error = %v, want byte limit for output row after scratch reservation", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed = %d, want 0 after row-output rejection releases temporary splitter storage", got)
	}
}


func TestTableConstructorsSucceedAtExactPreallocatedRowCapacityBudget(t *testing.T) {
	tests := []struct {
		name string
		source string
		budget int64
		wantBytes int64
	}{
		// The 532-byte limit admits the constructor peak, including temporary schema staging.
		// After staging is released, the published table retains 528 bytes.
		{name: "FromRows", source: "Table.FromRows({{1, 2}, {3, 4}})", budget: 532, wantBytes: 528},
		{name: "FromColumns", source: "Table.FromColumns({{1, 3}, {2, 4}})", budget: 532, wantBytes: 528},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := NewEvaluationContextWithLimits(nil, 100, test.budget)
			value, err := evalBudgetedM(t, test.source, ctx)
			if err != nil { t.Fatalf("exact-budget constructor: %v", err) }
			if _, ok := value.Table(); !ok { t.Fatalf("result kind = %v, want table", value.Kind()) }
			if got := ctx.BytesConsumed(); got != test.wantBytes {
				t.Fatalf("bytes consumed = %d, want %d", got, test.wantBytes)
			}
		})
	}
}


func TestTableFromListRollsBackWholeOutputOnLaterRowFailure(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 300)
	_, err := evalBudgetedM(t, `Table.FromList({"a,b", "c,d"})`, ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("error = %v, want byte limit on second row", err)
	}
	// The first row was fully materialized, but the constructor did not
	// publish a table. Its row storage and retained split text therefore
	// belong to the same transaction and must all be rolled back.
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed = %d, want 0 after whole-constructor rollback", got)
	}
}


func TestTableFromListRollsBackAfterLateSplitterError(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
	_, err := evalBudgetedM(t, `Table.FromList({"a,b", """unterminated"})`, ctx)
	if err == nil || !strings.Contains(err.Error(), "unterminated quoted field") {
		t.Fatalf("error = %v, want unterminated CSV field error", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed = %d, want 0 after late splitter failure", got)
	}
}


func TestTableFromRowsRollsBackAfterLateRowShapeError(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
	_, err := evalBudgetedM(t, "Table.FromRows({{1, 2}, {3}})", ctx)
	if err == nil || !strings.Contains(err.Error(), "expected 2") {
		t.Fatalf("error = %v, want late row-width validation error", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed = %d, want 0 after FromRows rollback", got)
	}
}

func TestTableFromColumnsRollsBackAfterSchemaMismatch(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
	_, err := evalBudgetedM(t, `Table.FromColumns({{1, 2}, {3, 4}}, {"only"})`, ctx)
	if err == nil || !strings.Contains(err.Error(), "schema width") {
		t.Fatalf("error = %v, want schema-width mismatch", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed = %d, want 0 after FromColumns rollback", got)
	}
}