package runtime

import (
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
