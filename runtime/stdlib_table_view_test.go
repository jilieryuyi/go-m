package runtime

import (
	stdcontext "context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/semantic"
)

type tableViewRetryIterator struct {
	row        Value
	nextCalls  int
	closeCalls int
}

func (it *tableViewRetryIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextCalls == 1 {
		return Value{}, false, stdcontext.Canceled
	}
	if it.nextCalls == 2 {
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *tableViewRetryIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *tableViewRetryIterator) tableIteratorCleanupPending() bool { return false }

func tableViewTestSource(t *testing.T) *Table {
	t.Helper()
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(7)})
	if err != nil {
		t.Fatal(err)
	}
	table, err := NewTable([]TableColumn{{Name: "id", TypeName: "number"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}
	return table
}

func tableViewHandlersValue(t *testing.T, fields ...RecordField) Value {
	t.Helper()
	value, err := RecordValue(fields...)
	if err != nil {
		t.Fatal(err)
	}
	return value
}


func TestTableViewSourceIteratorFactoryRetriesTransientFailure(t *testing.T) {
	source := tableViewTestSource(t)
	factoryCalls := 0
	getRowsCalls := 0
	rows, err := NewLazyTable(source.Columns(), func() (TableRowIterator, error) {
		factoryCalls++
		if factoryCalls == 1 {
			return nil, stdcontext.Canceled
		}
		row, rowErr := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(7)})
		if rowErr != nil {
			return nil, rowErr
		}
		return &tableViewCloseTrackingIterator{row: row}, nil
	})
	if err != nil {
		t.Fatalf("NewLazyTable: %v", err)
	}
	getRows := FunctionValue(&NativeFunction{Name: "test.transientFactoryGetRows", Contextual: func([]Value, *EvaluationContext) (Value, error) {
		getRowsCalls++
		return TableValue(rows), nil
	}})
	result, err := tableView([]Value{TableValue(source), tableViewHandlersValue(t, RecordField{Name: "GetRows", Value: getRows})}, NewEvaluationContext())
	if err != nil {
		t.Fatalf("Table.View: %v", err)
	}
	view, ok := result.Table()
	if !ok {
		t.Fatal("Table.View did not return a table")
	}
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatalf("view Iterate: %v", err)
	}
	if _, rowOK, nextErr := iterator.Next(NewEvaluationContext()); rowOK || !errors.Is(nextErr, stdcontext.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want transient factory cancellation", rowOK, nextErr)
	}
	row, rowOK, nextErr := iterator.Next(NewEvaluationContext())
	if nextErr != nil || !rowOK {
		t.Fatalf("retry Next = (ok=%t, err=%v), want row", rowOK, nextErr)
	}
	id, found, fieldErr := row.FieldWithContext("id", NewEvaluationContext())
	if fieldErr != nil || !found {
		t.Fatalf("row id found=%t err=%v", found, fieldErr)
	}
	if got, _ := id.Number(); got != 7 {
		t.Fatalf("row id=%v, want 7", id)
	}
	if factoryCalls != 2 {
		t.Fatalf("source iterator factory calls=%d, want 2 (transient failure then success)", factoryCalls)
	}
	if getRowsCalls != 1 {
		t.Fatalf("GetRows calls=%d, want 1; successful source selection must survive iterator-factory retry", getRowsCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func TestTableViewDefersHandlersUntilFirstRowAndUsesConsumerContext(t *testing.T) {
	source := tableViewTestSource(t)
	accesses, reads := 0, 0
	onAccess := FunctionValue(&NativeFunction{
		Name: "test.OnAccess",
		Contextual: func(_ []Value, context *EvaluationContext) (Value, error) {
			accesses++
			if context == nil {
				t.Fatal("handler did not receive evaluation context")
			}
			return NullValue(), nil
		},
	})
	getRows := FunctionValue(&NativeFunction{
		Name: "test.GetRows",
		Contextual: func(_ []Value, context *EvaluationContext) (Value, error) {
			reads++
			if context == nil {
				t.Fatal("handler did not receive evaluation context")
			}
			return TableValue(source), nil
		},
	})
	handlers := tableViewHandlersValue(t,
		RecordField{Name: "OnAccess", Value: onAccess},
		RecordField{Name: "GetRows", Value: getRows},
	)
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	if accesses != 0 || reads != 0 {
		t.Fatalf("handlers ran during construction: access=%d rows=%d", accesses, reads)
	}
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	if accesses != 0 || reads != 0 {
		t.Fatalf("handlers ran during iterator creation: access=%d rows=%d", accesses, reads)
	}
	_, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("Next: ok=%v err=%v", ok, err)
	}
	if accesses != 1 || reads != 1 {
		t.Fatalf("handler calls access=%d rows=%d, want one each", accesses, reads)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestTableViewFallsBackToSourceWithoutGetRows(t *testing.T) {
	source := tableViewTestSource(t)
	handlers := tableViewHandlersValue(t)
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	count, err := view.CountRows(NewEvaluationContext())
	if err != nil || count != 1 {
		t.Fatalf("count=%d err=%v, want 1", count, err)
	}
	if view.Plan().Operation != "View" {
		t.Fatalf("plan operation=%q, want View", view.Plan().Operation)
	}
}

func TestTableViewRejectsHandlerSchemaMismatch(t *testing.T) {
	source := tableViewTestSource(t)
	other, err := NewTable([]TableColumn{{Name: "other", TypeName: "number"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	getRows := FunctionValue(&NativeFunction{Name: "test.GetRows", Contextual: func([]Value, *EvaluationContext) (Value, error) {
		return TableValue(other), nil
	}})
	handlers := tableViewHandlersValue(t, RecordField{Name: "GetRows", Value: getRows})
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	_, err = view.CountRows(NewEvaluationContext())
	if err == nil {
		t.Fatal("GetRows with incompatible schema was accepted")
	}
}

func TestTableViewRetriesTransientGetRowsFailure(t *testing.T) {
	source := tableViewTestSource(t)
	attempts := 0
	getRows := FunctionValue(&NativeFunction{Name: "test.GetRows", Contextual: func([]Value, *EvaluationContext) (Value, error) {
		attempts++
		if attempts == 1 {
			return Value{}, stdcontext.Canceled
		}
		return TableValue(source), nil
	}})
	handlers := tableViewHandlersValue(t, RecordField{Name: "GetRows", Value: getRows})
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = iterator.Next(NewEvaluationContext())
	if err == nil {
		t.Fatal("first GetRows call unexpectedly succeeded")
	}
	_, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next ok=%v err=%v", ok, err)
	}
	if attempts != 2 {
		t.Fatalf("GetRows attempts=%d, want 2", attempts)
	}
	_ = iterator.Close()
}

func TestTableViewRejectsNonFunctionHandler(t *testing.T) {
	source := tableViewTestSource(t)
	handlers := tableViewHandlersValue(t, RecordField{Name: "GetRows", Value: NumberFromInt64(1)})
	if _, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext()); err == nil {
		t.Fatal("non-function GetRows handler was accepted")
	}
}

func TestTableViewAvailableThroughMStandardLibrary(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.RowCount(Table.View(Table.FromRecords({[id = 7]}), []))`)
	if value.String() != "1" {
		t.Fatalf("Table.View row count=%s, want 1", value.String())
	}
}

func TestTableViewIsRegisteredAsBinaryFunction(t *testing.T) {
	library, err := NewStandardLibrary()
	if err != nil {
		t.Fatal(err)
	}
	module, ok := library["Table"]
	if !ok {
		t.Fatal("Table module is missing")
	}
	value, found := module.Field("View")
	if !found || value.Kind() != KindFunction {
		t.Fatalf("Table.View=%v found=%t, want function", value, found)
	}
}

func TestTableViewCommitsOnAccessBeforeCancellation(t *testing.T) {
	source := tableViewTestSource(t)
	host, cancel := stdcontext.WithCancel(stdcontext.Background())
	accessCalls, rowCalls := 0, 0
	onAccess := FunctionValue(&NativeFunction{
		Name: "test.OnAccessCancel",
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			accessCalls++
			cancel()
			return NullValue(), nil
		},
	})
	getRows := FunctionValue(&NativeFunction{
		Name: "test.GetRowsAfterAccessCancel",
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			rowCalls++
			return TableValue(source), nil
		},
	})
	handlers := tableViewHandlersValue(t,
		RecordField{Name: "OnAccess", Value: onAccess},
		RecordField{Name: "GetRows", Value: getRows},
	)
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	if _, _, err := iterator.Next(NewEvaluationContextWithContext(host)); !errors.Is(err, stdcontext.Canceled) {
		t.Fatalf("first Next error=%v, want context.Canceled", err)
	}
	if accessCalls != 1 || rowCalls != 0 {
		t.Fatalf("after canceled OnAccess: access=%d GetRows=%d, want 1/0", accessCalls, rowCalls)
	}

	_, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next ok=%v err=%v", ok, err)
	}
	if accessCalls != 1 || rowCalls != 1 {
		t.Fatalf("after retry: access=%d GetRows=%d, want 1/1", accessCalls, rowCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestTableViewRetainsGetRowsResultBeforeCancellation(t *testing.T) {
	source := tableViewTestSource(t)
	host, cancel := stdcontext.WithCancel(stdcontext.Background())
	rowCalls := 0
	getRows := FunctionValue(&NativeFunction{
		Name: "test.GetRowsCancel",
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			rowCalls++
			cancel()
			return TableValue(source), nil
		},
	})
	handlers := tableViewHandlersValue(t, RecordField{Name: "GetRows", Value: getRows})
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	if _, _, err := iterator.Next(NewEvaluationContextWithContext(host)); !errors.Is(err, stdcontext.Canceled) {
		t.Fatalf("first Next error=%v, want context.Canceled", err)
	}
	if rowCalls != 1 {
		t.Fatalf("GetRows calls after cancellation=%d, want 1", rowCalls)
	}

	_, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next ok=%v err=%v", ok, err)
	}
	if rowCalls != 1 {
		t.Fatalf("GetRows calls after retry=%d, want exactly 1", rowCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

type tableViewContextualTestEvaluator struct {
	evaluate func(*EvaluationContext) (Value, error)
}

func (e tableViewContextualTestEvaluator) Evaluate(ast.Expr, *Environment) (Value, error) {
	return e.evaluate(NewEvaluationContext())
}

func (e tableViewContextualTestEvaluator) EvaluateWithContext(_ ast.Expr, _ *Environment, context *EvaluationContext) (Value, error) {
	return e.evaluate(context)
}

func tableViewTestClosure(evaluate func(*EvaluationContext) (Value, error)) Value {
	closure, err := NewClosure(
		&ast.FunctionExpr{Body: &ast.Identifier{Name: "body"}},
		NewEnvironment(nil),
		tableViewContextualTestEvaluator{evaluate: evaluate},
	)
	if err != nil {
		panic(err)
	}
	return FunctionValue(closure)
}

func TestTableViewClosureOnAccessCommitsBeforeCancellation(t *testing.T) {
	source := tableViewTestSource(t)
	host, cancel := stdcontext.WithCancel(stdcontext.Background())
	accessCalls, rowCalls := 0, 0
	onAccess := tableViewTestClosure(func(*EvaluationContext) (Value, error) {
		accessCalls++
		cancel()
		return NullValue(), nil
	})
	getRows := FunctionValue(&NativeFunction{
		Name: "test.GetRowsAfterClosureAccessCancel",
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			rowCalls++
			return TableValue(source), nil
		},
	})
	handlers := tableViewHandlersValue(t,
		RecordField{Name: "OnAccess", Value: onAccess},
		RecordField{Name: "GetRows", Value: getRows},
	)
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := iterator.Next(NewEvaluationContextWithContext(host)); !errors.Is(err, stdcontext.Canceled) {
		t.Fatalf("first Next error=%v, want context.Canceled", err)
	}
	if accessCalls != 1 || rowCalls != 0 {
		t.Fatalf("after canceled closure OnAccess: access=%d GetRows=%d, want 1/0", accessCalls, rowCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || !ok {
		t.Fatalf("retry Next ok=%v err=%v", ok, err)
	}
	if accessCalls != 1 || rowCalls != 1 {
		t.Fatalf("after retry: access=%d GetRows=%d, want 1/1", accessCalls, rowCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestTableViewClosureGetRowsCommitsBeforeCancellation(t *testing.T) {
	source := tableViewTestSource(t)
	host, cancel := stdcontext.WithCancel(stdcontext.Background())
	rowCalls := 0
	getRows := tableViewTestClosure(func(*EvaluationContext) (Value, error) {
		rowCalls++
		cancel()
		return TableValue(source), nil
	})
	handlers := tableViewHandlersValue(t, RecordField{Name: "GetRows", Value: getRows})
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := iterator.Next(NewEvaluationContextWithContext(host)); !errors.Is(err, stdcontext.Canceled) {
		t.Fatalf("first Next error=%v, want context.Canceled", err)
	}
	if rowCalls != 1 {
		t.Fatalf("GetRows calls after cancellation=%d, want 1", rowCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || !ok {
		t.Fatalf("retry Next ok=%v err=%v", ok, err)
	}
	if rowCalls != 1 {
		t.Fatalf("GetRows calls after retry=%d, want exactly 1", rowCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

func tableViewTestTypedClosure(returnType ast.TypeExpr, evaluate func(*EvaluationContext) (Value, error)) Value {
	closure, err := NewClosure(
		&ast.FunctionExpr{Body: &ast.Identifier{Name: "body"}, ReturnType: returnType},
		NewEnvironment(nil),
		tableViewContextualTestEvaluator{evaluate: evaluate},
	)
	if err != nil {
		panic(err)
	}
	return FunctionValue(closure)
}

func TestTableViewTypedClosureOnAccessCommitsBeforeCancellation(t *testing.T) {
	source := tableViewTestSource(t)
	host, cancel := stdcontext.WithCancel(stdcontext.Background())
	accessCalls := 0
	onAccess := tableViewTestTypedClosure(&ast.PrimitiveType{Name: "number"}, func(*EvaluationContext) (Value, error) {
		accessCalls++
		cancel()
		return NumberFromInt64(1), nil
	})
	handlers := tableViewHandlersValue(t, RecordField{Name: "OnAccess", Value: onAccess})
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := iterator.Next(NewEvaluationContextWithContext(host)); !errors.Is(err, stdcontext.Canceled) {
		t.Fatalf("first Next error=%v, want context.Canceled", err)
	}
	if accessCalls != 1 {
		t.Fatalf("OnAccess calls after cancellation=%d, want 1", accessCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || !ok {
		t.Fatalf("retry Next ok=%v err=%v", ok, err)
	}
	if accessCalls != 1 {
		t.Fatalf("OnAccess calls after retry=%d, want exactly 1", accessCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestTableViewTypedClosureGetRowsCommitsBeforeCancellation(t *testing.T) {
	source := tableViewTestSource(t)
	host, cancel := stdcontext.WithCancel(stdcontext.Background())
	rowCalls := 0
	returnType := &ast.TableType{Row: &ast.RecordType{Fields: []*ast.RecordTypeField{{
		Name: &ast.Identifier{Name: "id"},
		Type: &ast.PrimitiveType{Name: "number"},
	}}}}
	getRows := tableViewTestTypedClosure(returnType, func(*EvaluationContext) (Value, error) {
		rowCalls++
		cancel()
		return TableValue(source), nil
	})
	handlers := tableViewHandlersValue(t, RecordField{Name: "GetRows", Value: getRows})
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	if _, _, err := iterator.Next(NewEvaluationContextWithContext(host)); !errors.Is(err, stdcontext.Canceled) {
		t.Fatalf("first Next error=%v, want context.Canceled", err)
	}
	if rowCalls != 1 {
		t.Fatalf("GetRows calls after cancellation=%d, want 1", rowCalls)
	}

	_, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next ok=%v err=%v", ok, err)
	}
	if rowCalls != 1 {
		t.Fatalf("GetRows calls after retry=%d, want exactly 1", rowCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestTableViewTypedClosureGetRowsEmptyTableCommitsBeforeCancellation(t *testing.T) {
	source := tableViewTestSource(t)
	empty, err := NewTable(source.Columns(), nil)
	if err != nil {
		t.Fatal(err)
	}
	host, cancel := stdcontext.WithCancel(stdcontext.Background())
	rowCalls := 0
	returnType := &ast.TableType{Row: &ast.RecordType{Fields: []*ast.RecordTypeField{{
		Name: &ast.Identifier{Name: "id"},
		Type: &ast.PrimitiveType{Name: "number"},
	}}}}
	getRows := tableViewTestTypedClosure(returnType, func(*EvaluationContext) (Value, error) {
		rowCalls++
		cancel()
		return TableValue(empty), nil
	})
	handlers := tableViewHandlersValue(t, RecordField{Name: "GetRows", Value: getRows})
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	if _, _, err := iterator.Next(NewEvaluationContextWithContext(host)); !errors.Is(err, stdcontext.Canceled) {
		t.Fatalf("first Next error=%v, want context.Canceled", err)
	}
	if rowCalls != 1 {
		t.Fatalf("GetRows calls after cancellation=%d, want 1", rowCalls)
	}

	_, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || ok {
		t.Fatalf("retry Next ok=%v err=%v, want clean EOF", ok, err)
	}
	if rowCalls != 1 {
		t.Fatalf("GetRows calls after retry=%d, want exactly 1", rowCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestTableViewSchemaComparisonPreservesNullableColumnTypes(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	nullableNumber := semantic.NullableType(number)
	base := []TableColumn{{Name: "id", Type: &number}}
	same := []TableColumn{{Name: "id", Type: &number}}
	nullable := []TableColumn{{Name: "id", Type: &nullableNumber}}

	if !sameTableSchema(base, same) {
		t.Fatal("identical structural column types were rejected")
	}
	if sameTableSchema(base, nullable) {
		t.Fatal("nullable column type was treated as identical to non-nullable number")
	}
	if !sameTableSchema(nullable, []TableColumn{{Name: "id", Type: &nullableNumber}}) {
		t.Fatal("identical nullable column types were rejected")
	}
}

func TestTableViewSchemaComparisonPreservesNestedOptionalRecordFields(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	required := semantic.Type{
		Kind:   semantic.TypeRecord,
		Fields: []semantic.TypeField{{Name: "code", Type: number}},
	}
	optional := semantic.Type{
		Kind:   semantic.TypeRecord,
		Fields: []semantic.TypeField{{Name: "code", Type: number, Optional: true}},
	}
	requiredColumn := []TableColumn{{Name: "payload", Type: &required}}
	optionalColumn := []TableColumn{{Name: "payload", Type: &optional}}

	if !sameTableSchema(requiredColumn, []TableColumn{{Name: "payload", Type: &required}}) {
		t.Fatal("identical nested record schema was rejected")
	}
	if sameTableSchema(requiredColumn, optionalColumn) {
		t.Fatal("nested optional field difference was ignored")
	}
	if sameTableSchema(optionalColumn, requiredColumn) {
		t.Fatal("nested required field difference was ignored")
	}
}

func TestTableConstructorNormalizesNullableColumnTypeName(t *testing.T) {
	nullableNumber := semantic.NullableType(semantic.Type{Kind: semantic.TypePrimitive, Name: "number"})
	table, err := NewTable([]TableColumn{{Name: "value", Type: &nullableNumber}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	columns := table.Columns()
	if len(columns) != 1 {
		t.Fatalf("column count=%d, want 1", len(columns))
	}
	if columns[0].TypeName != nullableNumber.String() {
		t.Fatalf("TypeName=%q, want %q", columns[0].TypeName, nullableNumber.String())
	}
}

func TestTableViewCloseBeforeFirstReadReleasesDeferredState(t *testing.T) {
	source := tableViewTestSource(t)
	handlerCalls := 0
	handler := FunctionValue(&NativeFunction{Name: "test.unused", Contextual: func([]Value, *EvaluationContext) (Value, error) {
		handlerCalls++
		return NullValue(), nil
	}})
	handlers := tableViewHandlersValue(t,
		RecordField{Name: "OnAccess", Value: handler},
		RecordField{Name: "GetRows", Value: handler},
	)
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	state, ok := unwrapValidatingTableIterator(iterator).(*tableViewIterator)
	if !ok {
		t.Fatalf("iterator type=%T, want *tableViewIterator", iterator)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if state.source != nil || state.rows != nil || state.inner != nil || state.handlers.onAccess.IsValid() || state.handlers.getRows.IsValid() {
		t.Fatal("Close retained source, rows, inner iterator, or callback references")
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("Next after Close ok=%v err=%v, want closed EOF", ok, err)
	}
	if handlerCalls != 0 {
		t.Fatalf("handler calls=%d, want 0 before first read", handlerCalls)
	}
}

func TestTableViewCloseAfterCanceledInitializationReleasesDeferredState(t *testing.T) {
	source := tableViewTestSource(t)
	host, cancel := stdcontext.WithCancel(stdcontext.Background())
	accessCalls, rowCalls := 0, 0
	onAccess := FunctionValue(&NativeFunction{Name: "test.cancelOnAccess", Contextual: func([]Value, *EvaluationContext) (Value, error) {
		accessCalls++
		cancel()
		return NullValue(), nil
	}})
	getRows := FunctionValue(&NativeFunction{Name: "test.mustNotRunAfterCanceledAccess", Contextual: func([]Value, *EvaluationContext) (Value, error) {
		rowCalls++
		return TableValue(source), nil
	}})
	handlers := tableViewHandlersValue(t,
		RecordField{Name: "OnAccess", Value: onAccess},
		RecordField{Name: "GetRows", Value: getRows},
	)
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	state, ok := unwrapValidatingTableIterator(iterator).(*tableViewIterator)
	if !ok {
		t.Fatalf("iterator type=%T, want *tableViewIterator", iterator)
	}

	if _, _, err := iterator.Next(NewEvaluationContextWithContext(host)); !errors.Is(err, stdcontext.Canceled) {
		t.Fatalf("Next error=%v, want context.Canceled", err)
	}
	if accessCalls != 1 || rowCalls != 0 {
		t.Fatalf("callback calls after cancellation access=%d rows=%d, want 1/0", accessCalls, rowCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if state.source != nil || state.rows != nil || state.inner != nil || state.handlers.onAccess.IsValid() || state.handlers.getRows.IsValid() {
		t.Fatal("Close retained source, rows, inner iterator, or callback references")
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("Next after Close ok=%v err=%v, want closed EOF", ok, err)
	}
	if accessCalls != 1 || rowCalls != 0 {
		t.Fatalf("callbacks replayed after Close: access=%d rows=%d", accessCalls, rowCalls)
	}
}

func TestTableViewRetainsOpenedRowIteratorAcrossCancellation(t *testing.T) {
	source := tableViewTestSource(t)
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(42)})
	if err != nil {
		t.Fatal(err)
	}
	inner := &tableViewRetryIterator{row: row}
	factoryCalls := 0
	lazyRows, err := NewLazyTable(source.Columns(), func() (TableRowIterator, error) {
		factoryCalls++
		return inner, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	getRowsCalls := 0
	getRows := FunctionValue(&NativeFunction{Name: "test.lazyGetRows", Contextual: func([]Value, *EvaluationContext) (Value, error) {
		getRowsCalls++
		return TableValue(lazyRows), nil
	}})
	handlers := tableViewHandlersValue(t, RecordField{Name: "GetRows", Value: getRows})
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	if _, ok, err := iterator.Next(NewEvaluationContext()); !errors.Is(err, stdcontext.Canceled) || ok {
		t.Fatalf("first Next ok=%v err=%v, want cancellation", ok, err)
	}
	if factoryCalls != 1 || getRowsCalls != 1 || inner.nextCalls != 1 {
		t.Fatalf("after cancellation factory=%d GetRows=%d inner.Next=%d, want 1/1/1", factoryCalls, getRowsCalls, inner.nextCalls)
	}

	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next row=%v ok=%v err=%v", got, ok, err)
	}
	fields, ok := got.Fields()
	if !ok || len(fields) != 1 || fields[0].Value.String() != "42" {
		t.Fatalf("retry row=%v, want [id = 42]", got)
	}
	if factoryCalls != 1 || getRowsCalls != 1 || inner.nextCalls != 2 {
		t.Fatalf("after retry factory=%d GetRows=%d inner.Next=%d, want 1/1/2", factoryCalls, getRowsCalls, inner.nextCalls)
	}

	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF Next ok=%v err=%v", ok, err)
	}
	if inner.closeCalls != 1 {
		t.Fatalf("inner Close calls=%d, want exactly 1", inner.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close after EOF: %v", err)
	}
	if inner.closeCalls != 1 {
		t.Fatalf("inner Close calls after repeated close=%d, want 1", inner.closeCalls)
	}
}

func TestTableViewTypedClosureGetRowsPreservesNullableColumnType(t *testing.T) {
	nullableNumber := semantic.NullableType(semantic.Type{Kind: semantic.TypePrimitive, Name: "number"})
	row, err := RecordValue(RecordField{Name: "value", Value: NullValue()})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := NewTable([]TableColumn{{Name: "value", Type: &nullableNumber}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}
	source, err := NewTable(rows.Columns(), nil)
	if err != nil {
		t.Fatal(err)
	}
	returnType := &ast.TableType{Row: &ast.RecordType{Fields: []*ast.RecordTypeField{{
		Name: &ast.Identifier{Name: "value"},
		Type: &ast.NullableType{Inner: &ast.PrimitiveType{Name: "number"}},
	}}}}
	calls := 0
	getRows := tableViewTestTypedClosure(returnType, func(*EvaluationContext) (Value, error) {
		calls++
		return TableValue(rows), nil
	})
	handlers := tableViewHandlersValue(t, RecordField{Name: "GetRows", Value: getRows})
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("Next row=%v ok=%v err=%v", got, ok, err)
	}
	value, found, err := got.FieldWithContext("value", NewEvaluationContext())
	if err != nil || !found || value.Kind() != KindNull {
		t.Fatalf("nullable field value=%v found=%v err=%v, want null", value, found, err)
	}
	if calls != 1 {
		t.Fatalf("GetRows calls=%d, want 1", calls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF ok=%v err=%v", ok, err)
	}
}

func TestTableViewTypedClosureGetRowsPreservesNestedOptionalRecordField(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	payloadType := semantic.Type{
		Kind:   semantic.TypeRecord,
		Fields: []semantic.TypeField{{Name: "code", Type: number, Optional: true}},
	}
	payload, err := RecordValue()
	if err != nil {
		t.Fatal(err)
	}
	row, err := RecordValue(RecordField{Name: "payload", Value: payload})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := NewTable([]TableColumn{{Name: "payload", Type: &payloadType}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}
	source, err := NewTable(rows.Columns(), nil)
	if err != nil {
		t.Fatal(err)
	}
	returnType := &ast.TableType{Row: &ast.RecordType{Fields: []*ast.RecordTypeField{{
		Name: &ast.Identifier{Name: "payload"},
		Type: &ast.RecordType{Fields: []*ast.RecordTypeField{{
			Name:     &ast.Identifier{Name: "code"},
			Type:     &ast.PrimitiveType{Name: "number"},
			Optional: true,
		}}},
	}}}}
	calls := 0
	getRows := tableViewTestTypedClosure(returnType, func(*EvaluationContext) (Value, error) {
		calls++
		return TableValue(rows), nil
	})
	handlers := tableViewHandlersValue(t, RecordField{Name: "GetRows", Value: getRows})
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("Next row=%v ok=%v err=%v", got, ok, err)
	}
	gotPayload, found, err := got.FieldWithContext("payload", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("payload found=%v err=%v", found, err)
	}
	fields, ok := gotPayload.Fields()
	if !ok || len(fields) != 0 {
		t.Fatalf("payload fields=%v, want empty record with omitted optional code", fields)
	}
	if calls != 1 {
		t.Fatalf("GetRows calls=%d, want 1", calls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF ok=%v err=%v", ok, err)
	}
}

type tableViewPermanentErrorIterator struct {
	err        error
	closeErr   error
	nextCalls  int
	closeCalls int
}

func (it *tableViewPermanentErrorIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	return Value{}, false, it.err
}

func (it *tableViewPermanentErrorIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *tableViewPermanentErrorIterator) tableIteratorCleanupPending() bool { return false }

func TestTableViewPermanentIteratorErrorClosesAndReplaysTerminalResult(t *testing.T) {
	source := tableViewTestSource(t)
	permanentErr := fmt.Errorf("source corruption")
	closeErr := fmt.Errorf("source cleanup failed")
	inner := &tableViewPermanentErrorIterator{err: permanentErr, closeErr: closeErr}
	rows, err := NewLazyTable(source.Columns(), func() (TableRowIterator, error) { return inner, nil })
	if err != nil {
		t.Fatal(err)
	}
	getRows := FunctionValue(&NativeFunction{Name: "test.permanentGetRows", Contextual: func([]Value, *EvaluationContext) (Value, error) {
		return TableValue(rows), nil
	}})
	handlers := tableViewHandlersValue(t, RecordField{Name: "GetRows", Value: getRows})
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(firstErr, permanentErr) || !errors.Is(firstErr, closeErr) {
		t.Fatalf("first Next ok=%v err=%v, want permanent and close errors", ok, firstErr)
	}
	if inner.nextCalls != 1 || inner.closeCalls != 1 {
		t.Fatalf("after permanent error Next=%d Close=%d, want 1/1", inner.nextCalls, inner.closeCalls)
	}
	_, ok, retryErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(retryErr, permanentErr) || !errors.Is(retryErr, closeErr) {
		t.Fatalf("retry Next ok=%v err=%v, want same terminal causes", ok, retryErr)
	}
	if inner.nextCalls != 1 || inner.closeCalls != 1 {
		t.Fatalf("terminal replay repeated source work: Next=%d Close=%d", inner.nextCalls, inner.closeCalls)
	}
}

func TestTableViewPermanentGetRowsErrorIsNotReplayed(t *testing.T) {
	source := tableViewTestSource(t)
	permanentErr := fmt.Errorf("GetRows configuration is invalid")
	calls := 0
	getRows := FunctionValue(&NativeFunction{Name: "test.permanentGetRows", Contextual: func([]Value, *EvaluationContext) (Value, error) {
		calls++
		return Value{}, permanentErr
	}})
	handlers := tableViewHandlersValue(t, RecordField{Name: "GetRows", Value: getRows})
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(firstErr, permanentErr) {
		t.Fatalf("first Next ok=%v err=%v", ok, firstErr)
	}
	_, ok, retryErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(retryErr, permanentErr) {
		t.Fatalf("retry Next ok=%v err=%v", ok, retryErr)
	}
	if calls != 1 {
		t.Fatalf("GetRows calls=%d, want 1; permanent error was replayed", calls)
	}
}

type tableViewSingleRowCloseIterator struct {
	row        Value
	closeErr   error
	nextCalls  int
	closeCalls int
}

func (it *tableViewSingleRowCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextCalls == 1 {
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *tableViewSingleRowCloseIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *tableViewSingleRowCloseIterator) tableIteratorCleanupPending() bool { return false }

func TestTableViewIteratorFactoryPermanentErrorIsTerminal(t *testing.T) {
	source := tableViewTestSource(t)
	factoryErr := fmt.Errorf("iterator factory configuration failed")
	factoryCalls := 0
	rows, err := NewLazyTable(source.Columns(), func() (TableRowIterator, error) {
		factoryCalls++
		return nil, factoryErr
	})
	if err != nil {
		t.Fatal(err)
	}
	getRows := FunctionValue(&NativeFunction{Name: "test.factoryFailureGetRows", Contextual: func([]Value, *EvaluationContext) (Value, error) {
		return TableValue(rows), nil
	}})
	handlers := tableViewHandlersValue(t, RecordField{Name: "GetRows", Value: getRows})
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	for attempt := 0; attempt < 2; attempt++ {
		_, ok, nextErr := iterator.Next(NewEvaluationContext())
		if ok || !errors.Is(nextErr, factoryErr) {
			t.Fatalf("attempt %d: ok=%v err=%v, want factory error", attempt+1, ok, nextErr)
		}
	}
	if factoryCalls != 1 {
		t.Fatalf("factory calls=%d, want 1", factoryCalls)
	}
}

func TestTableViewNormalEOFPropagatesInnerCloseErrorOnce(t *testing.T) {
	source := tableViewTestSource(t)
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(9)})
	if err != nil {
		t.Fatal(err)
	}
	closeErr := fmt.Errorf("close after EOF failed")
	inner := &tableViewSingleRowCloseIterator{row: row, closeErr: closeErr}
	rows, err := NewLazyTable(source.Columns(), func() (TableRowIterator, error) { return inner, nil })
	if err != nil {
		t.Fatal(err)
	}
	getRows := FunctionValue(&NativeFunction{Name: "test.closeAtEOFGetRows", Contextual: func([]Value, *EvaluationContext) (Value, error) {
		return TableValue(rows), nil
	}})
	handlers := tableViewHandlersValue(t, RecordField{Name: "GetRows", Value: getRows})
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || !ok {
		t.Fatalf("first row ok=%v err=%v", ok, err)
	}
	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(firstErr, closeErr) {
		t.Fatalf("EOF ok=%v err=%v, want close error", ok, firstErr)
	}
	_, ok, retryErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(retryErr, closeErr) {
		t.Fatalf("terminal retry ok=%v err=%v, want close error", ok, retryErr)
	}
	if inner.nextCalls != 2 || inner.closeCalls != 1 {
		t.Fatalf("inner Next=%d Close=%d, want 2/1", inner.nextCalls, inner.closeCalls)
	}
}

func TestTableViewExplicitClosePropagatesInnerCloseErrorOnce(t *testing.T) {
	source := tableViewTestSource(t)
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(11)})
	if err != nil {
		t.Fatal(err)
	}
	closeErr := fmt.Errorf("explicit close failed")
	inner := &tableViewSingleRowCloseIterator{row: row, closeErr: closeErr}
	rows, err := NewLazyTable(source.Columns(), func() (TableRowIterator, error) { return inner, nil })
	if err != nil {
		t.Fatal(err)
	}
	getRows := FunctionValue(&NativeFunction{Name: "test.explicitCloseGetRows", Contextual: func([]Value, *EvaluationContext) (Value, error) {
		return TableValue(rows), nil
	}})
	handlers := tableViewHandlersValue(t, RecordField{Name: "GetRows", Value: getRows})
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || !ok {
		t.Fatalf("first row ok=%v err=%v", ok, err)
	}
	if err := iterator.Close(); !errors.Is(err, closeErr) {
		t.Fatalf("Close err=%v, want close error", err)
	}
	if err := iterator.Close(); !errors.Is(err, closeErr) {
		t.Fatalf("second Close err=%v, want same close error", err)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, closeErr) {
		t.Fatalf("Next after Close ok=%v err=%v, want close error", ok, err)
	}
	if inner.nextCalls != 1 || inner.closeCalls != 1 {
		t.Fatalf("inner Next=%d Close=%d, want 1/1", inner.nextCalls, inner.closeCalls)
	}
}

func TestTableViewOnAccessTransientErrorRetriesOnlyIncompleteCallback(t *testing.T) {
	source := tableViewTestSource(t)
	onAccessCalls, getRowsCalls := 0, 0
	onAccess := FunctionValue(&NativeFunction{Name: "test.retryOnAccess", Contextual: func([]Value, *EvaluationContext) (Value, error) {
		onAccessCalls++
		if onAccessCalls == 1 {
			return Value{}, stdcontext.Canceled
		}
		return NullValue(), nil
	}})
	getRows := FunctionValue(&NativeFunction{Name: "test.getRowsAfterOnAccessRetry", Contextual: func([]Value, *EvaluationContext) (Value, error) {
		getRowsCalls++
		return TableValue(source), nil
	}})
	handlers := tableViewHandlersValue(t,
		RecordField{Name: "OnAccess", Value: onAccess},
		RecordField{Name: "GetRows", Value: getRows},
	)
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(firstErr, stdcontext.Canceled) {
		t.Fatalf("first Next ok=%v err=%v, want cancellation", ok, firstErr)
	}
	if onAccessCalls != 1 || getRowsCalls != 0 {
		t.Fatalf("after cancellation: OnAccess/GetRows calls=%d/%d, want 1/0", onAccessCalls, getRowsCalls)
	}

	row, ok, retryErr := iterator.Next(NewEvaluationContext())
	if retryErr != nil || !ok {
		t.Fatalf("retry Next row=%v ok=%v err=%v", row, ok, retryErr)
	}
	if onAccessCalls != 2 || getRowsCalls != 1 {
		t.Fatalf("after retry: OnAccess/GetRows calls=%d/%d, want 2/1", onAccessCalls, getRowsCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF ok=%v err=%v", ok, err)
	}
}

func TestTableViewGetRowsTransientErrorRetriesWithoutOpeningIterator(t *testing.T) {
	source := tableViewTestSource(t)
	getRowsCalls := 0
	factoryCalls := 0
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(23)})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := NewLazyTable(source.Columns(), func() (TableRowIterator, error) {
		factoryCalls++
		return &tableViewSingleRowCloseIterator{row: row}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	getRows := FunctionValue(&NativeFunction{Name: "test.retryGetRows", Contextual: func([]Value, *EvaluationContext) (Value, error) {
		getRowsCalls++
		if getRowsCalls == 1 {
			return Value{}, stdcontext.Canceled
		}
		return TableValue(rows), nil
	}})
	handlers := tableViewHandlersValue(t, RecordField{Name: "GetRows", Value: getRows})
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(firstErr, stdcontext.Canceled) {
		t.Fatalf("first Next ok=%v err=%v, want cancellation", ok, firstErr)
	}
	if getRowsCalls != 1 || factoryCalls != 0 {
		t.Fatalf("after failed callback GetRows=%d factory=%d, want 1/0", getRowsCalls, factoryCalls)
	}
	_, ok, retryErr := iterator.Next(NewEvaluationContext())
	if retryErr != nil || !ok {
		t.Fatalf("retry Next ok=%v err=%v, want row", ok, retryErr)
	}
	if getRowsCalls != 2 || factoryCalls != 1 {
		t.Fatalf("after retry GetRows=%d factory=%d, want 2/1", getRowsCalls, factoryCalls)
	}
}

func TestTableViewOnAccessPanicBecomesTerminalAndReleasesHandlers(t *testing.T) {
	source := tableViewTestSource(t)
	calls := 0
	onAccess := FunctionValue(&NativeFunction{Name: "test.panicOnAccess", Contextual: func([]Value, *EvaluationContext) (Value, error) {
		calls++
		panic("OnAccess exploded")
	}})
	handlers := tableViewHandlersValue(t, RecordField{Name: "OnAccess", Value: onAccess})
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || firstErr == nil || !strings.Contains(firstErr.Error(), "Table.View handler panicked: OnAccess exploded") {
		t.Fatalf("first Next ok=%v err=%v, want contained panic", ok, firstErr)
	}
	_, ok, secondErr := iterator.Next(NewEvaluationContext())
	if ok || secondErr == nil || !strings.Contains(secondErr.Error(), "OnAccess exploded") {
		t.Fatalf("terminal replay ok=%v err=%v", ok, secondErr)
	}
	if calls != 1 {
		t.Fatalf("OnAccess calls=%d, want 1", calls)
	}
}

func TestTableViewGetRowsPanicBecomesTerminalWithoutOpeningRows(t *testing.T) {
	source := tableViewTestSource(t)
	calls, factoryCalls := 0, 0
	rows, err := NewLazyTable(source.Columns(), func() (TableRowIterator, error) {
		factoryCalls++
		return &tableViewRetryIterator{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	getRows := FunctionValue(&NativeFunction{Name: "test.panicGetRows", Contextual: func([]Value, *EvaluationContext) (Value, error) {
		calls++
		panic("GetRows exploded")
	}})
	_ = rows
	handlers := tableViewHandlersValue(t, RecordField{Name: "GetRows", Value: getRows})
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || firstErr == nil || !strings.Contains(firstErr.Error(), "GetRows exploded") {
		t.Fatalf("first Next ok=%v err=%v, want contained panic", ok, firstErr)
	}
	_, ok, secondErr := iterator.Next(NewEvaluationContext())
	if ok || secondErr == nil || !strings.Contains(secondErr.Error(), "GetRows exploded") {
		t.Fatalf("terminal replay ok=%v err=%v", ok, secondErr)
	}
	if calls != 1 || factoryCalls != 0 {
		t.Fatalf("GetRows calls=%d factory calls=%d, want 1/0", calls, factoryCalls)
	}
}

func TestTableViewGetRowsNonTableResultIsTerminal(t *testing.T) {
	source := tableViewTestSource(t)
	calls := 0
	getRows := FunctionValue(&NativeFunction{Name: "test.nonTableGetRows", Contextual: func([]Value, *EvaluationContext) (Value, error) {
		calls++
		return NumberFromInt64(42), nil
	}})
	handlers := tableViewHandlersValue(t, RecordField{Name: "GetRows", Value: getRows})
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	for attempt := 0; attempt < 2; attempt++ {
		_, ok, nextErr := iterator.Next(NewEvaluationContext())
		if ok || nextErr == nil || !strings.Contains(nextErr.Error(), "GetRows must return a table") {
			t.Fatalf("attempt %d: ok=%v err=%v, want invalid GetRows result", attempt+1, ok, nextErr)
		}
	}
	if calls != 1 {
		t.Fatalf("GetRows calls=%d, want 1", calls)
	}
}

func TestTableViewGetRowsSchemaMismatchIsTerminal(t *testing.T) {
	source := tableViewTestSource(t)
	wrongRow, err := RecordValue(RecordField{Name: "other", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}
	wrongSchema, err := NewTable([]TableColumn{{Name: "other", TypeName: "number"}}, []Value{wrongRow})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	getRows := FunctionValue(&NativeFunction{Name: "test.schemaMismatchGetRows", Contextual: func([]Value, *EvaluationContext) (Value, error) {
		calls++
		return TableValue(wrongSchema), nil
	}})
	handlers := tableViewHandlersValue(t, RecordField{Name: "GetRows", Value: getRows})
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	for attempt := 0; attempt < 2; attempt++ {
		_, ok, nextErr := iterator.Next(NewEvaluationContext())
		if ok || nextErr == nil || !strings.Contains(nextErr.Error(), "different schema") {
			t.Fatalf("attempt %d: ok=%v err=%v, want schema mismatch", attempt+1, ok, nextErr)
		}
	}
	if calls != 1 {
		t.Fatalf("GetRows calls=%d, want 1", calls)
	}
}

// tableViewOnJoinParameters declares the five-argument Table.View OnJoin
// callback contract so native test handlers accept the runtime's call shape.
func tableViewOnJoinParameters() []NativeParameter {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	table := semantic.Type{Kind: semantic.TypeTable}
	list := semantic.Type{Kind: semantic.TypeList}
	return []NativeParameter{
		{Name: "joinSide", Type: &number},
		{Name: "leftTable", Type: &table},
		{Name: "rightTable", Type: &table},
		{Name: "joinKeys", Type: &list},
		{Name: "joinKind", Type: &number},
	}
}

func TestTableViewOnJoinCancellationCanRetryForEitherViewSide(t *testing.T) {
	for _, side := range []int64{0, 1} {
		t.Run(fmt.Sprintf("side_%d", side), func(t *testing.T) {
			viewSource := tableViewTestSource(t)
			other, err := NewTable([]TableColumn{{Name: "key", TypeName: "number"}}, nil)
			if err != nil {
				t.Fatal(err)
			}
			left, right := viewSource, other
			leftKey, rightKey := "id", "key"
			if side == 1 {
				left, right = other, viewSource
				leftKey, rightKey = "key", "id"
			}
			expectedColumns := append(left.Columns(), right.Columns()...)
			expected, err := NewTable(expectedColumns, nil)
			if err != nil {
				t.Fatal(err)
			}
			host, cancel := stdcontext.WithCancel(stdcontext.Background())
			defer cancel()
			attempts, fallbackCalls := 0, 0
			onJoin := FunctionValue(&NativeFunction{
				Name:       "test.OnJoinCancellationRetry",
				Parameters: tableViewOnJoinParameters(),
				Contextual: func(args []Value, context *EvaluationContext) (Value, error) {
					attempts++
					if len(args) != 5 {
						t.Fatalf("OnJoin args=%d, want 5", len(args))
					}
					gotSide, ok := args[0].Number()
					if !ok || gotSide.RatString() != fmt.Sprint(side) {
						t.Fatalf("OnJoin side=%v, want %d", args[0], side)
					}
					if attempts == 1 {
						cancel()
						return TableValue(expected), nil
					}
					return TableValue(expected), nil
				},
			})
			handlers := tableViewHandlersValue(t, RecordField{Name: "OnJoin", Value: onJoin})
			viewValue, err := tableView([]Value{TableValue(viewSource), handlers}, NewEvaluationContext())
			if err != nil {
				t.Fatal(err)
			}
			view, _ := viewValue.Table()
			if side == 0 {
				left = view
			} else {
				right = view
			}
			fallback := func() (*Table, error) { fallbackCalls++; return expected, nil }
			_, err = tableViewApplyJoin(left, right, []string{leftKey}, []string{rightKey}, JoinKindInner, NumberFromInt64(0), NewEvaluationContextWithContext(host), fallback)
			if !errors.Is(err, stdcontext.Canceled) {
				t.Fatalf("first OnJoin attempt error=%v, want context.Canceled", err)
			}
			if attempts != 1 {
				t.Fatalf("attempts after cancellation=%d, want 1", attempts)
			}
			result, err := tableViewApplyJoin(left, right, []string{leftKey}, []string{rightKey}, JoinKindInner, NumberFromInt64(0), NewEvaluationContext(), fallback)
			if err != nil {
				t.Fatalf("retry OnJoin: %v", err)
			}
			if result == nil || !sameTableSchema(result.Columns(), expected.Columns()) || result.RowCount() != expected.RowCount() {
				t.Fatal("retry did not publish the handler result")
			}
			if attempts != 2 {
				t.Fatalf("OnJoin attempts=%d, want 2", attempts)
			}
			if fallbackCalls != 2 {
				t.Fatalf("fallback calls=%d, want 2 (one schema probe per attempt)", fallbackCalls)
			}
		})
	}
}

func TestTableViewOnJoinChecksCancellationBeforeAndAfterFallbackPreparation(t *testing.T) {
	for _, testCase := range []struct {
		name             string
		cancelInFallback bool
	}{
		{name: "already canceled"},
		{name: "fallback cancels consumer", cancelInFallback: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			viewSource := tableViewTestSource(t)
			right, err := NewTable([]TableColumn{{Name: "key", TypeName: "number"}}, nil)
			if err != nil {
				t.Fatal(err)
			}
			expected, err := NewTable(append(viewSource.Columns(), right.Columns()...), nil)
			if err != nil {
				t.Fatal(err)
			}
			host, cancel := stdcontext.WithCancel(stdcontext.Background())
			defer cancel()
			fallbackCalls, handlerCalls := 0, 0
			onJoin := FunctionValue(&NativeFunction{Name: "test.OnJoinCancellationGuard", Parameters: tableViewOnJoinParameters(), Contextual: func([]Value, *EvaluationContext) (Value, error) {
				handlerCalls++
				return TableValue(expected), nil
			}})
			handlers := tableViewHandlersValue(t, RecordField{Name: "OnJoin", Value: onJoin})
			viewValue, err := tableView([]Value{TableValue(viewSource), handlers}, NewEvaluationContext())
			if err != nil {
				t.Fatal(err)
			}
			view, _ := viewValue.Table()
			if testCase.cancelInFallback { /* cancellation is triggered by fallback below */
			} else {
				cancel()
			}
			fallback := func() (*Table, error) {
				fallbackCalls++
				if testCase.cancelInFallback {
					cancel()
				}
				return expected, nil
			}
			_, err = tableViewApplyJoin(view, right, []string{"id"}, []string{"key"}, JoinKindInner, NumberFromInt64(0), NewEvaluationContextWithContext(host), fallback)
			if !errors.Is(err, stdcontext.Canceled) {
				t.Fatalf("join error=%v, want context.Canceled", err)
			}
			wantFallbackCalls := 0
			if testCase.cancelInFallback {
				wantFallbackCalls = 1
			}
			if fallbackCalls != wantFallbackCalls {
				t.Fatalf("fallback calls=%d, want %d", fallbackCalls, wantFallbackCalls)
			}
			if handlerCalls != 0 {
				t.Fatalf("OnJoin calls=%d, want 0", handlerCalls)
			}
		})
	}
}

func TestTableViewOnJoinFallsThroughInvalidLeftResultToRightHandler(t *testing.T) {
	leftSource := tableViewTestSource(t)
	rightSource, err := NewTable([]TableColumn{{Name: "key", TypeName: "number"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := NewTable(append(leftSource.Columns(), rightSource.Columns()...), nil)
	if err != nil {
		t.Fatal(err)
	}
	wrongSchema, err := NewTable([]TableColumn{{Name: "unexpected", TypeName: "number"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	leftCalls, rightCalls, fallbackCalls := 0, 0, 0
	leftHandler := FunctionValue(&NativeFunction{
		Name:       "test.LeftOnJoinWrongSchema",
		Parameters: tableViewOnJoinParameters(),
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			leftCalls++
			return TableValue(wrongSchema), nil
		},
	})
	rightHandler := FunctionValue(&NativeFunction{
		Name:       "test.RightOnJoinValidAfterLeftMismatch",
		Parameters: tableViewOnJoinParameters(),
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			rightCalls++
			if len(args) != 5 {
				t.Fatalf("right OnJoin args=%d, want 5", len(args))
			}
			side, ok := args[0].Number()
			if !ok || side.RatString() != "1" {
				t.Fatalf("right OnJoin side=%v, want 1", args[0])
			}
			return TableValue(expected), nil
		},
	})
	leftHandlers := tableViewHandlersValue(t, RecordField{Name: "OnJoin", Value: leftHandler})
	rightHandlers := tableViewHandlersValue(t, RecordField{Name: "OnJoin", Value: rightHandler})
	leftValue, err := tableView([]Value{TableValue(leftSource), leftHandlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	rightValue, err := tableView([]Value{TableValue(rightSource), rightHandlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	leftView, _ := leftValue.Table()
	rightView, _ := rightValue.Table()
	result, err := tableViewApplyJoin(leftView, rightView, []string{"id"}, []string{"key"}, JoinKindInner, NumberFromInt64(0), NewEvaluationContext(), func() (*Table, error) {
		fallbackCalls++
		return expected, nil
	})
	if err != nil {
		t.Fatalf("join after invalid left result: %v", err)
	}
	if result != expected {
		t.Fatal("right handler result was not selected after left schema mismatch")
	}
	if leftCalls != 1 || rightCalls != 1 {
		t.Fatalf("left/right handler calls=%d/%d, want 1/1", leftCalls, rightCalls)
	}
	if fallbackCalls != 1 {
		t.Fatalf("fallback calls=%d, want 1 schema probe", fallbackCalls)
	}
}

func TestTableViewOnJoinFallsBackWhenBothHandlersRejectResults(t *testing.T) {
	leftSource := tableViewTestSource(t)
	rightSource, err := NewTable([]TableColumn{{Name: "key", TypeName: "number"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := NewTable(append(leftSource.Columns(), rightSource.Columns()...), nil)
	if err != nil {
		t.Fatal(err)
	}
	wrongSchema, err := NewTable([]TableColumn{{Name: "unexpected", TypeName: "number"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	leftCalls, rightCalls, fallbackCalls := 0, 0, 0
	leftHandler := FunctionValue(&NativeFunction{
		Name:       "test.LeftOnJoinPermanentFailure",
		Parameters: tableViewOnJoinParameters(),
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			leftCalls++
			return Value{}, fmt.Errorf("left connector unavailable")
		},
	})
	rightHandler := FunctionValue(&NativeFunction{
		Name:       "test.RightOnJoinWrongSchema",
		Parameters: tableViewOnJoinParameters(),
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			rightCalls++
			return TableValue(wrongSchema), nil
		},
	})
	leftHandlers := tableViewHandlersValue(t, RecordField{Name: "OnJoin", Value: leftHandler})
	rightHandlers := tableViewHandlersValue(t, RecordField{Name: "OnJoin", Value: rightHandler})
	leftValue, err := tableView([]Value{TableValue(leftSource), leftHandlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	rightValue, err := tableView([]Value{TableValue(rightSource), rightHandlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	leftView, _ := leftValue.Table()
	rightView, _ := rightValue.Table()
	result, err := tableViewApplyJoin(leftView, rightView, []string{"id"}, []string{"key"}, JoinKindInner, NumberFromInt64(0), NewEvaluationContext(), func() (*Table, error) {
		fallbackCalls++
		return expected, nil
	})
	if err != nil {
		t.Fatalf("join with both handlers rejecting results: %v", err)
	}
	if result != expected {
		t.Fatal("local join result was not returned after both handlers rejected their results")
	}
	if leftCalls != 1 || rightCalls != 1 {
		t.Fatalf("left/right handler calls=%d/%d, want 1/1", leftCalls, rightCalls)
	}
	if fallbackCalls != 1 {
		t.Fatalf("fallback calls=%d, want 1 schema probe", fallbackCalls)
	}
}

func TestTableViewOnJoinPermanentErrorsFallbackAndTransientLimitsPropagate(t *testing.T) {
	for _, testCase := range []struct {
		name       string
		handlerErr error
		wantErr    error
	}{
		{name: "permanent handler failure falls back", handlerErr: fmt.Errorf("connector unavailable")},
		{name: "transient byte limit propagates", handlerErr: ErrEvaluationByteLimit, wantErr: ErrEvaluationByteLimit},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			viewSource := tableViewTestSource(t)
			right, err := NewTable([]TableColumn{{Name: "key", TypeName: "number"}}, nil)
			if err != nil {
				t.Fatal(err)
			}
			expected, err := NewTable(append(viewSource.Columns(), right.Columns()...), nil)
			if err != nil {
				t.Fatal(err)
			}
			handlerCalls, fallbackCalls := 0, 0
			onJoin := FunctionValue(&NativeFunction{Name: "test.OnJoinErrorClassification", Parameters: tableViewOnJoinParameters(), Contextual: func([]Value, *EvaluationContext) (Value, error) {
				handlerCalls++
				return Value{}, testCase.handlerErr
			}})
			handlers := tableViewHandlersValue(t, RecordField{Name: "OnJoin", Value: onJoin})
			viewValue, err := tableView([]Value{TableValue(viewSource), handlers}, NewEvaluationContext())
			if err != nil {
				t.Fatal(err)
			}
			view, _ := viewValue.Table()
			fallback := func() (*Table, error) { fallbackCalls++; return expected, nil }
			result, gotErr := tableViewApplyJoin(view, right, []string{"id"}, []string{"key"}, JoinKindInner, NumberFromInt64(0), NewEvaluationContext(), fallback)
			if testCase.wantErr != nil {
				if gotErr != testCase.wantErr {
					t.Fatalf("error=%v, want %v", gotErr, testCase.wantErr)
				}
				if result != nil {
					t.Fatal("transient failure unexpectedly returned a table")
				}
			} else {
				if gotErr != nil {
					t.Fatalf("permanent handler error did not fall back: %v", gotErr)
				}
				if result != expected {
					t.Fatal("permanent handler error did not return local fallback")
				}
			}
			if handlerCalls != 1 {
				t.Fatalf("handler calls=%d, want 1", handlerCalls)
			}
			if fallbackCalls != 1 {
				t.Fatalf("fallback calls=%d, want 1", fallbackCalls)
			}
		})
	}
}

func TestTableViewOnJoinReservesCallbackArgumentsBeforeInvocation(t *testing.T) {
	viewSource := tableViewTestSource(t)
	right, err := NewTable([]TableColumn{{Name: "key", TypeName: "number"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := NewTable(append(viewSource.Columns(), right.Columns()...), nil)
	if err != nil {
		t.Fatal(err)
	}
	calls, fallbackCalls := 0, 0
	onJoin := FunctionValue(&NativeFunction{Name: "test.OnJoinBudget", Parameters: tableViewOnJoinParameters(), Contextual: func([]Value, *EvaluationContext) (Value, error) {
		calls++
		return TableValue(expected), nil
	}})
	handlers := tableViewHandlersValue(t, RecordField{Name: "OnJoin", Value: onJoin})
	viewValue, err := tableView([]Value{TableValue(viewSource), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := viewValue.Table()
	fallback := func() (*Table, error) { fallbackCalls++; return expected, nil }
	// One byte below a single Value slot: the key-list argument reservation
	// must fail before the handler is entered.
	context := NewEvaluationContextWithLimits(nil, 10, int64(valueSlotSize())-1)
	result, gotErr := tableViewApplyJoin(view, right, []string{"id"}, []string{"key"}, JoinKindInner, NumberFromInt64(0), context, fallback)
	if !errors.Is(gotErr, ErrEvaluationByteLimit) {
		t.Fatalf("OnJoin budget error=%v, want ErrEvaluationByteLimit", gotErr)
	}
	if result != nil {
		t.Fatal("budget-rejected OnJoin unexpectedly returned a table")
	}
	if calls != 0 {
		t.Fatalf("OnJoin calls=%d, want 0", calls)
	}
	if fallbackCalls != 1 {
		t.Fatalf("fallback calls=%d, want 1", fallbackCalls)
	}
	if context.BytesConsumed() != 0 {
		t.Fatalf("bytes consumed=%d, want 0 after rejected first reservation", context.BytesConsumed())
	}
}

func TestTableViewOnJoinAcceptsExactCallbackArgumentBudget(t *testing.T) {
	viewSource := tableViewTestSource(t)
	right, err := NewTable([]TableColumn{{Name: "key", TypeName: "number"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := NewTable(append(viewSource.Columns(), right.Columns()...), nil)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	onJoin := FunctionValue(&NativeFunction{Name: "test.OnJoinExactBudget", Parameters: tableViewOnJoinParameters(), Contextual: func(args []Value, context *EvaluationContext) (Value, error) {
		calls++
		if context == nil {
			t.Fatal("OnJoin received nil EvaluationContext")
		}
		if len(args) != 5 {
			t.Fatalf("OnJoin args=%d, want 5", len(args))
		}
		return TableValue(expected), nil
	}})
	handlers := tableViewHandlersValue(t, RecordField{Name: "OnJoin", Value: onJoin})
	viewValue, err := tableView([]Value{TableValue(viewSource), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := viewValue.Table()
	const slots = int64(6) // one key-list slot plus five callback argument slots
	context := NewEvaluationContextWithLimits(nil, 10, slots*int64(valueSlotSize()))
	fallback := func() (*Table, error) { return expected, nil }
	result, err := tableViewApplyJoin(view, right, []string{"id"}, []string{"key"}, JoinKindInner, NumberFromInt64(0), context, fallback)
	if err != nil {
		t.Fatalf("OnJoin at exact argument budget: %v", err)
	}
	if result == nil || !sameTableSchema(result.Columns(), expected.Columns()) || result.RowCount() != expected.RowCount() {
		t.Fatal("OnJoin result was not accepted")
	}
	if calls != 1 {
		t.Fatalf("OnJoin calls=%d, want 1", calls)
	}
	if got, want := context.BytesConsumed(), slots*int64(valueSlotSize()); got != want {
		t.Fatalf("bytes consumed=%d, want exact reservation %d", got, want)
	}
}

func TestTableViewGetRowsCancellationOverridesPermanentErrorAndRetries(t *testing.T) {
	source := tableViewTestSource(t)
	host, cancel := stdcontext.WithCancel(stdcontext.Background())
	defer cancel()
	attempts := 0
	getRows := FunctionValue(&NativeFunction{Name: "test.GetRowsCancelAndFail", Contextual: func([]Value, *EvaluationContext) (Value, error) {
		attempts++
		if attempts == 1 {
			cancel()
			return Value{}, fmt.Errorf("connector failed while consumer canceled")
		}
		return TableValue(source), nil
	}})
	handlers := tableViewHandlersValue(t, RecordField{Name: "GetRows", Value: getRows})
	value, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := value.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, got := iterator.Next(NewEvaluationContextWithContext(host)); !errors.Is(got, stdcontext.Canceled) {
		t.Fatalf("first Next error=%v, want context cancellation to override callback error", got)
	}
	row, ok, got := iterator.Next(NewEvaluationContext())
	if got != nil || !ok {
		t.Fatalf("retry Next row=%v ok=%v err=%v", row, ok, got)
	}
	if attempts != 2 {
		t.Fatalf("GetRows attempts=%d, want 2", attempts)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}



func TestTableViewOperationTransientLimitDoesNotFallBack(t *testing.T) {
	source := tableViewTestSource(t)
	calls, fallbackCalls := 0, 0
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	onTake := FunctionValue(&NativeFunction{
		Name:       "test.OnTakeTransientLimit",
		Parameters: []NativeParameter{{Name: "count", Type: &number}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			calls++
			return Value{}, ErrEvaluationByteLimit
		},
	})
	handlers := tableViewHandlersValue(t, RecordField{Name: "OnTake", Value: onTake})
	viewValue, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := viewValue.Table()
	result, got := tableViewApplyOperation(view, tableViewHandlerValue(view, "OnTake"), NumberFromInt64(1), NewEvaluationContext(), func() (*Table, error) {
		fallbackCalls++
		return source, nil
	})
	if !errors.Is(got, ErrEvaluationByteLimit) {
		t.Fatalf("OnTake error=%v, want ErrEvaluationByteLimit", got)
	}
	if result != nil {
		t.Fatal("transient OnTake failure unexpectedly returned a table")
	}
	if calls != 1 {
		t.Fatalf("OnTake calls=%d, want 1", calls)
	}
	if fallbackCalls != 0 {
		t.Fatalf("local fallback calls=%d, want 0", fallbackCalls)
	}
}


func TestTableViewOperationAlreadyCanceledDoesNotInvokeHandlerOrFallback(t *testing.T) {
	source := tableViewTestSource(t)
	host, cancel := stdcontext.WithCancel(stdcontext.Background())
	cancel()
	calls, fallbackCalls := 0, 0
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	onTake := FunctionValue(&NativeFunction{
		Name:       "test.OnTakeAlreadyCanceled",
		Parameters: []NativeParameter{{Name: "count", Type: &number}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			calls++
			return TableValue(source), nil
		},
	})
	handlers := tableViewHandlersValue(t, RecordField{Name: "OnTake", Value: onTake})
	viewValue, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := viewValue.Table()
	result, got := tableViewApplyOperation(
		view,
		tableViewHandlerValue(view, "OnTake"),
		NumberFromInt64(1),
		NewEvaluationContextWithContext(host),
		func() (*Table, error) {
			fallbackCalls++
			return source, nil
		},
	)
	if !errors.Is(got, stdcontext.Canceled) {
		t.Fatalf("OnTake error=%v, want context.Canceled", got)
	}
	if result != nil {
		t.Fatal("canceled OnTake unexpectedly returned a table")
	}
	if calls != 0 {
		t.Fatalf("OnTake calls=%d, want 0 for an already-canceled consumer", calls)
	}
	if fallbackCalls != 0 {
		t.Fatalf("local fallback calls=%d, want 0 for an already-canceled consumer", fallbackCalls)
	}
}


func TestTableViewOperationCancellationOverridesSuccessfulHandlerResult(t *testing.T) {
	source := tableViewTestSource(t)
	host, cancel := stdcontext.WithCancel(stdcontext.Background())
	defer cancel()
	calls, fallbackCalls := 0, 0
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	onTake := FunctionValue(&NativeFunction{
		Name:       "test.OnTakeCancelWithResult",
		Parameters: []NativeParameter{{Name: "count", Type: &number}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			calls++
			cancel()
			return TableValue(source), nil
		},
	})
	handlers := tableViewHandlersValue(t, RecordField{Name: "OnTake", Value: onTake})
	viewValue, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := viewValue.Table()
	result, got := tableViewApplyOperation(
		view,
		tableViewHandlerValue(view, "OnTake"),
		NumberFromInt64(1),
		NewEvaluationContextWithContext(host),
		func() (*Table, error) {
			fallbackCalls++
			return source, nil
		},
	)
	if !errors.Is(got, stdcontext.Canceled) {
		t.Fatalf("OnTake error=%v, want context.Canceled", got)
	}
	if result != nil {
		t.Fatal("canceled OnTake unexpectedly returned the handler table")
	}
	if calls != 1 {
		t.Fatalf("OnTake calls=%d, want 1", calls)
	}
	if fallbackCalls != 0 {
		t.Fatalf("local fallback calls=%d, want 0", fallbackCalls)
	}
}



func TestTableViewOperationInvalidHandlerResultsFallBack(t *testing.T) {
	source := tableViewTestSource(t)
	wrongSchema, err := NewTable([]TableColumn{{Name: "other", TypeName: "number"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	for _, testCase := range []struct {
		name   string
		result Value
		err    error
	}{
		{name: "non-table result", result: NumberFromInt64(1)},
		{name: "schema mismatch", result: TableValue(wrongSchema)},
		{name: "permanent handler error", err: fmt.Errorf("connector unavailable")},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			calls, fallbackCalls := 0, 0
			handler := FunctionValue(&NativeFunction{
				Name:       "test.OnTakeInvalidResult",
				Parameters: []NativeParameter{{Name: "count", Type: &number}},
				Contextual: func([]Value, *EvaluationContext) (Value, error) {
					calls++
					return testCase.result, testCase.err
				},
			})
			handlers := tableViewHandlersValue(t, RecordField{Name: "OnTake", Value: handler})
			viewValue, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
			if err != nil {
				t.Fatal(err)
			}
			view, _ := viewValue.Table()
			result, got := tableViewApplyOperation(view, handler, NumberFromInt64(1), NewEvaluationContext(), func() (*Table, error) {
				fallbackCalls++
				return source, nil
			})
			if got != nil {
				t.Fatalf("operation error=%v, want nil fallback error", got)
			}
			if result != source {
				t.Fatal("operation did not return local fallback table")
			}
			if calls != 1 {
				t.Fatalf("handler calls=%d, want 1", calls)
			}
			if fallbackCalls != 1 {
				t.Fatalf("fallback calls=%d, want 1", fallbackCalls)
			}
		})
	}
}

func TestTableViewOperationCancellationOverridesPermanentHandlerError(t *testing.T) {
	source := tableViewTestSource(t)
	host, cancel := stdcontext.WithCancel(stdcontext.Background())
	defer cancel()
	calls, fallbackCalls := 0, 0
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	onTake := FunctionValue(&NativeFunction{
		Name:       "test.OnTakeCancelAndFail",
		Parameters: []NativeParameter{{Name: "count", Type: &number}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			calls++
			cancel()
			return Value{}, fmt.Errorf("connector unavailable")
		},
	})
	handlers := tableViewHandlersValue(t, RecordField{Name: "OnTake", Value: onTake})
	viewValue, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := viewValue.Table()
	result, got := tableViewApplyOperation(view, tableViewHandlerValue(view, "OnTake"), NumberFromInt64(1), NewEvaluationContextWithContext(host), func() (*Table, error) {
		fallbackCalls++
		return source, nil
	})
	if !errors.Is(got, stdcontext.Canceled) {
		t.Fatalf("OnTake error=%v, want context.Canceled", got)
	}
	if result != nil {
		t.Fatal("canceled OnTake unexpectedly returned a table")
	}
	if calls != 1 {
		t.Fatalf("OnTake calls=%d, want 1", calls)
	}
	if fallbackCalls != 0 {
		t.Fatalf("local fallback calls=%d, want 0", fallbackCalls)
	}
}

func TestTableViewOnJoinRightSideTransientLimitPropagatesAfterLeftFallback(t *testing.T) {
	leftSource := tableViewTestSource(t)
	rightSource, err := NewTable([]TableColumn{{Name: "key", TypeName: "number"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := NewTable(append(leftSource.Columns(), rightSource.Columns()...), nil)
	if err != nil {
		t.Fatal(err)
	}
	leftCalls, rightCalls, fallbackCalls := 0, 0, 0
	leftHandler := FunctionValue(&NativeFunction{Name: "test.LeftOnJoinPermanentFailure", Parameters: tableViewOnJoinParameters(), Contextual: func([]Value, *EvaluationContext) (Value, error) {
		leftCalls++
		return Value{}, fmt.Errorf("left connector unavailable")
	}})
	rightHandler := FunctionValue(&NativeFunction{Name: "test.RightOnJoinTransientLimit", Parameters: tableViewOnJoinParameters(), Contextual: func([]Value, *EvaluationContext) (Value, error) {
		rightCalls++
		return Value{}, ErrEvaluationByteLimit
	}})
	leftHandlers := tableViewHandlersValue(t, RecordField{Name: "OnJoin", Value: leftHandler})
	rightHandlers := tableViewHandlersValue(t, RecordField{Name: "OnJoin", Value: rightHandler})
	leftValue, err := tableView([]Value{TableValue(leftSource), leftHandlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	rightValue, err := tableView([]Value{TableValue(rightSource), rightHandlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	leftView, _ := leftValue.Table()
	rightView, _ := rightValue.Table()
	fallback := func() (*Table, error) { fallbackCalls++; return expected, nil }
	result, got := tableViewApplyJoin(leftView, rightView, []string{"id"}, []string{"key"}, JoinKindInner, NumberFromInt64(0), NewEvaluationContext(), fallback)
	if !errors.Is(got, ErrEvaluationByteLimit) {
		t.Fatalf("join error=%v, want ErrEvaluationByteLimit", got)
	}
	if result != nil {
		t.Fatal("transient right-side handler failure unexpectedly returned a table")
	}
	if leftCalls != 1 || rightCalls != 1 {
		t.Fatalf("left/right callback calls=%d/%d, want 1/1", leftCalls, rightCalls)
	}
	if fallbackCalls != 1 {
		t.Fatalf("fallback calls=%d, want 1", fallbackCalls)
	}
}

func TestTableViewOnJoinCancellationOverridesPermanentHandlerError(t *testing.T) {
	leftSource := tableViewTestSource(t)
	right, err := NewTable([]TableColumn{{Name: "key", TypeName: "number"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := NewTable(append(leftSource.Columns(), right.Columns()...), nil)
	if err != nil {
		t.Fatal(err)
	}
	host, cancel := stdcontext.WithCancel(stdcontext.Background())
	defer cancel()
	leftCalls, rightCalls, fallbackCalls := 0, 0, 0
	leftHandler := FunctionValue(&NativeFunction{Name: "test.LeftOnJoinCancelAndFail", Parameters: tableViewOnJoinParameters(), Contextual: func([]Value, *EvaluationContext) (Value, error) {
		leftCalls++
		cancel()
		return Value{}, fmt.Errorf("left connector failed")
	}})
	rightHandler := FunctionValue(&NativeFunction{Name: "test.RightOnJoinMustNotRun", Parameters: tableViewOnJoinParameters(), Contextual: func([]Value, *EvaluationContext) (Value, error) {
		rightCalls++
		return TableValue(expected), nil
	}})
	leftHandlers := tableViewHandlersValue(t, RecordField{Name: "OnJoin", Value: leftHandler})
	rightHandlers := tableViewHandlersValue(t, RecordField{Name: "OnJoin", Value: rightHandler})
	leftValue, err := tableView([]Value{TableValue(leftSource), leftHandlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	rightValue, err := tableView([]Value{TableValue(right), rightHandlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	leftView, _ := leftValue.Table()
	rightView, _ := rightValue.Table()
	fallback := func() (*Table, error) { fallbackCalls++; return expected, nil }
	result, got := tableViewApplyJoin(leftView, rightView, []string{"id"}, []string{"key"}, JoinKindInner, NumberFromInt64(0), NewEvaluationContextWithContext(host), fallback)
	if !errors.Is(got, stdcontext.Canceled) {
		t.Fatalf("join error=%v, want context cancellation", got)
	}
	if result != nil {
		t.Fatal("canceled join unexpectedly returned a table")
	}
	if leftCalls != 1 || rightCalls != 0 {
		t.Fatalf("left/right callback calls=%d/%d, want 1/0", leftCalls, rightCalls)
	}
	if fallbackCalls != 1 {
		t.Fatalf("fallback calls=%d, want 1", fallbackCalls)
	}
}

func TestTableViewCanceledHandlerPanicRemainsRetryable(t *testing.T) {
	source := tableViewTestSource(t)
	host, cancel := stdcontext.WithCancel(stdcontext.Background())
	attempts := 0
	getRows := FunctionValue(&NativeFunction{
		Name: "test.GetRowsPanicAfterCancel",
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			attempts++
			if attempts == 1 {
				cancel()
				panic("connector panic during canceled request")
			}
			return TableValue(source), nil
		},
	})
	handlers := tableViewHandlersValue(t, RecordField{Name: "GetRows", Value: getRows})
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	if _, _, err := iterator.Next(NewEvaluationContextWithContext(host)); !errors.Is(err, stdcontext.Canceled) {
		t.Fatalf("first Next error=%v, want context.Canceled", err)
	}
	if attempts != 1 {
		t.Fatalf("GetRows attempts after canceled panic=%d, want 1", attempts)
	}

	_, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next ok=%v err=%v", ok, err)
	}
	if attempts != 2 {
		t.Fatalf("GetRows attempts after retry=%d, want 2", attempts)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestTableViewCanceledClosurePanicRemainsRetryable(t *testing.T) {
	source := tableViewTestSource(t)
	host, cancel := stdcontext.WithCancel(stdcontext.Background())
	attempts := 0
	getRows := tableViewTestClosure(func(*EvaluationContext) (Value, error) {
		attempts++
		if attempts == 1 {
			cancel()
			panic("closure panic during canceled request")
		}
		return TableValue(source), nil
	})
	handlers := tableViewHandlersValue(t, RecordField{Name: "GetRows", Value: getRows})
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := iterator.Next(NewEvaluationContextWithContext(host)); !errors.Is(err, stdcontext.Canceled) {
		t.Fatalf("first Next error=%v, want context.Canceled", err)
	}
	_, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next ok=%v err=%v", ok, err)
	}
	if attempts != 2 {
		t.Fatalf("GetRows attempts=%d, want 2", attempts)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestTableViewCanceledMErrorRemainsRetryable(t *testing.T) {
	source := tableViewTestSource(t)
	host, cancel := stdcontext.WithCancel(stdcontext.Background())
	attempts := 0
	getRows := FunctionValue(&NativeFunction{
		Name: "test.GetRowsMErrorAfterCancel",
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			attempts++
			if attempts == 1 {
				cancel()
				return ErrorValue("connector failure", TextValue("temporary connector failure")), nil
			}
			return TableValue(source), nil
		},
	})
	handlers := tableViewHandlersValue(t, RecordField{Name: "GetRows", Value: getRows})
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := iterator.Next(NewEvaluationContextWithContext(host)); !errors.Is(err, stdcontext.Canceled) {
		t.Fatalf("first Next error=%v, want context.Canceled", err)
	}
	_, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next ok=%v err=%v", ok, err)
	}
	if attempts != 2 {
		t.Fatalf("GetRows attempts=%d, want 2", attempts)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestTableViewHandlerPanicWithoutCancellationIsPermanent(t *testing.T) {
	source := tableViewTestSource(t)
	attempts := 0
	getRows := FunctionValue(&NativeFunction{
		Name: "test.GetRowsPermanentPanic",
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			attempts++
			panic("permanent connector panic")
		},
	})
	handlers := tableViewHandlersValue(t, RecordField{Name: "GetRows", Value: getRows})
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	_, _, firstErr := iterator.Next(NewEvaluationContext())
	if firstErr == nil || !strings.Contains(firstErr.Error(), "permanent connector panic") {
		t.Fatalf("first Next error=%v, want permanent panic", firstErr)
	}
	_, _, secondErr := iterator.Next(NewEvaluationContext())
	if secondErr == nil || secondErr.Error() != firstErr.Error() {
		t.Fatalf("second Next error=%v, want cached terminal error %v", secondErr, firstErr)
	}
	if attempts != 1 {
		t.Fatalf("GetRows attempts=%d, want 1 after permanent failure", attempts)
	}
	if closeErr := iterator.Close(); closeErr == nil ||
		!strings.Contains(closeErr.Error(), "permanent connector panic") {
		t.Fatalf("Close error=%v, want replayed terminal panic diagnostic", closeErr)
	}
}

type tableViewCloseTrackingIterator struct {
	row        Value
	nextCalls  int
	closeCalls int
	closeErr   error
}

func (it *tableViewCloseTrackingIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextCalls == 1 {
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *tableViewCloseTrackingIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *tableViewCloseTrackingIterator) tableIteratorCleanupPending() bool { return false }

func TestTableViewCloseBeforeFirstNextDoesNotInitializeHandlers(t *testing.T) {
	source := tableViewTestSource(t)
	accessCalls, rowCalls := 0, 0
	onAccess := FunctionValue(&NativeFunction{Contextual: func([]Value, *EvaluationContext) (Value, error) {
		accessCalls++
		return NullValue(), nil
	}})
	getRows := FunctionValue(&NativeFunction{Contextual: func([]Value, *EvaluationContext) (Value, error) {
		rowCalls++
		return TableValue(source), nil
	}})
	handlers := tableViewHandlersValue(t,
		RecordField{Name: "OnAccess", Value: onAccess},
		RecordField{Name: "GetRows", Value: getRows},
	)
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if accessCalls != 0 || rowCalls != 0 {
		t.Fatalf("Close invoked lazy handlers: OnAccess=%d GetRows=%d, want 0/0", accessCalls, rowCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || err != nil {
		t.Fatalf("Next after Close ok=%t err=%v, want clean closed state", ok, err)
	}
}

func TestTableViewCloseIsIdempotentAndPreservesCloseError(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(7)})
	if err != nil {
		t.Fatal(err)
	}
	closeFailure := errors.New("upstream close failed")
	upstream := &tableViewCloseTrackingIterator{row: row, closeErr: closeFailure}
	source, err := NewLazyTable([]TableColumn{{Name: "id", TypeName: "number"}}, func() (TableRowIterator, error) {
		return upstream, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	handlers := tableViewHandlersValue(t)
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || !ok {
		t.Fatalf("first Next ok=%t err=%v, want row", ok, err)
	}
	firstCloseErr := iterator.Close()
	if !errors.Is(firstCloseErr, closeFailure) {
		t.Fatalf("first Close error=%v, want upstream close error", firstCloseErr)
	}
	if err := iterator.Close(); !errors.Is(err, closeFailure) {
		t.Fatalf("second Close error=%v, want same upstream close cause", err)
	}
	if upstream.closeCalls != 1 {
		t.Fatalf("upstream Close calls=%d, want exactly 1", upstream.closeCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, closeFailure) {
		t.Fatalf("Next after Close ok=%t err=%v, want preserved close error", ok, err)
	}
}

func TestTableViewExhaustionReturnsAndCachesCloseError(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(7)})
	if err != nil {
		t.Fatal(err)
	}
	closeFailure := errors.New("close failed at exhaustion")
	upstream := &tableViewCloseTrackingIterator{row: row, closeErr: closeFailure}
	source, err := NewLazyTable([]TableColumn{{Name: "id", TypeName: "number"}}, func() (TableRowIterator, error) {
		return upstream, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := tableView([]Value{TableValue(source), tableViewHandlersValue(t)}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || !ok {
		t.Fatalf("row Next ok=%t err=%v, want row", ok, err)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, closeFailure) {
		t.Fatalf("exhaustion Next ok=%t err=%v, want close failure", ok, err)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, closeFailure) {
		t.Fatalf("repeated Next ok=%t err=%v, want cached close failure", ok, err)
	}
	if upstream.closeCalls != 1 {
		t.Fatalf("upstream Close calls=%d, want exactly 1", upstream.closeCalls)
	}
}

type tableViewFailingIterator struct {
	nextErr    error
	closeErr   error
	nextCalls  int
	closeCalls int
}

func (it *tableViewFailingIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	return Value{}, false, it.nextErr
}

func (it *tableViewFailingIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *tableViewFailingIterator) tableIteratorCleanupPending() bool { return false }

func TestTableViewFailureJoinsAndCachesUpstreamCloseError(t *testing.T) {
	evaluationFailure := errors.New("upstream iteration failed")
	cleanupFailure := errors.New("upstream cleanup failed")
	upstream := &tableViewFailingIterator{nextErr: evaluationFailure, closeErr: cleanupFailure}
	source, err := NewLazyTable([]TableColumn{{Name: "id", TypeName: "number"}}, func() (TableRowIterator, error) {
		return upstream, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := tableView([]Value{TableValue(source), tableViewHandlersValue(t)}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(firstErr, evaluationFailure) || !errors.Is(firstErr, cleanupFailure) {
		t.Fatalf("first Next ok=%t err=%v, want both evaluation and cleanup causes", ok, firstErr)
	}
	_, ok, secondErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(secondErr, evaluationFailure) || !errors.Is(secondErr, cleanupFailure) {
		t.Fatalf("repeated Next ok=%t err=%v, want both cached causes", ok, secondErr)
	}
	if firstErr.Error() != secondErr.Error() {
		t.Fatalf("terminal error changed after retry: first=%q second=%q", firstErr, secondErr)
	}
	if upstream.nextCalls != 1 || upstream.closeCalls != 1 {
		t.Fatalf("upstream Next/Close calls=%d/%d, want 1/1", upstream.nextCalls, upstream.closeCalls)
	}
	if closeErr := iterator.Close(); !errors.Is(closeErr, cleanupFailure) {
		t.Fatalf("Close after terminal failure=%v, want cleanup cause", closeErr)
	}
	if upstream.closeCalls != 1 {
		t.Fatalf("upstream Close calls after repeated Close=%d, want 1", upstream.closeCalls)
	}
}

type tableViewClosePanicIterator struct {
	nextErr    error
	nextCalls  int
	closeCalls int
}

func (it *tableViewClosePanicIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	return Value{}, false, it.nextErr
}

func (it *tableViewClosePanicIterator) Close() error {
	it.closeCalls++
	panic("cleanup panic")
}

func (it *tableViewClosePanicIterator) tableIteratorCleanupPending() bool { return false }

func TestTableViewClosePanicDoesNotMaskEvaluationFailure(t *testing.T) {
	evaluationFailure := errors.New("source read failed")
	upstream := &tableViewClosePanicIterator{nextErr: evaluationFailure}
	source, err := NewLazyTable([]TableColumn{{Name: "id", TypeName: "number"}}, func() (TableRowIterator, error) {
		return upstream, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := tableView([]Value{TableValue(source), tableViewHandlersValue(t)}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	_, _, firstErr := iterator.Next(NewEvaluationContext())
	if !errors.Is(firstErr, evaluationFailure) || !strings.Contains(firstErr.Error(), "table iterator Close panicked: cleanup panic") {
		t.Fatalf("Next error=%v, want evaluation failure and recovered cleanup panic", firstErr)
	}
	_, _, secondErr := iterator.Next(NewEvaluationContext())
	if secondErr == nil || secondErr.Error() != firstErr.Error() {
		t.Fatalf("cached Next error=%v, want original combined error %v", secondErr, firstErr)
	}
	if upstream.nextCalls != 1 || upstream.closeCalls != 1 {
		t.Fatalf("upstream Next/Close calls=%d/%d, want 1/1", upstream.nextCalls, upstream.closeCalls)
	}
}

func TestTableViewCommitsCompletedOnAccessBeforeCancellation(t *testing.T) {
	source := tableViewTestSource(t)
	host, cancel := stdcontext.WithCancel(stdcontext.Background())
	calls := 0
	onAccess := FunctionValue(&NativeFunction{
		Name: "test.cancelAfterOnAccess",
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			calls++
			cancel()
			return NullValue(), nil
		},
	})
	handlers := tableViewHandlersValue(t, RecordField{Name: "OnAccess", Value: onAccess})
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := iterator.Next(NewEvaluationContextWithContext(host)); !errors.Is(err, stdcontext.Canceled) {
		t.Fatalf("first Next error=%v, want cancellation", err)
	}
	_, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next ok=%v err=%v, want row", ok, err)
	}
	if calls != 1 {
		t.Fatalf("OnAccess calls=%d, want exactly once", calls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestTableViewDoesNotReplayOnAccessWhenGetRowsRetries(t *testing.T) {
	source := tableViewTestSource(t)
	onAccessCalls, getRowsCalls := 0, 0
	onAccess := FunctionValue(&NativeFunction{
		Name: "test.onAccessBeforeTransientGetRows",
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			onAccessCalls++
			return NullValue(), nil
		},
	})
	getRows := FunctionValue(&NativeFunction{
		Name: "test.transientGetRowsAfterOnAccess",
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			getRowsCalls++
			if getRowsCalls == 1 {
				return Value{}, stdcontext.Canceled
			}
			return TableValue(source), nil
		},
	})
	handlers := tableViewHandlersValue(t,
		RecordField{Name: "OnAccess", Value: onAccess},
		RecordField{Name: "GetRows", Value: getRows},
	)
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, stdcontext.Canceled) {
		t.Fatalf("first Next ok=%t err=%v, want transient GetRows cancellation", ok, err)
	}
	if onAccessCalls != 1 || getRowsCalls != 1 {
		t.Fatalf("after transient GetRows failure: OnAccess/GetRows calls=%d/%d, want 1/1", onAccessCalls, getRowsCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || !ok {
		t.Fatalf("retry Next ok=%t err=%v, want row", ok, err)
	}
	if onAccessCalls != 1 || getRowsCalls != 2 {
		t.Fatalf("after retry: OnAccess/GetRows calls=%d/%d, want 1/2", onAccessCalls, getRowsCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestTableViewRetainsCompletedGetRowsBeforeCancellation(t *testing.T) {
	source := tableViewTestSource(t)
	host, cancel := stdcontext.WithCancel(stdcontext.Background())
	calls := 0
	getRows := FunctionValue(&NativeFunction{
		Name: "test.cancelAfterGetRows",
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			calls++
			cancel()
			return TableValue(source), nil
		},
	})
	handlers := tableViewHandlersValue(t, RecordField{Name: "GetRows", Value: getRows})
	result, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := result.Table()
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := iterator.Next(NewEvaluationContextWithContext(host)); !errors.Is(err, stdcontext.Canceled) {
		t.Fatalf("first Next error=%v, want cancellation", err)
	}
	_, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next ok=%v err=%v, want row", ok, err)
	}
	if calls != 1 {
		t.Fatalf("GetRows calls=%d, want exactly once", calls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}
