package runtime

import (
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

// P10-750 verifies Table.View through the public M source path: parsing,
// standard-library installation, lazy handler invocation, and table operators.
func evaluateMSourceWithStandardLibrary(t *testing.T, source string) Value {
	t.Helper()
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse M source: %v", diagnostics)
	}
	if program.Expression == nil {
		t.Fatal("parser returned a nil expression")
	}
	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatalf("install standard library: %v", err)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, environment)
	if err != nil {
		t.Fatalf("evaluate M source: %v", err)
	}
	return value
}

func TestMSourceTableViewGetRowsHandlerParticipatesInTablePipeline(t *testing.T) {
	source := `let
		source = Table.FromRecords({[id = 1]}),
		view = Table.View(source, [
			OnAccess = () => null,
			GetRows = () => Table.FromRecords({[id = 9]})
		]),
		selected = Table.SelectRows(view, each [id] = 9)
	in
		Table.RowCount(selected)`

	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "1" {
		t.Fatalf("M Table.View pipeline result=%v, want 1", value)
	}
}

func TestMSourceTableViewWithoutGetRowsUsesOriginalSource(t *testing.T) {
	source := `let
		source = Table.FromRecords({[id = 1], [id = 2]}),
		view = Table.View(source, [])
	in
		Table.RowCount(Table.SelectRows(view, each [id] = 1))`

	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "1" {
		t.Fatalf("M Table.View fallback result=%v, want 1", value)
	}
}

func TestMSourceTableViewGetRowsMustPreserveSourceSchema(t *testing.T) {
	source := `let
		source = Table.FromRecords({[id = 1]}),
		view = Table.View(source, [
			GetRows = () => Table.FromRecords({[other = 9]})
		])
	in
		Table.RowCount(view)`

	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse M source: %v", diagnostics)
	}
	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatal(err)
	}
	_, err := NewEvaluator().Evaluate(program.Expression, environment)
	if err == nil {
		t.Fatal("M Table.View accepted a GetRows result with a different schema")
	}
}

func TestMSourceTableViewDefersOnAccessUntilRowsAreRequested(t *testing.T) {
	source := `let
		view = Table.View(
			Table.FromRecords({[id = 1]}),
			[OnAccess = () => error "OnAccess must remain deferred"]
		)
	in
		Table.ColumnCount(view)`

	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "1" {
		t.Fatalf("M Table.View metadata-only result=%v, want 1", value)
	}
}

func TestMSourceTableViewPropagatesOnAccessFailureOnDemand(t *testing.T) {
	source := `let
		view = Table.View(
			Table.FromRecords({[id = 1]}),
			[OnAccess = () => error "OnAccess callback failed"]
		)
	in
		Table.RowCount(view)`

	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse M source: %v", diagnostics)
	}
	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatal(err)
	}
	_, err := NewEvaluator().Evaluate(program.Expression, environment)
	if err == nil || !strings.Contains(err.Error(), "OnAccess callback failed") {
		t.Fatalf("M OnAccess error=%v, want callback failure", err)
	}
}

func TestMSourceTableViewPropagatesGetRowsFailureOnDemand(t *testing.T) {
	source := `let
		view = Table.View(
			Table.FromRecords({[id = 1]}),
			[GetRows = () => error "GetRows callback failed"]
		)
	in
		Table.RowCount(view)`

	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse M source: %v", diagnostics)
	}
	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatal(err)
	}
	_, err := NewEvaluator().Evaluate(program.Expression, environment)
	if err == nil || !strings.Contains(err.Error(), "GetRows callback failed") {
		t.Fatalf("M GetRows error=%v, want callback failure", err)
	}
}

func TestMSourceTableViewHandlersAreInvokedWithoutArguments(t *testing.T) {
	source := `let
		view = Table.View(
			Table.FromRecords({[id = 1]}),
			[OnAccess = (required as number) => null]
		)
	in
		Table.RowCount(view)`

	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse M source: %v", diagnostics)
	}
	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatal(err)
	}
	_, err := NewEvaluator().Evaluate(program.Expression, environment)
	if err == nil {
		t.Fatal("OnAccess handler with a required positional parameter unexpectedly succeeded")
	}
}

func TestMSourceTableViewIgnoresOnAccessReturnValue(t *testing.T) {
	source := `let
		view = Table.View(
			Table.FromRecords({[id = 1]}),
			[OnAccess = () => 123]
		)
	in
		Table.RowCount(view)`

	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "1" {
		t.Fatalf("M Table.View ignored OnAccess return result incorrectly: %v", value)
	}
}


func TestMSourceTableViewIgnoresUnknownHandlerWithoutEvaluatingIt(t *testing.T) {
	source := `let
		view = Table.View(
			Table.FromRecords({[id = 1]}),
			[
				FutureHandler = error "unknown handler must stay unevaluated",
				GetRows = () => Table.FromRecords({[id = 2]})
			]
		)
	in
		Table.RowCount(view)`

	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "1" {
		t.Fatalf("M Table.View unknown-handler result=%v, want 1", value)
	}
}

func TestMSourceTableViewAcceptsNullImplementedHandlers(t *testing.T) {
	source := `let
		view = Table.View(
			Table.FromRecords({[id = 1]}),
			[OnAccess = null, GetRows = null]
		)
	in
		Table.RowCount(view)`

	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "1" {
		t.Fatalf("M Table.View null-handler result=%v, want 1", value)
	}
}

func TestMSourceTableViewGetRowsMustBeInvokedWithoutArguments(t *testing.T) {
	source := `let
		view = Table.View(
			Table.FromRecords({[id = 1]}),
			[GetRows = (required as number) => Table.FromRecords({[id = required]})]
		)
	in
		Table.RowCount(view)`

	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse M source: %v", diagnostics)
	}
	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatal(err)
	}
	_, err := NewEvaluator().Evaluate(program.Expression, environment)
	if err == nil {
		t.Fatal("GetRows handler with a required positional parameter unexpectedly succeeded")
	}
}


func TestMSourceTableViewOnTakeInterceptsFirstN(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1], [id = 2], [id = 3]}),
		view = Table.View(base, [OnTake = (count as number) => Table.FirstN(base, 1)])
	in
		Table.RowCount(Table.FirstN(view, 2))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "1" {
		t.Fatalf("OnTake result=%v, want 1 (handler result)", value)
	}
}

func TestMSourceTableViewOnSkipInterceptsSkip(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1], [id = 2], [id = 3]}),
		view = Table.View(base, [OnSkip = (count as number) => Table.Skip(base, 2)])
	in
		Table.RowCount(Table.Skip(view, 1))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "1" {
		t.Fatalf("OnSkip result=%v, want 1 (handler result)", value)
	}
}

func TestMSourceTableViewOnTakeReceivesRequestedCount(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1], [id = 2], [id = 3]}),
		view = Table.View(base, [OnTake = (count as number) =>
			if count = 2 then Table.FirstN(base, 1) else error "unexpected OnTake count"])
	in
		Table.RowCount(Table.FirstN(view, 2))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "1" {
		t.Fatalf("OnTake count argument result=%v, want 1", value)
	}
}

func TestMSourceTableViewOnSkipReceivesRequestedCount(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1], [id = 2], [id = 3]}),
		view = Table.View(base, [OnSkip = (count as number) =>
			if count = 1 then Table.Skip(base, 2) else error "unexpected OnSkip count"])
	in
		Table.RowCount(Table.Skip(view, 1))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "1" {
		t.Fatalf("OnSkip count argument result=%v, want 1", value)
	}
}

func TestMSourceTableViewOnTakeRejectsIncompatibleSchemaAndFallsBack(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1], [id = 2], [id = 3]}),
		wrong = Table.FromRecords({[unexpected = 99]}),
		view = Table.View(base, [OnTake = (count as number) => wrong])
	in
		Table.RowCount(Table.FirstN(view, 2))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "2" {
		t.Fatalf("OnTake incompatible-schema fallback result=%v, want 2", value)
	}
}

func TestMSourceTableViewOnSkipRejectsIncompatibleSchemaAndFallsBack(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1], [id = 2], [id = 3]}),
		wrong = Table.FromRecords({[unexpected = 99]}),
		view = Table.View(base, [OnSkip = (count as number) => wrong])
	in
		Table.RowCount(Table.Skip(view, 1))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "2" {
		t.Fatalf("OnSkip incompatible-schema fallback result=%v, want 2", value)
	}
}

func TestMSourceTableViewOnTakeFailureFallsBackToLocalOperation(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1], [id = 2], [id = 3]}),
		view = Table.View(base, [OnTake = (count as number) => error "folding unavailable"])
	in
		Table.RowCount(Table.FirstN(view, 2))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "2" {
		t.Fatalf("OnTake fallback result=%v, want 2", value)
	}
}

func TestMSourceTableViewOnSkipFailureFallsBackToLocalOperation(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1], [id = 2], [id = 3]}),
		view = Table.View(base, [OnSkip = (count as number) => error "folding unavailable"])
	in
		Table.RowCount(Table.Skip(view, 1))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "2" {
		t.Fatalf("OnSkip fallback result=%v, want 2", value)
	}
}

func TestMSourceTableViewOnSelectRowsInterceptsSelectRows(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1], [id = 2], [id = 3]}),
		view = Table.View(base, [OnSelectRows = (predicate as function) => Table.SelectRows(base, each [id] > 1)])
	in
		Table.RowCount(Table.SelectRows(view, each [id] = 1))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "2" {
		t.Fatalf("OnSelectRows result=%v, want 2 (handler result)", value)
	}
}

func TestMSourceTableViewOnSelectRowsFailureFallsBackToLocalOperation(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1], [id = 2], [id = 3]}),
		view = Table.View(base, [OnSelectRows = (predicate as function) => error "folding unavailable"])
	in
		Table.RowCount(Table.SelectRows(view, each [id] > 1))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "2" {
		t.Fatalf("OnSelectRows fallback result=%v, want 2", value)
	}
}

func TestMSourceTableViewOnSelectRowsRejectsIncompatibleSchemaAndFallsBack(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1], [id = 2], [id = 3]}),
		wrong = Table.FromRecords({[other = 1]}),
		view = Table.View(base, [OnSelectRows = (predicate as function) => wrong])
	in
		Table.RowCount(Table.SelectRows(view, each [id] > 1))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "2" {
		t.Fatalf("OnSelectRows schema fallback result=%v, want 2", value)
	}
}

func TestMSourceTableViewOnSortInterceptsSort(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1], [id = 2], [id = 3]}),
		view = Table.View(base, [OnSort = (criteria as list) => Table.Sort(base, {{"id", Order.Descending}})])
	in
		Table.First(Table.Sort(view, {{"id", Order.Ascending}}))[id]`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "3" {
		t.Fatalf("OnSort result=%v, want 3 (handler result)", value)
	}
}

func TestMSourceTableViewOnSortReceivesNormalizedCriteria(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1], [id = 2], [id = 3]}),
		view = Table.View(base, [
			OnSort = (criteria as list) =>
				if criteria{0}[Name] = "id" and criteria{0}[Order] = Order.Ascending
				then Table.Sort(base, {{"id", Order.Descending}})
				else error "unexpected OnSort criteria"
		])
	in
		Table.First(Table.Sort(view, {{"id", Order.Ascending}}))[id]`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "3" {
		t.Fatalf("OnSort normalized criteria result=%v, want 3", value)
	}
}

func TestMSourceTableViewOnSortFailurePreservesDefaultComparer(t *testing.T) {
	source := `let
		base = Table.FromRecords({[key = "b"], [key = "A"]}),
		view = Table.View(base, [OnSort = (criteria as list) => error "folding unavailable"]),
		sorted = Table.Sort(view, {{"key", Order.Ascending}},
			(left as text, right as text) =>
				if left < right then -1 else if left > right then 1 else 0)
	in
		Table.First(Table.SelectColumns(sorted, {"key"}))[key]`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if got, ok := value.Text(); !ok || got != "A" {
		t.Fatalf("OnSort fallback with default comparer=%v, want A", value)
	}
}

func TestMSourceTableViewOnSortRejectsIncompatibleSchemaAndFallsBack(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 2], [id = 1]}, type table [id = number]),
		wrong = Table.FromRecords({[id = "wrong schema"]}, type table [id = text]),
		view = Table.View(base, [OnSort = (criteria as list) => wrong])
	in
		Table.First(Table.Sort(view, {{"id", Order.Ascending}}))[id]`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "1" {
		t.Fatalf("OnSort incompatible-schema fallback result=%v, want 1", value)
	}
}

func TestMSourceTableViewOnSortFailureFallsBackToLocalOperation(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 3], [id = 1], [id = 2]}),
		view = Table.View(base, [OnSort = (criteria as list) => error "folding unavailable"])
	in
		Table.First(Table.Sort(view, {{"id", Order.Ascending}}))[id]`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "1" {
		t.Fatalf("OnSort fallback result=%v, want 1", value)
	}
}

func TestMSourceTableViewOnSelectColumnsInterceptsProjection(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1, name = "a"], [id = 2, name = "b"]}),
		view = Table.View(base, [OnSelectColumns = (columns as list) => Table.SelectColumns(base, {"id"})])
	in
		Table.ColumnCount(Table.SelectColumns(view, {"id"}))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "1" {
		t.Fatalf("OnSelectColumns result=%v, want 1", value)
	}
}

func TestMSourceTableViewOnSelectColumnsFailureFallsBack(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1, name = "a"]}),
		view = Table.View(base, [OnSelectColumns = (columns as list) => error "folding unavailable"])
	in
		Table.ColumnCount(Table.SelectColumns(view, {"id"}))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "1" {
		t.Fatalf("OnSelectColumns fallback result=%v, want 1", value)
	}
}

func TestMSourceTableViewOnSelectColumnsRejectsIncompatibleSchemaAndFallsBack(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1, name = "a"]}),
		wrong = Table.FromRecords({[other = 9]}),
		view = Table.View(base, [OnSelectColumns = (columns as list) => wrong])
	in
		Table.First(Table.SelectColumns(view, {"id"}))[id]`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "1" {
		t.Fatalf("OnSelectColumns incompatible-schema fallback result=%v, want 1", value)
	}
}

func TestMSourceTableViewOnDistinctInterceptsDistinct(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1, name = "a"], [id = 1, name = "b"], [id = 2, name = "c"]}),
		view = Table.View(base, [OnDistinct = (columns as list) => Table.FirstN(base, 1)])
	in
		Table.RowCount(Table.Distinct(view, {"id"}))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "1" {
		t.Fatalf("OnDistinct result=%v, want 1", value)
	}
}

func TestMSourceTableViewOnDistinctRejectsIncompatibleSchemaAndFallsBack(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1, name = "a"], [id = 1, name = "b"], [id = 2, name = "c"]}),
		wrong = Table.FromRecords({[other = 9]}),
		view = Table.View(base, [OnDistinct = (columns as list) => wrong])
	in
		Table.RowCount(Table.Distinct(view, {"id"}))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "2" {
		t.Fatalf("OnDistinct incompatible-schema fallback result=%v, want 2", value)
	}
}

func TestMSourceTableViewOnDistinctFailureFallsBack(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1, name = "a"], [id = 1, name = "b"], [id = 2, name = "c"]}),
		view = Table.View(base, [OnDistinct = (columns as list) => error "folding unavailable"])
	in
		Table.RowCount(Table.Distinct(view, {"id"}))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "2" {
		t.Fatalf("OnDistinct fallback result=%v, want 2", value)
	}
}

func TestMSourceTableViewOnGroupInterceptsGrouping(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1], [id = 1], [id = 2]}),
		view = Table.View(base, [OnGroup = (keys as list, aggregates as list) => Table.FirstN(Table.SelectColumns(base, {"id"}), 1)])
	in
		Table.RowCount(Table.Group(view, {"id"}, {}))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "1" {
		t.Fatalf("OnGroup result=%v, want 1", value)
	}
}

func TestMSourceTableViewOnGroupRejectsIncompatibleSchemaAndFallsBack(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1], [id = 1], [id = 2]}),
		wrong = Table.FromRecords({[other = 9]}),
		view = Table.View(base, [OnGroup = (keys as list, aggregates as list) => wrong])
	in
		Table.RowCount(Table.Group(view, {"id"}, {}))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "2" {
		t.Fatalf("OnGroup incompatible-schema fallback result=%v, want 2", value)
	}
}

func TestMSourceTableViewOnGroupFailureFallsBack(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1], [id = 1], [id = 2]}),
		view = Table.View(base, [OnGroup = (keys as list, aggregates as list) => error "folding unavailable"])
	in
		Table.RowCount(Table.Group(view, {"id"}, {}))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "2" {
		t.Fatalf("OnGroup fallback result=%v, want 2", value)
	}
}

func TestMSourceTableViewOnJoinInterceptsLeftView(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1, leftValue = "a"], [id = 2, leftValue = "b"]}),
		right = Table.FromRecords({[key = 1, rightValue = "x"], [key = 2, rightValue = "y"]}),
		view = Table.View(base, [OnJoin = (joinSide as number, leftTable as table, rightTable as table, joinKeys as list, joinKind as number) => if joinSide = 0 then Table.FirstN(Table.Join(base, "id", right, "key"), 1) else error "wrong join side"])
	in
		Table.RowCount(Table.Join(view, "id", right, "key"))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "1" {
		t.Fatalf("OnJoin result=%v, want 1", value)
	}
}

func TestMSourceTableViewOnJoinFailureFallsBack(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1, leftValue = "a"], [id = 2, leftValue = "b"]}),
		right = Table.FromRecords({[key = 1, rightValue = "x"], [key = 2, rightValue = "y"]}),
		view = Table.View(base, [OnJoin = (joinSide as number, leftTable as table, rightTable as table, joinKeys as list, joinKind as number) => error "folding unavailable"])
	in
		Table.RowCount(Table.Join(view, "id", right, "key"))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "2" {
		t.Fatalf("OnJoin fallback result=%v, want 2", value)
	}
}

func TestMSourceTableViewOnJoinInterceptsRightView(t *testing.T) {
	source := `let
		left = Table.FromRecords({[id = 1, leftValue = "a"], [id = 2, leftValue = "b"]}),
		base = Table.FromRecords({[key = 1, rightValue = "x"], [key = 2, rightValue = "y"]}),
		view = Table.View(base, [OnJoin = (joinSide as number, leftTable as table, rightTable as table, joinKeys as list, joinKind as number) => if joinSide = 1 then Table.FirstN(Table.Join(left, "id", base, "key"), 1) else error "wrong join side"])
	in
		Table.RowCount(Table.Join(left, "id", view, "key"))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "1" {
		t.Fatalf("right-side OnJoin result=%v, want 1", value)
	}
}

func TestMSourceTableViewOnJoinReceivesDocumentedArguments(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1, leftValue = "a"], [id = 2, leftValue = "b"]}),
		right = Table.FromRecords({[key = 1, rightValue = "x"], [key = 2, rightValue = "y"]}),
		view = Table.View(base, [OnJoin = (joinSide as number, leftTable as table, rightTable as table, joinKeys as list, joinKind as number) =>
			if joinSide = 0
				and Table.RowCount(leftTable) = 2
				and Table.RowCount(rightTable) = 2
				and List.Contains(joinKeys, "id")
				and joinKind = 0
			then Table.FirstN(Table.Join(base, "id", right, "key"), 1)
			else error "unexpected OnJoin arguments"])
	in
		Table.RowCount(Table.Join(view, "id", right, "key"))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "1" {
		t.Fatalf("OnJoin argument contract result=%v, want 1", value)
	}
}

func TestMSourceTableViewOnJoinRightSideReceivesSideSpecificKeysAndKind(t *testing.T) {
	source := `let
		left = Table.FromRecords({[id = 1, leftValue = "a"], [id = 2, leftValue = "b"]}),
		base = Table.FromRecords({[key = 1, rightValue = "x"], [key = 2, rightValue = "y"]}),
		view = Table.View(base, [OnJoin = (joinSide as number, leftTable as table, rightTable as table, joinKeys as list, joinKind as number) =>
			if joinSide = 1
				and Table.RowCount(leftTable) = 2
				and Table.RowCount(rightTable) = 2
				and List.Contains(joinKeys, "key")
				and joinKind = 1
			then Table.FirstN(Table.Join(left, "id", base, "key", JoinKind.LeftOuter), 1)
			else error "unexpected right-side OnJoin arguments"])
	in
		Table.RowCount(Table.Join(left, "id", view, "key", JoinKind.LeftOuter))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "1" {
		t.Fatalf("right-side OnJoin argument contract result=%v, want 1", value)
	}
}

func TestMSourceTableViewOnJoinTriesRightHandlerAfterLeftSchemaMismatch(t *testing.T) {
	source := `let
		leftBase = Table.FromRecords({[id = 1, leftValue = "a"], [id = 2, leftValue = "b"]}),
		rightBase = Table.FromRecords({[key = 1, rightValue = "x"], [key = 2, rightValue = "y"]}),
		wrong = Table.FromRecords({[unexpected = 99]}),
		leftView = Table.View(leftBase, [OnJoin = (joinSide as number, leftTable as table, rightTable as table, joinKeys as list, joinKind as number) => wrong]),
		rightView = Table.View(rightBase, [OnJoin = (joinSide as number, leftTable as table, rightTable as table, joinKeys as list, joinKind as number) =>
			if joinSide = 1
			then Table.Join(leftBase, "id", rightBase, "key")
			else error "unexpected join side"])
	in
		Table.RowCount(Table.Join(leftView, "id", rightView, "key"))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "2" {
		t.Fatalf("OnJoin right-handler retry result=%v, want 2", value)
	}
}


func TestMSourceTableViewOnJoinFallsBackToRightHandlerAfterLeftError(t *testing.T) {
	source := `let
		left = Table.FromRecords({[id = 1, leftValue = "left-a"]}),
		right = Table.FromRecords({[key = 1, rightValue = "right-a"]}),
		leftView = Table.View(left, [OnJoin = (joinSide as number, leftTable as table, rightTable as table, joinKeys as list, joinKind as number) =>
			error "left-side folding unavailable"]),
		rightView = Table.View(right, [OnJoin = (joinSide as number, leftTable as table, rightTable as table, joinKeys as list, joinKind as number) =>
			if joinSide = 1 and List.Count(joinKeys) = 1 and joinKeys{0} = "key" and joinKind = 0
			then Table.Join(left, "id", right, "key")
			else error "unexpected right-side OnJoin arguments"])
	in
		Table.RowCount(Table.Join(leftView, "id", rightView, "key"))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "1" {
		t.Fatalf("right-handler fallback after left OnJoin error=%v, want 1", value)
	}
}


func TestMSourceTableViewOnJoinFallsBackLocallyWhenBothHandlersFail(t *testing.T) {
	source := `let
		left = Table.FromRecords({[id = 1, leftValue = "left-a"], [id = 2, leftValue = "left-b"]}),
		right = Table.FromRecords({[key = 1, rightValue = "right-a"], [key = 3, rightValue = "right-c"]}),
		leftView = Table.View(left, [OnJoin = (joinSide as number, leftTable as table, rightTable as table, joinKeys as list, joinKind as number) =>
			error "left-side folding unavailable"]),
		rightView = Table.View(right, [OnJoin = (joinSide as number, leftTable as table, rightTable as table, joinKeys as list, joinKind as number) =>
			if joinSide = 1 and List.Count(joinKeys) = 1 and joinKeys{0} = "key" and joinKind = 0
			then error "right-side folding unavailable"
			else error "unexpected right-side OnJoin arguments"])
	in
		Table.RowCount(Table.Join(leftView, "id", rightView, "key"))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "1" {
		t.Fatalf("local Join fallback after both OnJoin handlers fail=%v, want 1", value)
	}
}

func TestMSourceTableViewOnJoinRightSideRejectsIncompatibleSchemaAndFallsBack(t *testing.T) {
	source := `let
		left = Table.FromRecords({[id = 1, leftValue = "a"], [id = 2, leftValue = "b"]}),
		base = Table.FromRecords({[key = 1, rightValue = "x"], [key = 2, rightValue = "y"]}),
		wrong = Table.FromRecords({[unexpected = 99]}),
		view = Table.View(base, [OnJoin = (joinSide as number, leftTable as table, rightTable as table, joinKeys as list, joinKind as number) => if joinSide = 1 then wrong else error "wrong join side"])
	in
		Table.RowCount(Table.Join(left, "id", view, "key", JoinKind.LeftOuter))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "2" {
		t.Fatalf("right-side OnJoin incompatible-schema fallback result=%v, want 2", value)
	}
}

func TestMSourceTableViewOnJoinRejectsIncompatibleSchemaAndFallsBack(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1, leftValue = "a"], [id = 2, leftValue = "b"]}),
		right = Table.FromRecords({[key = 1, rightValue = "x"], [key = 2, rightValue = "y"]}),
		wrong = Table.FromRecords({[unexpected = 99]}),
		view = Table.View(base, [OnJoin = (joinSide as number, leftTable as table, rightTable as table, joinKeys as list, joinKind as number) => wrong])
	in
		Table.RowCount(Table.Join(view, "id", right, "key", JoinKind.LeftOuter))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "2" {
		t.Fatalf("OnJoin incompatible-schema fallback result=%v, want 2", value)
	}
}


func TestMSourceTableViewOnGroupReceivesNormalizedKeysAndAggregations(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1], [id = 1], [id = 2]}),
		view = Table.View(base, [OnGroup = (keys as list, aggregates as list) =>
			if List.Contains(keys, "id") and List.Count(aggregates) = 0
			then Table.FirstN(Table.SelectColumns(base, {"id"}), 1)
			else error "unexpected OnGroup arguments"])
	in
		Table.RowCount(Table.Group(view, {"id"}, {}))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "1" {
		t.Fatalf("OnGroup normalized argument result=%v, want 1", value)
	}
}


func TestMSourceTableViewOnSelectColumnsReceivesRequestedColumns(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1, name = "a"], [id = 2, name = "b"]}),
		view = Table.View(base, [OnSelectColumns = (columns as list) =>
			if List.Count(columns) = 1 and List.Contains(columns, "id")
			then Table.SelectColumns(base, {"id"})
			else error "unexpected OnSelectColumns arguments"])
	in
		Table.ColumnCount(Table.SelectColumns(view, {"id"}))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "1" {
		t.Fatalf("OnSelectColumns normalized argument result=%v, want 1", value)
	}
}


func TestMSourceTableViewOnSelectRowsReceivesPredicateFunction(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1], [id = 2], [id = 3]}),
		view = Table.View(base, [OnSelectRows = (predicate as function) =>
			if predicate([id = 1]) and not predicate([id = 2])
			then Table.SelectRows(base, each [id] = 1)
			else error "unexpected OnSelectRows predicate"])
	in
		Table.RowCount(Table.SelectRows(view, each [id] = 2))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "1" {
		t.Fatalf("OnSelectRows predicate argument result=%v, want 1", value)
	}
}


func TestMSourceTableViewOnDistinctReceivesNormalizedColumns(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1, name = "a"], [id = 1, name = "b"], [id = 2, name = "c"]}),
		view = Table.View(base, [OnDistinct = (columns as list) =>
			if List.Count(columns) = 1 and List.Contains(columns, "id")
			then Table.FirstN(base, 1)
			else error "unexpected OnDistinct columns"])
	in
		Table.RowCount(Table.Distinct(view, {"id"}))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "1" {
		t.Fatalf("OnDistinct normalized columns result=%v, want 1", value)
	}
}


func TestMSourceTableViewOnGroupPreservesEmptyKeyList(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1], [id = 2], [id = 3]}),
		view = Table.View(base, [OnGroup = (keys as list, aggregates as list) =>
			if List.Count(keys) = 0
				and List.Count(aggregates) = 1
				and aggregates{0}{0} = "total"
			then Table.Group(base, {}, {{"total", each List.Sum([id]), type number}})
			else error "unexpected OnGroup empty-key arguments"])
	in
		Table.First(Table.Group(view, {}, {{"total", each List.Sum([id]), type number}}))[total]`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "6" {
		t.Fatalf("OnGroup empty-key result=%v, want 6", value)
	}
}


func TestMSourceTableViewOnGroupReceivesAggregationDescriptors(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1, amount = 10], [id = 1, amount = 20], [id = 2, amount = 5]}),
		view = Table.View(base, [OnGroup = (keys as list, aggregates as list) =>
			if List.Contains(keys, "id")
				and List.Count(aggregates) = 1
				and aggregates{0}{0} = "total"
			then Table.FirstN(Table.Group(base, {"id"}, {{"total", each List.Sum([amount]), type number}}), 1)
			else error "unexpected OnGroup aggregation descriptors"])
	in
		Table.RowCount(Table.Group(view, {"id"}, {{"total", each List.Sum([amount]), type number}}))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "1" {
		t.Fatalf("OnGroup aggregation descriptor result=%v, want 1", value)
	}
}


func TestMSourceTableViewOnGroupPreservesMultipleKeyOrder(t *testing.T) {
	source := `let
		base = Table.FromRecords({
			[id = 1, region = "north", amount = 10],
			[id = 1, region = "south", amount = 20],
			[id = 2, region = "north", amount = 5]
		}),
		view = Table.View(base, [OnGroup = (keys as list, aggregates as list) =>
			if List.Count(keys) = 2
				and keys{0} = "id"
				and keys{1} = "region"
				and List.Count(aggregates) = 1
				and aggregates{0}{0} = "total"
			then Table.Group(base, {"id", "region"}, {{"total", each List.Sum([amount]), type number}})
			else error "unexpected OnGroup key order"])
	in
		Table.RowCount(Table.Group(view, {"id", "region"}, {{"total", each List.Sum([amount]), type number}}))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "3" {
		t.Fatalf("OnGroup multi-key order result=%v, want 3", value)
	}
}


func TestMSourceTableViewOnDistinctPreservesMultipleColumnOrder(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1, name = "a"], [id = 1, name = "b"], [id = 2, name = "a"]}),
		view = Table.View(base, [OnDistinct = (columns as list) =>
			if List.Count(columns) = 2
				and columns{0} = "name"
				and columns{1} = "id"
			then Table.FirstN(base, 1)
			else error "unexpected OnDistinct column order"])
	in
		Table.RowCount(Table.Distinct(view, {"name", "id"}))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "1" {
		t.Fatalf("OnDistinct multi-column order result=%v, want 1", value)
	}
}


func TestMSourceTableViewOnSortPreservesMultipleCriteriaOrder(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 2, name = "b"], [id = 1, name = "a"], [id = 3, name = "c"]}),
		view = Table.View(base, [OnSort = (criteria as list) =>
			if List.Count(criteria) = 2
				and criteria{0}[Name] = "id"
				and criteria{0}[Order] = Order.Ascending
				and criteria{1}[Name] = "name"
				and criteria{1}[Order] = Order.Descending
			then Table.FirstN(base, 1)
			else error "unexpected OnSort criteria order"])
	in
		Table.First(Table.Sort(view, {{"id", Order.Ascending}, {"name", Order.Descending}}))[id]`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "2" {
		t.Fatalf("OnSort multi-criteria order result=%v, want 2", value)
	}
}


func TestMSourceTableViewOnSelectColumnsPreservesMultipleColumnOrder(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1, name = "a"], [id = 2, name = "b"]}),
		view = Table.View(base, [OnSelectColumns = (columns as list) =>
			if List.Count(columns) = 2
				and columns{0} = "name"
				and columns{1} = "id"
			then Table.SelectColumns(base, {"name", "id"})
			else error "unexpected OnSelectColumns column order"])
	in
		Table.ColumnCount(Table.SelectColumns(view, {"name", "id"}))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "2" {
		t.Fatalf("OnSelectColumns multi-column order result=%v, want 2", value)
	}
}


func TestMSourceTableViewOnJoinPreservesMultipleKeyOrder(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1, region = "north", value = "a"], [id = 2, region = "south", value = "b"]}),
		right = Table.FromRecords({[key = 1, zone = "north", label = "x"], [key = 2, zone = "south", label = "y"]}),
		view = Table.View(base, [OnJoin = (joinSide as number, leftTable as table, rightTable as table, joinKeys as list, joinKind as number) =>
			if joinSide = 0
				and List.Count(joinKeys) = 2
				and joinKeys{0} = "id"
				and joinKeys{1} = "region"
				and joinKind = 0
			then Table.FirstN(Table.Join(base, {"id", "region"}, right, {"key", "zone"}), 1)
			else error "unexpected OnJoin key order"])
	in
		Table.RowCount(Table.Join(view, {"id", "region"}, right, {"key", "zone"}))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "1" {
		t.Fatalf("OnJoin multi-key order result=%v, want 1", value)
	}
}

func TestMSourceTableViewOnJoinRightSidePreservesMultipleKeyOrder(t *testing.T) {
	source := `let
		left = Table.FromRecords({[id = 1, region = "north", value = "a"], [id = 2, region = "south", value = "b"]}),
		base = Table.FromRecords({[key = 1, zone = "north", label = "x"], [key = 2, zone = "south", label = "y"]}),
		view = Table.View(base, [OnJoin = (joinSide as number, leftTable as table, rightTable as table, joinKeys as list, joinKind as number) =>
			if joinSide = 1
				and List.Count(joinKeys) = 2
				and joinKeys{0} = "key"
				and joinKeys{1} = "zone"
				and joinKind = 1
			then Table.FirstN(Table.Join(left, {"id", "region"}, base, {"key", "zone"}, JoinKind.LeftOuter), 1)
			else error "unexpected right-side OnJoin key order"])
	in
		Table.RowCount(Table.Join(left, {"id", "region"}, view, {"key", "zone"}, JoinKind.LeftOuter))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "1" {
		t.Fatalf("right-side OnJoin multi-key order result=%v, want 1", value)
	}
}
func TestMSourceTableViewOnJoinRightSidePreservesThreeKeyOrder(t *testing.T) {
	source := `let
		left = Table.FromRecords({[id = 1, region = "north", segment = "retail", value = "a"], [id = 2, region = "south", segment = "online", value = "b"]}),
		base = Table.FromRecords({[key = 1, zone = "north", channel = "retail", label = "x"], [key = 2, zone = "south", channel = "online", label = "y"]}),
		view = Table.View(base, [OnJoin = (joinSide as number, leftTable as table, rightTable as table, joinKeys as list, joinKind as number) =>
			if joinSide = 1
				and List.Count(joinKeys) = 3
				and joinKeys{0} = "key"
				and joinKeys{1} = "zone"
				and joinKeys{2} = "channel"
				and joinKind = 1
			then Table.FirstN(Table.Join(left, {"id", "region", "segment"}, base, {"key", "zone", "channel"}, JoinKind.LeftOuter), 1)
			else error "unexpected right-side OnJoin three-key order"])
	in
		Table.RowCount(Table.Join(left, {"id", "region", "segment"}, view, {"key", "zone", "channel"}, JoinKind.LeftOuter))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "1" {
		t.Fatalf("right-side OnJoin three-key order result=%v, want 1", value)
	}
}
func TestMSourceTableViewOnJoinPrefersLeftHandler(t *testing.T) {
	source := `let
		left = Table.FromRecords({[id = 1, value = "left-a"], [id = 2, value = "left-b"]}),
		right = Table.FromRecords({[key = 1, label = "right-a"], [key = 2, label = "right-b"]}),
		leftView = Table.View(left, [OnJoin = (joinSide as number, leftTable as table, rightTable as table, joinKeys as list, joinKind as number) =>
			if joinSide = 0 and List.Count(joinKeys) = 1 and joinKeys{0} = "id" and joinKind = 0
			then Table.FirstN(Table.Join(left, {"id"}, right, {"key"}), 1)
			else error "unexpected left-side OnJoin arguments"]),
		rightView = Table.View(right, [OnJoin = (joinSide as number, leftTable as table, rightTable as table, joinKeys as list, joinKind as number) =>
			error "right-side OnJoin must not run after left handler succeeds"])
	in
		Table.RowCount(Table.Join(leftView, {"id"}, rightView, {"key"}))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "1" {
		t.Fatalf("left-handler precedence result=%v, want 1", value)
	}
}
func TestMSourceTableViewOnJoinFallsBackToRightHandlerForLeftSchemaMismatch(t *testing.T) {
	source := `let
		left = Table.FromRecords({[id = 1, value = "left-a"]}),
		right = Table.FromRecords({[key = 1, label = "right-a"]}),
		leftView = Table.View(left, [OnJoin = (joinSide as number, leftTable as table, rightTable as table, joinKeys as list, joinKind as number) =>
			Table.FromRecords({[unexpected = 1]})]),
		rightView = Table.View(right, [OnJoin = (joinSide as number, leftTable as table, rightTable as table, joinKeys as list, joinKind as number) =>
			if joinSide = 1 and List.Count(joinKeys) = 1 and joinKeys{0} = "key" and joinKind = 0
			then Table.Join(left, {"id"}, right, {"key"})
			else error "unexpected right-side OnJoin arguments"])
	in
		Table.RowCount(Table.Join(leftView, {"id"}, rightView, {"key"}))`
	value := evaluateMSourceWithStandardLibrary(t, source)
	if value.String() != "1" {
		t.Fatalf("right-handler fallback after left schema mismatch=%v, want 1", value)
	}
}
