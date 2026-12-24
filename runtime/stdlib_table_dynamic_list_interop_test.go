package runtime

import "testing"

// These cases exercise the constructors with lazy List.Transform results,
// not just literal lists. The table constructors are eager boundaries and
// must preserve source order while consuming each generated sequence.
func TestTableFromRowsConsumesNestedDynamicLists(t *testing.T) {
	tests := []struct {
		name string
		source string
		want string
	}{
		{
			name: "dynamic outer rows",
			source: `Table.ToRows(Table.FromRows(List.Transform({1, 2}, (x) => {x, x + 10})))`,
			want: `{{1, 11}, {2, 12}}`,
		},
		{
			name: "dynamic inner row values",
			source: `Table.ToRows(Table.FromRows({List.Transform({1, 2}, (x) => x), List.Transform({3, 4}, (x) => x)}))`,
			want: `{{1, 2}, {3, 4}}`,
		},
		{
			name: "rows round trip through columns",
			source: `Table.ToRows(Table.FromColumns(Table.ToColumns(Table.FromRows(List.Transform({1, 2}, (x) => {x, x + 10})))))`,
			want: `{{1, 11}, {2, 12}}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := evalToString(t, test.source); got != test.want {
				t.Fatalf("%s = %s, want %s", test.source, got, test.want)
			}
		})
	}
}

func TestTableFromColumnsConsumesNestedDynamicLists(t *testing.T) {
	tests := []struct {
		name string
		source string
		want string
	}{
		{
			name: "dynamic outer column list",
			source: `Table.ToRows(Table.FromColumns(List.Transform({1, 2}, (x) => {x, x + 10})))`,
			want: `{{1, 2}, {11, 12}}`,
		},
		{
			name: "dynamic inner column lists",
			source: `Table.ToRows(Table.FromColumns({List.Transform({1, 2}, (x) => x), List.Transform({3, 4}, (x) => x)}))`,
			want: `{{1, 3}, {2, 4}}`,
		},
		{
			name: "dynamic columns round trip through rows",
			source: `Table.ToColumns(Table.FromRows(Table.ToRows(Table.FromColumns(List.Transform({1, 2}, (x) => {x, x + 10})))))`,
			// ToColumns returns column-major data. The two rows are
			// {1, 2} and {11, 12}, so the columns are {1, 11} and {2, 12}.
			want: `{{1, 11}, {2, 12}}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := evalToString(t, test.source); got != test.want {
				t.Fatalf("%s = %s, want %s", test.source, got, test.want)
			}
		})
	}
}
