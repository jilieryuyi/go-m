package runtime

import "testing"

func TestOptionalCellsSurviveLazyPipelineAndBuffer(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{
			name:   "lazy filter to rows",
			source: `Table.ToRows(Table.SelectRows(Table.FromColumns({{1, 2}, {10}}, {"id", "optional"}), each [id] > 0))`,
			want:   `{{1, 10}, {2, null}}`,
		},
		{
			name:   "buffered filter to rows",
			source: `Table.ToRows(Table.Buffer(Table.SelectRows(Table.FromColumns({{1, 2}, {10}}, {"id", "optional"}), each [id] > 0)))`,
			want:   `{{1, 10}, {2, null}}`,
		},
		{
			name:   "buffered table to columns",
			source: `Table.ToColumns(Table.Buffer(Table.FromColumns({{1, 2}, {10}}, {"id", "optional"})))`,
			want:   `{{1, 2}, {10, null}}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
				t.Fatalf("%s = %s, want %s", test.source, got, test.want)
			}
		})
	}
}

func TestOptionalColumnMetadataSurvivesBuffer(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.Buffer(Table.FromColumns({{1, 2}, {10}}, {"id", "optional"}))`)
	table, ok := value.Table()
	if !ok {
		t.Fatal("buffer result is not a table")
	}
	columns := table.Columns()
	if len(columns) != 2 {
		t.Fatalf("column count = %d, want 2", len(columns))
	}
	if !columns[1].Optional {
		t.Fatalf("optional column metadata was lost: %#v", columns[1])
	}
}
