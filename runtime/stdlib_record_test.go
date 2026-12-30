package runtime

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"sync/atomic"
	"testing"
	"unsafe"

	"github.com/jilieryuyi/go-m/parser"
	"github.com/jilieryuyi/go-m/semantic"
)

func TestStandardLibraryAdvancedRecordFunctions(t *testing.T) {
	tests := []struct{ source, want string }{
		{`Record.ReorderFields([a = 1, b = 2, c = 3], {"c", "a"})`, `[c = 3, b = 2, a = 1]`},
		{`Record.ReorderFields([a = 1, b = 2], {"missing", "a"}, MissingField.Ignore)`, `[a = 1, b = 2]`},
		{`Record.ReorderFields([a = 1], {"missing"}, MissingField.UseNull)`, `[a = 1, missing = null]`},
		{`Record.ReorderFields([customer = 3, first = "Paul", phone = "543", purchase = "Rod"], {"purchase", "last", "first"}, MissingField.UseNull)`, `[customer = 3, purchase = "Rod", phone = "543", last = null, first = "Paul"]`},
		{`Record.TransformFields([a = 1, b = 2], {"a", each _ + 10})`, `[a = 11, b = 2]`},
		{`Record.TransformFields([a = 1, b = 2], {{"a", each _ * 2}, {"b", each _ + 1}})`, `[a = 2, b = 3]`},
	}
	if got := evalToString(t, `Record.TransformFields([a = 1], {{"missing", each _}}, MissingField.UseNull)`); got != `[a = 1, missing = null]` {
		t.Errorf("UseNull transform = %s", got)
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryRecordToTableAndFromTable(t *testing.T) {
	value := evalWithStandardLibrary(t, `Record.ToTable([a = 1, b = "two"])`)
	table, ok := value.Table()
	if !ok {
		t.Fatal("Record.ToTable did not return a table")
	}
	if got := table.ColumnNames(); len(got) != 2 || got[0] != "Name" || got[1] != "Value" {
		t.Fatalf("columns = %v", got)
	}
	if count, err := table.CountRows(NewEvaluationContext()); err != nil || count != 2 {
		t.Fatalf("rows = %d, err=%v; want 2", count, err)
	}
	roundTrip := evalWithStandardLibrary(t, `Record.FromTable(Record.ToTable([a = 1, b = "two"]))`)
	if got := roundTrip.String(); got != `[a = 1, b = "two"]` {
		t.Fatalf("round trip = %s", got)
	}
}

func TestStandardLibraryAdvancedRecordFunctionsRejectInvalidInput(t *testing.T) {
	for _, source := range []string{
		`Record.ReorderFields([a = 1], {"missing"})`,
		`Record.ReorderFields([a = 1], {"a", "a"})`,
		`Record.TransformFields([a = 1], {{"missing", each _}})`,
		`Record.TransformFields([a = 1], {{"a", 1}})`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected error", source)
		}
	}
}

func TestStandardLibraryRecordFromTableRejectsDuplicateNames(t *testing.T) {
	rows := make([]Value, 2)
	for i := range rows {
		row, err := RecordValue(RecordField{Name: "Name", Value: TextValue("same")}, RecordField{Name: "Value", Value: NumberFromInt64(int64(i))})
		if err != nil {
			t.Fatal(err)
		}
		rows[i] = row
	}
	table, err := NewTable([]TableColumn{{Name: "Name"}, {Name: "Value"}}, rows)
	if err != nil {
		t.Fatal(err)
	}
	modules, err := NewStandardLibrary()
	if err != nil {
		t.Fatal(err)
	}
	record, _ := modules["Record"].Field("FromTable")
	callable, ok := record.Function()
	if !ok {
		t.Fatal("Record.FromTable function not found")
	}
	if native, ok := callable.(*NativeFunction); ok {
		if _, err := native.Invoke([]Value{TableValue(table)}, NewEvaluationContext()); err == nil {
			t.Fatal("expected duplicate field error")
		}
	}
}

func TestStandardLibraryRecordFieldInspectionAndListConversion(t *testing.T) {
	tests := []struct{ source, want string }{
		{`Record.FieldCount([a = 1, b = 2, c = 3])`, `3`},
		{`Record.FieldCount([])`, `0`},
		{`Record.FieldValues([A = 1, B = 2, C = 3])`, `{1, 2, 3}`},
		{`Record.ToList([A = 1, B = 2, C = 3])`, `{1, 2, 3}`},
		{`Record.FromList({1, "Bob", "123-4567"}, {"CustomerID", "Name", "Phone"})`, `[CustomerID = 1, Name = "Bob", Phone = "123-4567"]`},
		{`Record.FromList({1, "Bob"}, type [CustomerID = number, Name = text])`, `[CustomerID = 1, Name = "Bob"]`},
		{`Record.FromList({}, {})`, `[]`},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryRecordFromListRejectsInvalidFields(t *testing.T) {
	for _, source := range []string{
		`Record.FromList({1}, {"a", "b"})`,
		`Record.FromList({1, 2}, {"a"})`,
		`Record.FromList({1, 2}, {"a", "a"})`,
		`Record.FromList({1}, {1})`,
		`Record.FromList({1}, type number)`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected error", source)
		}
	}
}

func TestRecordToTableForcesFieldsOnlyWhenRowsAreRead(t *testing.T) {
	var firstCalls, secondCalls int
	record := lazyRecordValue([]LazyRecordField{
		{Name: "first", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			firstCalls++
			return NumberFromInt64(1), nil
		})},
		{Name: "second", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			secondCalls++
			return NumberFromInt64(2), nil
		})},
	})
	result, err := recordToTable([]Value{record}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	table, ok := result.Table()
	if !ok {
		t.Fatal("Record.ToTable did not return a table")
	}
	if firstCalls != 0 || secondCalls != 0 {
		t.Fatalf("constructing table forced fields: first=%d second=%d", firstCalls, secondCalls)
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("read first row: ok=%v err=%v", ok, err)
	}
	name, found, err := row.FieldWithContext("Name", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("read first row name: found=%v err=%v", found, err)
	}
	if got, _ := name.Text(); got != "first" {
		t.Fatalf("first row name = %q", got)
	}
	if firstCalls != 1 || secondCalls != 0 {
		t.Fatalf("reading first row forced wrong fields: first=%d second=%d", firstCalls, secondCalls)
	}
	_, ok, err = iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("read second row: ok=%v err=%v", ok, err)
	}
	if firstCalls != 1 || secondCalls != 1 {
		t.Fatalf("reading second row field counts: first=%d second=%d", firstCalls, secondCalls)
	}
}

func TestRecordTransformsPreserveLazyFieldEvaluation(t *testing.T) {
	var firstCalls, secondCalls int
	record := lazyRecordValue([]LazyRecordField{
		{Name: "first", Thunk: NewThunk(func(*EvaluationContext) (Value, error) { firstCalls++; return NumberFromInt64(1), nil })},
		{Name: "second", Thunk: NewThunk(func(*EvaluationContext) (Value, error) { secondCalls++; return NumberFromInt64(2), nil })},
	})
	ordered, err := reorderRecordFields([]Value{record, ListValue(TextValue("second"))}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if firstCalls != 0 || secondCalls != 0 {
		t.Fatalf("reordering forced fields: %d, %d", firstCalls, secondCalls)
	}
	first, found, err := ordered.FieldWithContext("first", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("read first field: found=%v err=%v", found, err)
	}
	if got, _ := first.Number(); got.RatString() != "1" {
		t.Fatalf("first = %v", first)
	}
	if firstCalls != 1 || secondCalls != 0 {
		t.Fatalf("field read forced wrong source fields: %d, %d", firstCalls, secondCalls)
	}
	transform := evalWithStandardLibrary(t, `each _ + 10`)
	operations := ListValue(ListValue(TextValue("second"), transform))
	transformed, err := transformRecordFields([]Value{record, operations}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if secondCalls != 0 {
		t.Fatalf("constructing transformed record forced selected field: %d", secondCalls)
	}
	value, found, err := transformed.FieldWithContext("second", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("read transformed field: found=%v err=%v", found, err)
	}
	number, ok := value.Number()
	if !ok || number.RatString() != "12" {
		t.Fatalf("transformed second = %v, want 12", value)
	}
	if firstCalls != 1 || secondCalls != 1 {
		t.Fatalf("transform forced wrong source fields: %d, %d", firstCalls, secondCalls)
	}
}

func TestRecordFieldValuesPreservesLazyFieldEvaluation(t *testing.T) {
	var firstCalls, secondCalls int
	record := lazyRecordValue([]LazyRecordField{
		{Name: "first", Thunk: NewThunk(func(*EvaluationContext) (Value, error) { firstCalls++; return NumberFromInt64(1), nil })},
		{Name: "second", Thunk: NewThunk(func(*EvaluationContext) (Value, error) { secondCalls++; return NumberFromInt64(2), nil })},
	})
	values, err := recordFieldValues([]Value{record}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if firstCalls != 0 || secondCalls != 0 {
		t.Fatalf("creating FieldValues forced fields: %d, %d", firstCalls, secondCalls)
	}
	first, err := values.ListItem(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if number, _ := first.Number(); number.RatString() != "1" {
		t.Fatalf("first value = %v", first)
	}
	if firstCalls != 1 || secondCalls != 0 {
		t.Fatalf("reading first list item forced wrong fields: %d, %d", firstCalls, secondCalls)
	}
	second, err := values.ListItem(NewEvaluationContext(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if number, _ := second.Number(); number.RatString() != "2" {
		t.Fatalf("second value = %v", second)
	}
	if firstCalls != 1 || secondCalls != 1 {
		t.Fatalf("reading second list item forced wrong fields: %d, %d", firstCalls, secondCalls)
	}
}

type trackingRecordFromTableIterator struct {
	rows   []Value
	index  int
	closed bool
}

func (it *trackingRecordFromTableIterator) Next(ctx *EvaluationContext) (Value, bool, error) {
	if err := ctx.HostContext().Err(); err != nil {
		return Value{}, false, err
	}
	if it.index >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}
func (it *trackingRecordFromTableIterator) Close() error { it.closed = true; return nil }

func (it *trackingRecordFromTableIterator) tableIteratorCleanupPending() bool { return false }

func TestRecordFromListPreservesLazyListElements(t *testing.T) {
	var firstCalls, secondCalls int
	list := Value{kind: KindList, lazyList: []*Thunk{
		NewThunk(func(*EvaluationContext) (Value, error) { firstCalls++; return NumberFromInt64(10), nil }),
		NewThunk(func(*EvaluationContext) (Value, error) { secondCalls++; return NumberFromInt64(20), nil }),
	}}
	result, err := recordFromList([]Value{list, ListValue(TextValue("first"), TextValue("second"))}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if firstCalls != 0 || secondCalls != 0 {
		t.Fatalf("Record.FromList forced values during construction: %d, %d", firstCalls, secondCalls)
	}
	value, found, err := result.FieldWithContext("second", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("read second field: found=%v err=%v", found, err)
	}
	if number, _ := value.Number(); number.RatString() != "20" {
		t.Fatalf("second field = %v", value)
	}
	if firstCalls != 0 || secondCalls != 1 {
		t.Fatalf("reading second field forced wrong values: %d, %d", firstCalls, secondCalls)
	}
}

func TestRecordFromTableStreamsAndClosesIterator(t *testing.T) {
	makeRow := func(name string, value int64) Value {
		row, err := RecordValue(RecordField{Name: "Name", Value: TextValue(name)}, RecordField{Name: "Value", Value: NumberFromInt64(value)})
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	iterator := &trackingRecordFromTableIterator{rows: []Value{makeRow("first", 1), makeRow("second", 2), makeRow("third", 3)}}
	table, err := NewLazyTable([]TableColumn{{Name: "Name"}, {Name: "Value"}}, func() (TableRowIterator, error) { return iterator, nil })
	if err != nil {
		t.Fatal(err)
	}
	result, err := recordFromTable([]Value{TableValue(table)}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if iterator.index != 3 || !iterator.closed {
		t.Fatalf("iterator index=%d closed=%v", iterator.index, iterator.closed)
	}
	if got, found, fieldErr := result.FieldWithContext("second", NewEvaluationContext()); fieldErr != nil || !found {
		t.Fatalf("second field: found=%v err=%v", found, fieldErr)
	} else if number, _ := got.Number(); number.RatString() != "2" {
		t.Fatalf("second value = %v", got)
	}
}

func TestRecordFromTableChargesRetainedFieldBeforeAppend(t *testing.T) {
	makeRow := func(name string, value int64) Value {
		row, err := RecordValue(RecordField{Name: "Name", Value: TextValue(name)}, RecordField{Name: "Value", Value: NumberFromInt64(value)})
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	newTable := func() (*Table, *trackingRecordFromTableIterator) {
		iterator := &trackingRecordFromTableIterator{rows: []Value{makeRow("a", 1)}}
		table, err := NewLazyTable([]TableColumn{{Name: "Name"}, {Name: "Value"}}, func() (TableRowIterator, error) { return iterator, nil })
		if err != nil {
			t.Fatal(err)
		}
		return table, iterator
	}

	table, iterator := newTable()
	ctx := NewEvaluationContextWithLimits(nil, 10, 241)
	result, err := recordFromTable([]Value{TableValue(table)}, ctx)
	if err != nil {
		t.Fatalf("exact-budget conversion failed: %v", err)
	}
	if got := ctx.BytesConsumed(); got != 113 {
		t.Fatalf("bytes consumed = %d, want 113 retained record bytes after iterator close", got)
	}
	if got, found, fieldErr := result.FieldWithContext("a", NewEvaluationContext()); fieldErr != nil || !found || got.String() != "1" {
		t.Fatalf("converted field = %v, found=%v, err=%v", got, found, fieldErr)
	}
	if !iterator.closed {
		t.Fatal("iterator was not closed after successful conversion")
	}

	table, iterator = newTable()
	ctx = NewEvaluationContextWithLimits(nil, 10, 240)
	if _, err := recordFromTable([]Value{TableValue(table)}, ctx); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("one-byte-short conversion error = %v, want byte-limit error", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed after rejected field = %d, want 0", got)
	}
	if !iterator.closed {
		t.Fatal("iterator was not closed after budget failure")
	}
}

func TestRecordFromTableStopsAtDuplicateAndClosesIterator(t *testing.T) {
	makeRow := func(value int64) Value {
		row, err := RecordValue(RecordField{Name: "Name", Value: TextValue("same")}, RecordField{Name: "Value", Value: NumberFromInt64(value)})
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	iterator := &trackingRecordFromTableIterator{rows: []Value{makeRow(1), makeRow(2), makeRow(3)}}
	table, err := NewLazyTable([]TableColumn{{Name: "Name"}, {Name: "Value"}}, func() (TableRowIterator, error) { return iterator, nil })
	if err != nil {
		t.Fatal(err)
	}
	_, err = recordFromTable([]Value{TableValue(table)}, NewEvaluationContext())
	if err == nil {
		t.Fatal("expected duplicate field error")
	}
	if iterator.index != 2 || !iterator.closed {
		t.Fatalf("duplicate handling index=%d closed=%v", iterator.index, iterator.closed)
	}
}

func TestRecordTransformationsPreserveLazyFieldThunks(t *testing.T) {
	modules, err := NewStandardLibrary()
	if err != nil {
		t.Fatal(err)
	}
	module, found := modules["Record"]
	if !found {
		t.Fatal("Record module not installed")
	}
	invoke := func(name string, args ...Value) Value {
		t.Helper()
		member, ok := module.Field(name)
		if !ok {
			t.Fatalf("Record.%s not registered", name)
		}
		callable, ok := member.Function()
		if !ok {
			t.Fatalf("Record.%s is not callable", name)
		}
		native, ok := callable.(*NativeFunction)
		if !ok {
			t.Fatalf("Record.%s is not a native function", name)
		}
		result, invokeErr := native.Invoke(args, NewEvaluationContext())
		if invokeErr != nil {
			t.Fatalf("Record.%s: %v", name, invokeErr)
		}
		return result
	}
	var callsA, callsB atomic.Int32
	newSource := func() Value {
		return lazyRecordValue([]LazyRecordField{
			{Name: "A", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				callsA.Add(1)
				return NumberFromInt64(1), nil
			})},
			{Name: "B", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				callsB.Add(1)
				return NumberFromInt64(2), nil
			})},
		})
	}
	source := newSource()
	assertUnforced := func(operation string) {
		t.Helper()
		if callsA.Load() != 0 || callsB.Load() != 0 {
			t.Fatalf("%s forced source fields: A=%d B=%d", operation, callsA.Load(), callsB.Load())
		}
	}
	assertField := func(value Value, name, want string) {
		t.Helper()
		got, found, fieldErr := value.FieldWithContext(name, NewEvaluationContext())
		if fieldErr != nil || !found || got.String() != want {
			t.Fatalf("%s = %v, found=%v, err=%v; want %s", name, got, found, fieldErr, want)
		}
	}

	added := invoke("AddField", source, TextValue("C"), NumberFromInt64(3))
	assertUnforced("Record.AddField")
	assertField(added, "A", "1")
	if callsB.Load() != 0 {
		t.Fatalf("Record.AddField forced untouched B field %d times", callsB.Load())
	}

	callsA.Store(0)
	callsB.Store(0)
	source = newSource()

	removed := invoke("RemoveFields", source, TextValue("A"))
	assertUnforced("Record.RemoveFields")
	assertField(removed, "B", "2")
	if callsA.Load() != 0 || callsB.Load() != 1 {
		t.Fatalf("Record.RemoveFields force counts A=%d B=%d; want 0,1", callsA.Load(), callsB.Load())
	}

	callsA.Store(0)
	callsB.Store(0)
	source = newSource()

	selected := invoke("SelectFields", source, ListValue(TextValue("B")))
	assertUnforced("Record.SelectFields")
	assertField(selected, "B", "2")
	if callsA.Load() != 0 || callsB.Load() != 1 {
		t.Fatalf("Record.SelectFields force counts A=%d B=%d; want 0,1", callsA.Load(), callsB.Load())
	}

	callsA.Store(0)
	callsB.Store(0)
	source = newSource()

	renamed := invoke("RenameFields", source, ListValue(ListValue(TextValue("A"), TextValue("Renamed"))))
	assertUnforced("Record.RenameFields")
	assertField(renamed, "Renamed", "1")
	if callsA.Load() != 1 || callsB.Load() != 0 {
		t.Fatalf("Record.RenameFields force counts A=%d B=%d; want 1,0", callsA.Load(), callsB.Load())
	}

	callsA.Store(0)
	callsB.Store(0)
	source = newSource()

	combined := invoke("Combine", ListValue(source))
	assertUnforced("Record.Combine")
	assertField(combined, "B", "2")
	if callsA.Load() != 0 || callsB.Load() != 1 {
		t.Fatalf("Record.Combine force counts A=%d B=%d; want 0,1", callsA.Load(), callsB.Load())
	}
}

func TestRecordRenameFieldsAllowsCyclesAndRejectsOutputCollisions(t *testing.T) {
	got := evalToString(t, `Record.RenameFields([a = 1, b = 2], {{"a", "b"}, {"b", "a"}})`)
	if got != `[b = 1, a = 2]` {
		t.Fatalf("cyclic rename = %s, want [b = 1, a = 2]", got)
	}

	program, diagnostics := parser.Parse(`Record.RenameFields([a = 1, b = 2], {{"a", "b"}})`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse collision case: %v", diagnostics)
	}
	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatal(err)
	}
	if _, err := NewEvaluator().Evaluate(program.Expression, environment); err == nil {
		t.Fatal("expected duplicate output field name to be rejected")
	}
}

func TestRecordFieldThunkSnapshotsChargeBeforeAllocation(t *testing.T) {
	lazy := lazyRecordValue([]LazyRecordField{
		{Name: "a", Thunk: NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(1), nil })},
	})
	limited := NewEvaluationContextWithLimits(nil, 10, 31)
	if _, err := recordFieldThunks(lazy, limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("lazy thunk snapshot error = %v, want byte limit", err)
	}
	if got := limited.BytesConsumed(); got != 0 {
		t.Fatalf("rejected lazy snapshot consumed %d bytes, want 0", got)
	}
	allowed := NewEvaluationContextWithLimits(nil, 10, 32)
	fields, err := recordFieldThunks(lazy, allowed)
	if err != nil {
		t.Fatalf("exact lazy snapshot budget: %v", err)
	}
	if len(fields) != 1 || fields[0].Name != "a" || allowed.BytesConsumed() != 32 {
		t.Fatalf("lazy snapshot fields=%v consumed=%d", fields, allowed.BytesConsumed())
	}

	eager, err := RecordValue(RecordField{Name: "a", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}
	limited = NewEvaluationContextWithLimits(nil, 10, 95)
	if _, err := recordFieldThunks(eager, limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("eager thunk creation error = %v, want byte limit", err)
	}
	if got := limited.BytesConsumed(); got != 0 {
		t.Fatalf("rejected eager creation consumed %d bytes, want 0", got)
	}
	allowed = NewEvaluationContextWithLimits(nil, 10, 96)
	fields, err = recordFieldThunks(eager, allowed)
	if err != nil {
		t.Fatalf("exact eager creation budget: %v", err)
	}
	if len(fields) != 1 || allowed.BytesConsumed() != 96 {
		t.Fatalf("eager fields=%v consumed=%d", fields, allowed.BytesConsumed())
	}
}

func TestRecordFieldValuesChargesThunkAndOutputSlices(t *testing.T) {
	record, err := RecordValue(RecordField{Name: "a", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}
	limited := NewEvaluationContextWithLimits(nil, 10, 103)
	if _, err := recordFieldValues([]Value{record}, limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("FieldValues error = %v, want byte limit", err)
	}
	if got := limited.BytesConsumed(); got != 96 {
		t.Fatalf("FieldValues consumed %d bytes after output rejection, want thunk reservation 96", got)
	}
	allowed := NewEvaluationContextWithLimits(nil, 10, 104)
	values, err := recordFieldValues([]Value{record}, allowed)
	if err != nil {
		t.Fatalf("FieldValues exact budget: %v", err)
	}
	if values.Kind() != KindList || allowed.BytesConsumed() != 104 {
		t.Fatalf("FieldValues kind=%v consumed=%d", values.Kind(), allowed.BytesConsumed())
	}
}

func TestRecordReorderFieldsReservesWorkspaceBeforeAllocation(t *testing.T) {
	record := lazyRecordValue([]LazyRecordField{
		{Name: "a", Thunk: NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(1), nil })},
	})
	args := []Value{record, ListValue(TextValue("a"))}

	// The eager request list must first be materialized (384 bytes), after
	// the 32-byte lazy field snapshot. The combined reorder index/workspace
	// then reserves another 192 bytes before allocating its maps and slices.
	limited := NewEvaluationContextWithLimits(nil, 10, 607)
	if _, err := reorderRecordFields(args, limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("one-byte-short reorder error = %v, want byte limit", err)
	}
	if got := limited.BytesConsumed(); got != 32 {
		t.Fatalf("rejected reorder consumed %d bytes, want only the completed field snapshot reservation 32", got)
	}

	allowed := NewEvaluationContextWithLimits(nil, 10, 608)
	result, err := reorderRecordFields(args, allowed)
	if err != nil {
		t.Fatalf("exact-budget reorder: %v", err)
	}
	if got := allowed.BytesConsumed(); got != 608 {
		t.Fatalf("exact-budget reorder consumed %d bytes, want 608", got)
	}
	if got, found, fieldErr := result.FieldWithContext("a", NewEvaluationContext()); fieldErr != nil || !found || got.String() != "1" {
		t.Fatalf("reordered field = %v found=%v err=%v", got, found, fieldErr)
	}
}

func TestRecordTransformFieldsReservesCombinedWorkspaceAtomically(t *testing.T) {
	record := lazyRecordValue([]LazyRecordField{
		{Name: "a", Thunk: NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(1), nil })},
	})
	// The malformed transformation is intentional: workspace reservation
	// must happen before operation maps, indexes, and output storage are built.
	operations := ListValue(ListValue(TextValue("a"), NumberFromInt64(2)))
	args := []Value{record, operations}

	limited := NewEvaluationContextWithLimits(nil, 10, 367)
	if _, err := transformRecordFields(args, limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("one-byte-short transform error = %v, want byte limit", err)
	}
	if got := limited.BytesConsumed(); got != 32 {
		t.Fatalf("rejected transform consumed %d bytes, want only field snapshot reservation 32", got)
	}

	allowed := NewEvaluationContextWithLimits(nil, 10, 368)
	if _, err := transformRecordFields(args, allowed); err == nil || errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("exact-budget transform error = %v, want later function-type validation error", err)
	}
	if got := allowed.BytesConsumed(); got != 368 {
		t.Fatalf("transform workspace consumed %d bytes, want 368", got)
	}
}

func TestRecordFieldOrDefaultAcceptsNullAndKeepsArgumentsLazy(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{`Record.FieldOrDefault(null, "missing", 42)`, "42"},
		{`Record.FieldOrDefault(null, "missing")`, "null"},
		{`Record.FieldOrDefault([a = 1], "a", 99)`, "1"},
		{`Record.FieldOrDefault([a = 1], "missing", 99)`, "99"},
		{`Record.FieldOrDefault([a = 1], "missing")`, "null"},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}

	// A null record has no possible field match. The field-name expression is
	// therefore irrelevant and must not be forced by the lazy implementation.
	if got := evalToString(t, `Record.FieldOrDefault(null, error "field must stay lazy", 7)`); got != "7" {
		t.Fatalf("null-record default = %s, want 7", got)
	}
	// Conversely, the default is demanded for a null or missing field and its
	// error must propagate instead of being swallowed by the lookup.
	for _, source := range []string{
		`Record.FieldOrDefault(null, "a", error "default demanded")`,
		`Record.FieldOrDefault([a = 1], "missing", error "default demanded")`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected demanded default error", source)
		}
	}
}

func TestRecordFieldOrDefaultRejectsNonNullableNonRecord(t *testing.T) {
	program, diagnostics := parser.Parse(`Record.FieldOrDefault("not a record", "a", 0)`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
		t.Fatal("expected non-record argument error")
	}
}

func TestRecordHasFieldsChargesIndexAndRequestedNameBuffers(t *testing.T) {
	record, err := RecordValue(RecordField{Name: "a", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}
	args := []Value{record, ListValue(TextValue("a"))}

	limited := NewEvaluationContextWithLimits(nil, 10, 79)
	if _, err := recordHasFieldsValue(args, limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("one-byte-short HasFields error = %v, want byte limit", err)
	}
	if got := limited.BytesConsumed(); got != 0 {
		t.Fatalf("rejected HasFields consumed %d bytes, want 0", got)
	}
	// HasFields materializes the requested-name list through ListWithContext,
	// which charges one temporary Value slot (384 bytes) in addition to the
	// retained record index and requested-name buffers (80 bytes).
	const wantBytes = int64(80) + int64(unsafe.Sizeof(Value{}))
	allowed := NewEvaluationContextWithLimits(nil, 10, wantBytes)
	result, err := recordHasFieldsValue(args, allowed)
	if err != nil {
		t.Fatalf("exact-budget HasFields: %v", err)
	}
	if got := result.String(); got != "true" {
		t.Fatalf("HasFields result = %s, want true", got)
	}
	if got := allowed.BytesConsumed(); got != wantBytes {
		t.Fatalf("HasFields consumed %d bytes, want %d", got, wantBytes)
	}
}

func TestRecordFromListChargesRetainedFieldAndThunkStorage(t *testing.T) {
	args := []Value{ListValue(NumberFromInt64(7)), ListValue(TextValue("a"))}
	limited := NewEvaluationContextWithLimits(nil, 10, 143)
	if _, err := recordFromList(args, limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("one-byte-short FromList error = %v, want byte limit", err)
	}
	if got := limited.BytesConsumed(); got != 0 {
		t.Fatalf("rejected FromList consumed %d bytes, want 0", got)
	}
	// FromList also materializes the one-element name list through
	// ListWithContext, which owns a Value-sized temporary slot (384 bytes).
	// The operation's retained field/index/thunk reservation is 144 bytes.
	exactBudget := int64(144) + int64(unsafe.Sizeof(Value{}))
	allowed := NewEvaluationContextWithLimits(nil, 10, exactBudget)
	result, err := recordFromList(args, allowed)
	if err != nil {
		t.Fatalf("exact-budget FromList: %v", err)
	}
	if got := allowed.BytesConsumed(); got != exactBudget {
		t.Fatalf("FromList consumed %d bytes, want %d", got, exactBudget)
	}
	if value, found, fieldErr := result.FieldWithContext("a", NewEvaluationContext()); fieldErr != nil || !found || value.String() != "7" {
		t.Fatalf("FromList field = %v found=%v err=%v", value, found, fieldErr)
	}
}

func TestRecordToTableChargesRowRecordBeforeAllocation(t *testing.T) {
	var calls int
	record := lazyRecordValue([]LazyRecordField{{
		Name: "a",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			calls++
			return NumberFromInt64(7), nil
		}),
	}})
	iterator := &recordTableIterator{record: record}
	limited := NewEvaluationContextWithLimits(nil, 10, 351)
	if _, ok, err := iterator.Next(limited); !errors.Is(err, ErrEvaluationByteLimit) || ok {
		t.Fatalf("one-byte-short ToTable row = ok:%v err:%v, want byte-limit error", ok, err)
	}
	if got := limited.BytesConsumed(); got != 0 {
		t.Fatalf("rejected ToTable row consumed %d bytes, want 0", got)
	}
	if iterator.index != 0 {
		t.Fatalf("iterator advanced to %d after rejected row", iterator.index)
	}

	allowed := NewEvaluationContextWithLimits(nil, 10, 352)
	row, ok, err := iterator.Next(allowed)
	if err != nil || !ok {
		t.Fatalf("exact-budget ToTable row: ok=%v err=%v", ok, err)
	}
	if got := allowed.BytesConsumed(); got != 352 {
		t.Fatalf("ToTable row consumed %d bytes, want 352", got)
	}
	if calls != 1 {
		t.Fatalf("source field evaluated %d times, want once", calls)
	}
	if got, found, fieldErr := row.FieldWithContext("Value", NewEvaluationContext()); fieldErr != nil || !found || got.String() != "7" {
		t.Fatalf("row Value = %v found=%v err=%v", got, found, fieldErr)
	}
}

func TestRecordFromMaterializedTableReservesExactFieldCapacity(t *testing.T) {
	row, err := RecordValue(
		RecordField{Name: "Name", Value: TextValue("a")},
		RecordField{Name: "Value", Value: NumberFromInt64(1)},
	)
	if err != nil {
		t.Fatal(err)
	}
	table, err := NewTable([]TableColumn{{Name: "Name"}, {Name: "Value"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}

	ctx := NewEvaluationContextWithLimits(nil, 10, 113)
	result, err := recordFromTable([]Value{TableValue(table)}, ctx)
	if err != nil {
		t.Fatalf("exact-budget conversion failed: %v", err)
	}
	if got := ctx.BytesConsumed(); got != 113 {
		t.Fatalf("bytes consumed = %d, want 113", got)
	}
	if value, found, fieldErr := result.FieldWithContext("a", NewEvaluationContext()); fieldErr != nil || !found || value.String() != "1" {
		t.Fatalf("converted field = %v, found=%v, err=%v", value, found, fieldErr)
	}

	ctx = NewEvaluationContextWithLimits(nil, 10, 112)
	if _, err := recordFromTable([]Value{TableValue(table)}, ctx); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("one-byte-short conversion error = %v, want byte-limit error", err)
	}
	// The exact-capacity reservation is provisional until the record is
	// published. A later field-name reservation failure rolls it back.
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed after rejected field name = %d, want 0", got)
	}
}

func TestRecordFromTableFastPathValidatesDeclaredColumnType(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	row := mustRecord(t, RecordField{Name: "Value", Value: TextValue("not a number")})

	_, err := NewTable([]TableColumn{{
		Name: "Value", TypeName: "number", Type: &number,
	}}, []Value{row})
	if !errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("typed materialized table error = %v, want type mismatch", err)
	}
}

func TestRecordFromTableReservesFieldBeforeForcingLazyValue(t *testing.T) {
	var valueCalls int
	row := lazyRecordValue([]LazyRecordField{
		{Name: "Name", Thunk: NewThunk(func(*EvaluationContext) (Value, error) { return TextValue("a"), nil })},
		{Name: "Value", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			valueCalls++
			return NumberFromInt64(7), nil
		})},
	})
	table, err := NewLazyTable([]TableColumn{{Name: "Name"}, {Name: "Value"}}, func() (TableRowIterator, error) {
		return &conversionErrorIterator{rows: []Value{row}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	limited := NewEvaluationContextWithLimits(nil, 10, 112)
	if _, err := recordFromTable([]Value{TableValue(table)}, limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("one-byte-short FromTable error = %v, want byte limit", err)
	}
	if valueCalls != 0 {
		t.Fatalf("Value thunk ran %d times after field-storage rejection, want 0", valueCalls)
	}
	if got := limited.BytesConsumed(); got != 0 {
		t.Fatalf("rejected field reservation consumed %d bytes, want 0", got)
	}

	// A lazy table also needs a retained schema lookup index (128 bytes)
	// before row normalization. The 113-byte exact field-capacity boundary
	// is covered by TestRecordFromMaterializedTableReservesExactFieldCapacity;
	// this case focuses on keeping Value lazy until its field storage is ready.
	allowed := NewEvaluationContextWithLimits(nil, 10, 1<<20)
	result, err := recordFromTable([]Value{TableValue(table)}, allowed)
	if err != nil {
		t.Fatalf("FromTable with lazy schema budget: %v", err)
	}
	if valueCalls != 1 {
		t.Fatalf("Value thunk ran %d times, want 1", valueCalls)
	}
	if value, found, fieldErr := result.FieldWithContext("a", NewEvaluationContext()); fieldErr != nil || !found || value.String() != "7" {
		t.Fatalf("converted field = %v found=%v err=%v", value, found, fieldErr)
	}
}

func TestRecordToTableReservesRowBeforeForcingLazyField(t *testing.T) {
	var calls int
	record := lazyRecordValue([]LazyRecordField{{
		Name: "answer",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			calls++
			return NumberFromInt64(42), nil
		}),
	}})
	result, err := recordToTable([]Value{record}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	table, ok := result.Table()
	if !ok {
		t.Fatal("Record.ToTable did not return a table")
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	validator, ok := iterator.(*validatingTableIterator)
	if !ok {
		t.Fatalf("Record.ToTable iterator type=%T, want *validatingTableIterator", iterator)
	}
	if validator.normalizeRows {
		t.Fatalf("Record.ToTable validator unexpectedly normalizes rows; inner type=%T", validator.inner)
	}

	limited := NewEvaluationContextWithLimits(nil, 10, 175)
	if _, more, err := iterator.Next(limited); !errors.Is(err, ErrEvaluationByteLimit) || more {
		t.Fatalf("under-budget Next = more %v, err %v; want byte limit", more, err)
	}
	if calls != 0 {
		t.Fatalf("lazy field evaluated %d times after row reservation failure, want 0", calls)
	}
	if got := limited.BytesConsumed(); got != 0 {
		t.Fatalf("rejected row reservation consumed %d bytes, want 0", got)
	}

	allowed := NewEvaluationContextWithLimits(nil, 10, 176)
	row, more, err := iterator.Next(allowed)
	if err != nil || !more {
		t.Fatalf("exact-budget retry: more=%v err=%v", more, err)
	}
	if calls != 1 {
		t.Fatalf("lazy field evaluated %d times, want 1", calls)
	}
	value, found, fieldErr := row.FieldWithContext("Value", NewEvaluationContext())
	if fieldErr != nil || !found || value.String() != "42" {
		t.Fatalf("row Value = %v found=%v err=%v", value, found, fieldErr)
	}
}

func TestRecordFromTableReleasesUnpublishedReservationsOnMalformedRow(t *testing.T) {
	first, err := RecordValue(
		RecordField{Name: "Name", Value: TextValue("first")},
		RecordField{Name: "Value", Value: NumberFromInt64(1)},
	)
	if err != nil {
		t.Fatal(err)
	}
	second, err := RecordValue(
		RecordField{Name: "Name", Value: TextValue("second")},
	)
	if err != nil {
		t.Fatal(err)
	}
	table, err := NewLazyTable(
		[]TableColumn{{Name: "Name", TypeName: "text"}, {Name: "Value", TypeName: "any"}},
		func() (TableRowIterator, error) {
			return &sliceTableIterator{rows: []Value{first, second}}, nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	// The source Records own their field views. Keep those input allocations
	// outside the unpublished Record.FromTable output transaction.
	for _, row := range []Value{first, second} {
		if _, fieldErr := row.FieldsWithContext(ctx); fieldErr != nil {
			t.Fatalf("prepare source row fields: %v", fieldErr)
		}
	}
	inputBytes := ctx.BytesConsumed()

	// Probe the public iterator boundary independently of Record.FromTable.
	// This distinguishes a schema-normalization bypass from a conversion-layer
	// field lookup issue without consuming the iterator used by the conversion.
	probe, probeErr := table.Iterate()
	if probeErr != nil {
		t.Fatal(probeErr)
	}
	probeValidator, ok := probe.(*validatingTableIterator)
	if !ok {
		t.Fatalf("malformed-row iterator type=%T, want *validatingTableIterator", probe)
	}
	if !probeValidator.normalizeRows {
		t.Fatalf("malformed-row validator skipped normalization; inner type=%T columns=%#v", probeValidator.inner, table.columns)
	}
	if _, firstMore, firstErr := probe.Next(NewEvaluationContext()); firstErr != nil || !firstMore {
		_ = probe.Close()
		t.Fatalf("first valid row: more=%v err=%v, want one row before malformed input", firstMore, firstErr)
	}
	_, probeMore, probeNextErr := probe.Next(NewEvaluationContext())
	_ = probe.Close()
	if probeNextErr == nil || probeMore {
		t.Fatalf("malformed second row crossed iterator validation: more=%v err=%v inner=%T columns=%#v", probeMore, probeNextErr, probeValidator.inner, table.columns)
	}

	_, err = recordFromTable([]Value{TableValue(table)}, ctx)
	if err == nil {
		t.Fatal("Record.FromTable succeeded with a row missing Value")
	}
	if got := ctx.BytesConsumed(); got != inputBytes {
		t.Fatalf("failed conversion retained %d bytes, want input-owned baseline %d", got, inputBytes)
	}
}

func TestRecordFromTableAcceptsExplicitNullValueInOptionalSchema(t *testing.T) {
	row, err := RecordValue(
		RecordField{Name: "Name", Value: TextValue("nullable")},
		RecordField{Name: "Value", Value: NullValue()},
	)
	if err != nil {
		t.Fatal(err)
	}
	table, err := NewLazyTable(
		[]TableColumn{{Name: "Name", TypeName: "text"}, {Name: "Value", TypeName: "any"}},
		func() (TableRowIterator, error) {
			return &sliceTableIterator{rows: []Value{row}}, nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	result, err := recordFromTable([]Value{TableValue(table)}, NewEvaluationContext())
	if err != nil {
		t.Fatalf("Record.FromTable rejected an explicitly present null Value: %v", err)
	}
	value, found, err := result.FieldWithContext("nullable", NewEvaluationContext())
	if err != nil || !found || value.Kind() != KindNull {
		t.Fatalf("converted Value = %v found=%v err=%v, want explicit null", value, found, err)
	}
}

func TestRecordFromTableReleasesUnpublishedReservationsOnDuplicateName(t *testing.T) {
	rows := make([]Value, 2)
	for i := range rows {
		row, err := RecordValue(
			RecordField{Name: "Name", Value: TextValue("duplicate")},
			RecordField{Name: "Value", Value: NumberFromInt64(int64(i))},
		)
		if err != nil {
			t.Fatal(err)
		}
		rows[i] = row
	}
	table, err := NewTable([]TableColumn{{Name: "Name"}, {Name: "Value"}}, rows)
	if err != nil {
		t.Fatal(err)
	}

	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	_, err = recordFromTable([]Value{TableValue(table)}, ctx)
	if err == nil {
		t.Fatal("Record.FromTable succeeded with duplicate field names")
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("duplicate-name failure retained %d budget bytes, want 0", got)
	}
}

func TestRecordFromTableReleasesUnpublishedReservationsOnLazyValueFailure(t *testing.T) {
	fieldErr := errors.New("Record.FromTable lazy Value failure")
	row := lazyRecordValue([]LazyRecordField{
		{Name: "Name", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return TextValue("answer"), nil
		})},
		{Name: "Value", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return Value{}, fieldErr
		})},
	})
	table, err := NewTable([]TableColumn{{Name: "Name"}, {Name: "Value"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}

	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	_, err = recordFromTable([]Value{TableValue(table)}, ctx)
	if !errors.Is(err, fieldErr) {
		t.Fatalf("conversion error = %v, want lazy field error", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("lazy Value failure retained %d budget bytes, want 0", got)
	}
}

type recordFromTableCloseFailureIterator struct {
	row      Value
	yielded  bool
	closeErr error
}

func (it *recordFromTableCloseFailureIterator) Next(*EvaluationContext) (Value, bool, error) {
	if it.yielded {
		return Value{}, false, nil
	}
	it.yielded = true
	return it.row, true, nil
}

func (it *recordFromTableCloseFailureIterator) Close() error { return it.closeErr }

func (it *recordFromTableCloseFailureIterator) tableIteratorCleanupPending() bool { return false }

func TestRecordFromTableReleasesReservationsWhenIteratorCloseFails(t *testing.T) {
	row, err := RecordValue(
		RecordField{Name: "Name", Value: TextValue("answer")},
		RecordField{Name: "Value", Value: NumberFromInt64(42)},
	)
	if err != nil {
		t.Fatal(err)
	}
	closeErr := errors.New("source close failed")
	table := &Table{
		columns: []TableColumn{{Name: "Name"}, {Name: "Value"}},
		iteratorFactory: func() (TableRowIterator, error) {
			return &recordFromTableCloseFailureIterator{row: row, closeErr: closeErr}, nil
		},
	}
	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	_, err = recordFromTable([]Value{TableValue(table)}, ctx)
	if !errors.Is(err, closeErr) {
		t.Fatalf("conversion error = %v, want close error", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("close failure retained %d reservation bytes, want 0", got)
	}
}

func TestRecordTableRoundTripPreservesOrderNullAndCaseDistinctNames(t *testing.T) {
	original, err := RecordValue(
		RecordField{Name: "A", Value: NullValue()},
		RecordField{Name: "a", Value: NumberFromInt64(7)},
		RecordField{Name: "tail", Value: TextValue("done")},
	)
	if err != nil {
		t.Fatal(err)
	}
	tableValue, err := recordToTable([]Value{original}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	table, ok := tableValue.Table()
	if !ok {
		t.Fatal("Record.ToTable did not return a table")
	}
	if got := table.ColumnNames(); len(got) != 2 || got[0] != "Name" || got[1] != "Value" {
		t.Fatalf("Record.ToTable columns = %v", got)
	}
	ctx := NewEvaluationContext()
	converted, err := recordFromTable([]Value{tableValue}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := converted.String(), original.String(); got != want {
		t.Fatalf("round trip = %s, want %s", got, want)
	}
	fields := converted.record
	if converted.Kind() != KindRecord {
		t.Fatal("Record.FromTable result is not a record")
	}
	if len(fields) != 3 || fields[0].Name != "A" || fields[1].Name != "a" || fields[2].Name != "tail" {
		t.Fatalf("round-trip field order/names = %#v", fields)
	}
	if fields[0].Value.Kind() != KindNull {
		t.Fatalf("first value = %v, want null", fields[0].Value)
	}
}

func TestRecordTableRoundTripPreservesEmptyRecord(t *testing.T) {
	original, err := RecordValue()
	if err != nil {
		t.Fatal(err)
	}
	tableValue, err := recordToTable([]Value{original}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	table, ok := tableValue.Table()
	if !ok {
		t.Fatal("Record.ToTable did not return a table")
	}
	if got := table.ColumnNames(); len(got) != 2 || got[0] != "Name" || got[1] != "Value" {
		t.Fatalf("empty Record.ToTable columns = %v", got)
	}
	converted, err := recordFromTable([]Value{tableValue}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if got := converted.String(); got != "[]" {
		t.Fatalf("empty round trip = %s, want []", got)
	}
}

func TestRecordTableRoundTripDeterministicGeneratedRecords(t *testing.T) {
	rng := rand.New(rand.NewSource(120))
	for sample := 0; sample < 128; sample++ {
		fieldCount := rng.Intn(17)
		fields := make([]RecordField, fieldCount)
		for fieldIndex := range fields {
			name := fmt.Sprintf("field_%02d", fieldIndex)
			switch rng.Intn(4) {
			case 0:
				fields[fieldIndex] = RecordField{Name: name, Value: NullValue()}
			case 1:
				fields[fieldIndex] = RecordField{Name: name, Value: LogicalValue(rng.Intn(2) == 1)}
			case 2:
				fields[fieldIndex] = RecordField{Name: name, Value: NumberFromInt64(int64(rng.Intn(2001) - 1000))}
			default:
				fields[fieldIndex] = RecordField{Name: name, Value: TextValue(fmt.Sprintf("value_%d_%d", sample, rng.Intn(10000)))}
			}
		}
		original, err := RecordValue(fields...)
		if err != nil {
			t.Fatalf("sample %d construct: %v", sample, err)
		}
		table, err := recordToTable([]Value{original}, NewEvaluationContext())
		if err != nil {
			t.Fatalf("sample %d Record.ToTable: %v", sample, err)
		}
		converted, err := recordFromTable([]Value{table}, NewEvaluationContext())
		if err != nil {
			t.Fatalf("sample %d Record.FromTable: %v", sample, err)
		}
		if got, want := converted.String(), original.String(); got != want {
			t.Fatalf("sample %d round trip = %s, want %s", sample, got, want)
		}
	}
}

func TestRecordReorderFieldsCombinedIndexDetectsDuplicateMissingNames(t *testing.T) {
	source := recordValueMustForP10682(RecordField{Name: "a", Value: NumberFromInt64(1)})
	for _, policy := range []string{"Ignore", "UseNull"} {
		t.Run(policy, func(t *testing.T) {
			args := []Value{source, ListValue(TextValue("missing"), TextValue("missing")), TextValue(policy)}
			if _, err := reorderRecordFields(args, NewEvaluationContext()); err == nil {
				t.Fatalf("ReorderFields accepted duplicate missing names under %s", policy)
			}
		})
	}
}

func TestRecordReorderFieldsPreservesRequestOrderWhenSortingSlots(t *testing.T) {
	source := recordValueMustForP10682(
		RecordField{Name: "a", Value: NumberFromInt64(1)},
		RecordField{Name: "b", Value: NumberFromInt64(2)},
		RecordField{Name: "c", Value: NumberFromInt64(3)},
	)
	result, err := reorderRecordFields([]Value{source, ListValue(TextValue("c"), TextValue("a"))}, NewEvaluationContext())
	if err != nil {
		t.Fatalf("ReorderFields: %v", err)
	}
	if got, want := materializedDiagnostic(t, result), "[c = 3, b = 2, a = 1]"; got != want {
		t.Fatalf("ReorderFields result = %s, want %s", got, want)
	}
}

func TestRecordReorderFieldsUseNullKeepsRequestOrderAfterSlotSort(t *testing.T) {
	source := recordValueMustForP10682(
		RecordField{Name: "a", Value: NumberFromInt64(1)},
		RecordField{Name: "b", Value: NumberFromInt64(2)},
		RecordField{Name: "c", Value: NumberFromInt64(3)},
	)
	result, err := reorderRecordFields([]Value{source, ListValue(TextValue("c"), TextValue("missing"), TextValue("a")), TextValue("UseNull")}, NewEvaluationContext())
	if err != nil {
		t.Fatalf("ReorderFields UseNull: %v", err)
	}
	if got, want := materializedDiagnostic(t, result), "[c = 3, b = 2, missing = null, a = 1]"; got != want {
		t.Fatalf("ReorderFields UseNull result = %s, want %s", got, want)
	}
}

func TestRecordReorderFieldsLargeReverseOrder(t *testing.T) {
	const count = 4096
	fields := make([]LazyRecordField, count)
	names := make([]Value, count)
	for i := 0; i < count; i++ {
		name := fmt.Sprintf("field_%04d", i)
		fields[i] = LazyRecordField{Name: name, Thunk: NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(1), nil })}
		names[count-1-i] = TextValue(name)
	}
	result, err := reorderRecordFields([]Value{lazyRecordValue(fields), ListValue(names...)}, nil)
	if err != nil {
		t.Fatalf("large reverse ReorderFields: %v", err)
	}
	backing, ok := result.recordBackingValue()
	if !ok || backing.lazyFields == nil {
		t.Fatal("ReorderFields did not return a lazy record")
	}
	if len(backing.lazyFields) != count {
		t.Fatalf("field count = %d, want %d", len(backing.lazyFields), count)
	}
	for i := 0; i < count; i++ {
		want := fmt.Sprintf("field_%04d", count-1-i)
		if got := backing.lazyFields[i].Name; got != want {
			t.Fatalf("field %d = %q, want %q", i, got, want)
		}
	}
}

func TestRecordShapeOperationsHonorCanceledContext(t *testing.T) {
	parent, cancel := context.WithCancel(context.Background())
	cancel()
	ctx := NewEvaluationContextWithLimits(parent, 100, 1<<20)
	record := lazyRecordValue([]LazyRecordField{{Name: "a", Thunk: NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(1), nil })}})
	if _, err := reorderRecordFields([]Value{record, ListValue(TextValue("a"))}, ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("ReorderFields canceled error = %v, want context.Canceled", err)
	}
	if _, err := transformRecordFields([]Value{record, ListValue(ListValue(TextValue("a"), evalWithStandardLibrary(t, "each _")))}, ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("TransformFields canceled error = %v, want context.Canceled", err)
	}
}

func TestRecordTransformFieldsCombinedIndexPreservesUseNullOrder(t *testing.T) {
	got := evalToString(t, `Record.TransformFields([present = 9], {{"missingB", each if _ = null then 2 else _ + 2}, {"missingA", each if _ = null then 1 else _ + 1}}, MissingField.UseNull)`)
	if want := `[present = 9, missingB = 2, missingA = 1]`; got != want {
		t.Fatalf("TransformFields UseNull order = %s, want %s", got, want)
	}
}

func TestRecordTransformFieldsCombinedIndexRejectsDuplicateNames(t *testing.T) {
	transform := evalWithStandardLibrary(t, "each _")
	operations := ListValue(
		ListValue(TextValue("a"), transform),
		ListValue(TextValue("a"), transform),
	)
	_, err := transformRecordFields([]Value{lazyRecordValue([]LazyRecordField{{Name: "a", Thunk: NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(1), nil })}}), operations}, NewEvaluationContext())
	if err == nil {
		t.Fatal("TransformFields accepted duplicate operations for one field")
	}
}
