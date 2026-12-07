package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestMSourceNestedJoinExpandPreservesRelationalSemanticsForEveryJoinKind(t *testing.T) {
	tests := []struct {
		name string
		kind string
		want string
	}{
		{name: "inner", kind: "JoinKind.Inner", want: `{{1, 1}}`},
		{name: "left outer", kind: "JoinKind.LeftOuter", want: `{{1, 1}}`},
		{name: "right outer", kind: "JoinKind.RightOuter", want: `{{1, 1}, {null, 3}}`},
		{name: "full outer", kind: "JoinKind.FullOuter", want: `{{1, 1}, {null, 3}}`},
		{name: "left anti", kind: "JoinKind.LeftAnti", want: `{}`},
		{name: "right anti", kind: "JoinKind.RightAnti", want: `{{null, 3}}`},
		{name: "left semi", kind: "JoinKind.LeftSemi", want: `{{1, 1}}`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			source := `let
				left = Table.FromRows({{1}, {2}}, {"id"}),
				right = Table.FromRows({{1}, {3}}, {"key"}),
				nested = Table.NestedJoin(left, {"id"}, right, {"key"}, "matches", ` + test.kind + `),
				expanded = Table.ExpandTableColumn(nested, "matches", {"key"}, {"rightKey"})
			in
				Table.ToRows(Table.SelectColumns(expanded, {"id", "rightKey"}))`
			value := evalWithStandardLibrary(t, source)
			if got := value.String(); got != test.want {
				t.Fatalf("NestedJoin/ExpandTableColumn %s result=%s, want %s", test.name, got, test.want)
			}
		})
	}
}

func TestMSourceNestedJoinExpandRetainsDuplicateMatchesAndOuterRowOrder(t *testing.T) {
	source := `let
		left = Table.FromRows({{2}, {1}}, {"id"}),
		right = Table.FromRows({{1, "first"}, {2, "only"}, {1, "second"}}, {"key", "label"}),
		nested = Table.NestedJoin(left, {"id"}, right, {"key"}, "matches", JoinKind.LeftOuter),
		expanded = Table.ExpandTableColumn(nested, "matches", {"label"}, {"label"})
	in
		Table.ToRows(expanded)`
	value := evalWithStandardLibrary(t, source)
	want := `{{2, "only"}, {1, "first"}, {1, "second"}}`
	if got := value.String(); got != want {
		t.Fatalf("NestedJoin/Expand duplicate/order result=%s, want %s", got, want)
	}
}


func TestMSourceNestedJoinLeftSemiPreservesNestedMatchesAndFiltersUnmatchedRows(t *testing.T) {
	source := `let
		left = Table.FromRows({{2, "unmatched"}, {1, "first"}, {1, "second"}}, {"id", "label"}),
		right = Table.FromRows({{1, "r1"}, {1, "r2"}, {3, "other"}}, {"key", "detail"}),
		joined = Table.NestedJoin(left, {"id"}, right, {"key"}, "matches", JoinKind.LeftSemi),
		counts = Table.AddColumn(joined, "matchCount", each Table.RowCount([matches]))
	in
		Table.ToRows(Table.SelectColumns(counts, {"label", "matchCount"}))`
	want := `{{"first", 2}, {"second", 2}}`
	if got := evalWithStandardLibrary(t, source).String(); got != want {
		t.Fatalf("NestedJoin LeftSemi result=%s, want %s", got, want)
	}
}

func TestMSourceNestedJoinRejectsRightSemiBecauseNestedShapeIsLeftAnchored(t *testing.T) {
	source := `Table.NestedJoin(
		Table.FromRows({{1}}, {"id"}),
		{"id"},
		Table.FromRows({{1}}, {"key"}),
		{"key"},
		"matches",
		JoinKind.RightSemi
	)`
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 { t.Fatalf("parse M source: %v", diagnostics) }
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil { t.Fatalf("install standard library: %v", err) }
	if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
		t.Fatal("expected NestedJoin RightSemi to be rejected")
	}
}
