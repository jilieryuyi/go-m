package runtime

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

// P8-182 exercises the complete supported M expression path: parsing,
// standard-library binding, evaluation, relational composition, and row
// materialization. It deliberately uses M source rather than direct Go APIs.
func TestMSourceExecutesJoinDistinctAndGroupEndToEnd(t *testing.T) {
	source := `let
		departments = Table.FromRows(
			{{1, "North"}, {2, "South"}},
			{"id", "region"}
		),
		orders = Table.FromRows(
			{{1, 10}, {1, 10}, {2, 20}, {2, 20}},
			{"dept_id", "amount"}
		),
		joined = Table.Join(orders, "dept_id", departments, "id"),
		uniqueRows = Table.Distinct(joined),
		grouped = Table.Group(
			uniqueRows,
			{"region"},
			{{"rowCount", each Table.RowCount(_)}}
		)
	in
		grouped`

	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse M query: %v", diagnostics)
	}
	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatalf("install standard library: %v", err)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, environment)
	if err != nil {
		t.Fatalf("evaluate M query: %v", err)
	}
	result, ok := value.Table()
	if !ok {
		t.Fatalf("M query returned %v, want table", value.Kind())
	}
	if got := result.ColumnNames(); len(got) != 2 || got[0] != "region" || got[1] != "rowCount" {
		t.Fatalf("M query columns = %v, want [region rowCount]", got)
	}

	materialized, err := result.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatalf("materialize M query result: %v", err)
	}
	if materialized.RowCount() != 2 {
		t.Fatalf("M query returned %d groups, want 2", materialized.RowCount())
	}
	for i, expectedRegion := range []string{"North", "South"} {
		region, foundRegion, fieldErr := materialized.rows[i].FieldWithContext("region", NewEvaluationContext())
		if fieldErr != nil || !foundRegion {
			t.Fatalf("row %d region: value=%v found=%t err=%v", i, region, foundRegion, fieldErr)
		}
		if got, _ := region.Text(); got != expectedRegion {
			t.Fatalf("row %d region=%q, want %q", i, got, expectedRegion)
		}
		count, foundCount, fieldErr := materialized.rows[i].FieldWithContext("rowCount", NewEvaluationContext())
		if fieldErr != nil || !foundCount || count.String() != "1" {
			t.Fatalf("row %d rowCount: value=%v found=%t err=%v, want 1", i, count, foundCount, fieldErr)
		}
	}
}

 
// P10-885 exercises TransformColumns inside a real M-source relational
// pipeline. This guards parser binding, closure invocation, schema propagation,
// filter/project composition, and duplicate elimination as one execution path.
func TestMSourceExecutesTransformFilterProjectDistinctEndToEnd(t *testing.T) {
	source := `let
		input = Table.FromRows(
			{{1, 10, "a"}, {2, 20, "b"}, {2, 20, "b"}, {3, 30, "c"}},
			{"id", "amount", "tag"}
		),
		transformed = Table.TransformColumns(
			input,
			{{"amount", each _ * 2, type number}}
		),
		filtered = Table.SelectRows(transformed, each [amount] >= 40),
		projected = Table.SelectColumns(filtered, {"id", "amount"}),
		uniqueRows = Table.Distinct(projected)
	in
		uniqueRows`

	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse M query: %v", diagnostics)
	}
	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatalf("install standard library: %v", err)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, environment)
	if err != nil {
		t.Fatalf("evaluate M query: %v", err)
	}
	result, ok := value.Table()
	if !ok {
		t.Fatalf("M query returned %v, want table", value.Kind())
	}
	if got := result.ColumnNames(); len(got) != 2 || got[0] != "id" || got[1] != "amount" {
		t.Fatalf("M query columns = %v, want [id amount]", got)
	}
	plan := result.Plan()
	var hasOperation func(TablePlanNode, string) bool
	hasOperation = func(node TablePlanNode, operation string) bool {
		if node.Operation == operation {
			return true
		}
		for _, child := range node.Children {
			if hasOperation(child, operation) {
				return true
			}
		}
		return false
	}
	// Optimizer rewrites may move or eliminate relational nodes, so only
	// assert the stable Distinct root and projected-column operator here.
	if plan.Operation != "Distinct" || !hasOperation(plan, "SelectColumns") {
		t.Fatalf("unexpected M pipeline plan: %#v", plan)
	}

	materialized, err := result.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatalf("materialize M query result: %v", err)
	}
	if materialized.RowCount() != 2 {
		t.Fatalf("M query returned %d rows, want 2", materialized.RowCount())
	}
	for i, expected := range []struct{ id, amount string }{{"2", "40"}, {"3", "60"}} {
		id, foundID, fieldErr := materialized.rows[i].FieldWithContext("id", NewEvaluationContext())
		if fieldErr != nil || !foundID || id.String() != expected.id {
			t.Fatalf("row %d id=(%v,%t,%v), want %s", i, id, foundID, fieldErr, expected.id)
		}
		amount, foundAmount, fieldErr := materialized.rows[i].FieldWithContext("amount", NewEvaluationContext())
		if fieldErr != nil || !foundAmount || amount.String() != expected.amount {
			t.Fatalf("row %d amount=(%v,%t,%v), want %s", i, amount, foundAmount, fieldErr, expected.amount)
		}
	}
	columns := result.Columns()
	if len(columns) != 2 || columns[1].Name != "amount" || columns[1].Type == nil || columns[1].TypeName != "number" {
		t.Fatalf("projected amount schema = %#v, want number", columns)
	}
}


// P10-890 exercises nested lazy ownership across a real M expression:
// TransformColumns supplies a lazy table iterator to TransformRows' memoized
// list generator. Different consumer contexts demand successive list items.
func TestMSourceNestedTransformColumnsAndRowsAcrossContexts(t *testing.T) {
	source := `let
		input = Table.FromRows(
			{{1, 10}, {2, 20}, {3, 30}},
			{"id", "amount"}
		),
		columns = Table.TransformColumns(
			input,
			{{"amount", each _ * 2, type number}}
		),
		rows = Table.TransformRows(columns, each _)
	in
		rows`

	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse M query: %v", diagnostics)
	}
	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatalf("install standard library: %v", err)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, environment)
	if err != nil {
		t.Fatalf("evaluate nested M query: %v", err)
	}
	if value.Kind() != KindList {
		t.Fatalf("nested M query returned %v, want list", value.Kind())
	}

	for i, expected := range []struct{ id, amount string }{
		{"1", "20"}, {"2", "40"}, {"3", "60"},
	} {
		// Successive demands intentionally use different EvaluationContexts.
		ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
		row, itemErr := value.ListItem(ctx, int64(i))
		if itemErr != nil {
			t.Fatalf("ListItem(%d): %v", i, itemErr)
		}
		id, foundID, fieldErr := row.FieldWithContext("id", NewEvaluationContext())
		if fieldErr != nil || !foundID || id.String() != expected.id {
			t.Fatalf("row %d id=(%v,%t,%v), want %s", i, id, foundID, fieldErr, expected.id)
		}
		amount, foundAmount, fieldErr := row.FieldWithContext("amount", NewEvaluationContext())
		if fieldErr != nil || !foundAmount || amount.String() != expected.amount {
			t.Fatalf("row %d amount=(%v,%t,%v), want %s", i, amount, foundAmount, fieldErr, expected.amount)
		}
	}
	if _, err := value.ListItem(NewEvaluationContext(), 3); !errors.Is(err, ErrListIndexOutOfRange) {
		t.Fatalf("nested list EOF error=%v, want ErrListIndexOutOfRange", err)
	}
}


// P10-891 exercises cancellation between an inner TransformColumns cell
// commit and the outer TransformRows list-item publication.
func TestMSourceNestedTransformsResumeCommittedInnerCellAfterCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	gateCalls := 0
	var trace []string
	tracef := func(format string, args ...any) {
		trace = append(trace, fmt.Sprintf(format, args...))
	}
	gate := FunctionValue(&NativeFunction{
		Name: "GateAndCancelOnce",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, callbackContext *EvaluationContext) (Value, error) {
			gateCalls++
			tracef("gate entry #%d context=%p deferred=%t completionEpoch=%d hostErr=%v stack:\n%s", gateCalls, callbackContext, callbackContext.postCancellationDeferred(), callbackContext.postCancellationCompletionEpoch(), callbackContext.HostContext().Err(), debug.Stack())
			if len(args) != 1 {
				return Value{}, ErrTypeMismatch
			}
			n, ok := args[0].Number()
			if !ok {
				return Value{}, ErrTypeMismatch
			}
			if gateCalls == 1 {
				cancel()
			}
			tracef("gate return #%d context=%p deferred=%t hostErr=%v", gateCalls, callbackContext, callbackContext.postCancellationDeferred(), callbackContext.HostContext().Err())
			return NumberFromInt64(n.Num().Int64() * 2), nil
		},
	})

	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatal(err)
	}
	if err := environment.Define("GateAndCancelOnce", gate); err != nil {
		t.Fatal(err)
	}
	program, diagnostics := parser.Parse(`let
		input = Table.FromRows(
			{{1, 10}, {2, 20}},
			{"id", "amount"}
		),
		columns = Table.TransformColumns(
			input,
			{{"amount", each GateAndCancelOnce(_), type number}}
		),
		rows = Table.TransformRows(columns, each _)
	in
		rows`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse nested cancellation query: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, environment)
	if err != nil {
		t.Fatalf("evaluate nested cancellation query: %v", err)
	}
	if value.Kind() != KindList {
		t.Fatalf("nested query returned %v, want list", value.Kind())
	}

	var firstDemandErr error
	restoreObserver := setTableIteratorNextBudgetObserver(func(observation tableIteratorNextBudgetObservation) {
		switch iterator := observation.iterator.(type) {
		case *transformColumnsTableIterator:
			thunks := make([]string, 0, len(iterator.pendingRow.lazyFields))
			for _, field := range iterator.pendingRow.lazyFields {
				if field.Thunk == nil {
					thunks = append(thunks, fmt.Sprintf("%s=<nil>", field.Name))
					continue
				}
				field.Thunk.mu.Lock()
				state := field.Thunk.state
				valueKind := field.Thunk.value.Kind()
				thunkErr := field.Thunk.err
				field.Thunk.mu.Unlock()
				thunks = append(thunks, fmt.Sprintf("%s=%p(state=%d,valueKind=%d,err=%v)", field.Name, field.Thunk, state, valueKind, thunkErr))
			}
			tracef("Next transformColumns=%p context=%p fieldIndex=%d fieldsReady=%t pendingRow=%t pendingRowLazyThunks=[%s] pendingResult=%t err=%v", iterator, observation.context, iterator.fieldIndex, iterator.fieldsReady, iterator.hasPendingRow, strings.Join(thunks, ","), iterator.hasPendingResult, observation.err)
		case *validatingTableIterator:
			tracef("Next validator=%p child=%T/%p context=%p pendingRow=%t normalized=%t err=%v", iterator, iterator.inner, iterator.inner, observation.context, iterator.hasPendingRow, iterator.pendingRowNormalized, observation.err)
		default:
			tracef("Next iterator=%T ptr=%p context=%p err=%v", observation.iterator, observation.iterator, observation.context, observation.err)
		}
	})
	defer restoreObserver()
	_, firstDemandErr = value.ListItem(NewEvaluationContextWithContext(host), 0)
	if !errors.Is(firstDemandErr, context.Canceled) {
		t.Fatalf("first demand error=%v, want context.Canceled", firstDemandErr)
	}
	if gateCalls != 1 {
		t.Fatalf("inner callback calls after cancellation=%d, want 1; trace:\n%s", gateCalls, strings.Join(trace, "\n"))
	}

	row, err := value.ListItem(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatalf("retry first item: %v", err)
	}
	amount, found, err := row.FieldWithContext("amount", NewEvaluationContext())
	if err != nil || !found || amount.String() != "20" {
		t.Fatalf("resumed amount=(%v,%t,%v), want 20", amount, found, err)
	}
	if gateCalls != 1 {
		t.Fatalf("committed inner callback replayed on retry: calls=%d, want 1; trace:\n%s", gateCalls, strings.Join(trace, "\n"))
	}

	second, err := value.ListItem(NewEvaluationContext(), 1)
	if err != nil {
		t.Fatalf("second item: %v", err)
	}
	amount, found, err = second.FieldWithContext("amount", NewEvaluationContext())
	if err != nil || !found || amount.String() != "40" {
		t.Fatalf("second amount=(%v,%t,%v), want 40", amount, found, err)
	}
	if gateCalls != 2 {
		t.Fatalf("callback calls after second item=%d, want 2", gateCalls)
	}
}
