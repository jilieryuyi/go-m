package runtime

import "testing"

// M equality treats null = null as true. Join must preserve that behavior
// for scalar hash-path keys, including duplicate null keys and their
// left-major/right-input ordering.
func TestMSourceJoinScalarNullKeysMatchAndPreserveMultiplicity(t *testing.T) {
	source := `let
		left = Table.FromRecords({
			[id = 1, key = null],
			[id = 2, key = 1],
			[id = 3, key = null]
		}),
		right = Table.FromRecords({
			[otherKey = null, label = "null-first"],
			[otherKey = 1, label = "one"],
			[otherKey = null, label = "null-second"]
		}),
		joined = Table.Join(left, {"key"}, right, {"otherKey"}, JoinKind.Inner)
	in
		Table.ToRows(Table.SelectColumns(joined, {"id", "label"}))`
	value := evalWithStandardLibrary(t, source)
	want := `{{1, "null-first"}, {1, "null-second"}, {2, "one"}, {3, "null-first"}, {3, "null-second"}}`
	if got := value.String(); got != want {
		t.Fatalf("scalar null-key Join = %s, want %s", got, want)
	}
}
