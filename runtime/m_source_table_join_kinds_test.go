package runtime

import "testing"

func TestMSourceTableJoinSupportsEveryJoinKind(t *testing.T) {
	tests := []struct {
		name string
		kind string
		wantRows int
		wantColumns []string
	}{
		{name: "inner", kind: "JoinKind.Inner", wantRows: 1, wantColumns: []string{"leftKey", "rightKey"}},
		{name: "left outer", kind: "JoinKind.LeftOuter", wantRows: 2, wantColumns: []string{"leftKey", "rightKey"}},
		{name: "right outer", kind: "JoinKind.RightOuter", wantRows: 2, wantColumns: []string{"leftKey", "rightKey"}},
		{name: "full outer", kind: "JoinKind.FullOuter", wantRows: 3, wantColumns: []string{"leftKey", "rightKey"}},
		{name: "left anti", kind: "JoinKind.LeftAnti", wantRows: 1, wantColumns: []string{"leftKey"}},
		{name: "right anti", kind: "JoinKind.RightAnti", wantRows: 1, wantColumns: []string{"rightKey"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			source := `Table.Join(
				Table.FromRows({{1}, {2}}, {"leftKey"}),
				"leftKey",
				Table.FromRows({{2}, {3}}, {"rightKey"}),
				"rightKey",
				` + test.kind + `
			)`
			value := evalWithStandardLibrary(t, source)
			result, ok := value.Table()
			if !ok {
				t.Fatalf("Table.Join returned %v, want table", value.Kind())
			}
			if got := result.RowCount(); got != test.wantRows {
				t.Fatalf("row count=%d, want %d", got, test.wantRows)
			}
			gotColumns := result.ColumnNames()
			if len(gotColumns) != len(test.wantColumns) {
				t.Fatalf("columns=%v, want %v", gotColumns, test.wantColumns)
			}
			for i := range gotColumns {
				if gotColumns[i] != test.wantColumns[i] {
					t.Fatalf("columns=%v, want %v", gotColumns, test.wantColumns)
				}
			}
		})
	}
}
