package runtime

import (
	"testing"\n\t"errors"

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
	if plan.Operation != "Distinct" || len(plan.Children) != 1 ||
		plan.Children[0].Operation != "Project" ||
		len(plan.Children[0].Children) != 1 ||
		plan.Children[0].Children[0].Operation != "Filter" ||
		len(plan.Children[0].Children[0].Children) != 1 ||
		plan.Children[0].Children[0].Children[0].Operation != "TransformColumns" {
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
