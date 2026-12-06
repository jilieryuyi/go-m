package runtime

import "testing"

func TestStandardLibraryTableTransformationPipeline(t *testing.T) {
	source := `Table.ToRows(Table.TransformColumnNames(Table.ExpandListColumn(Table.FillUp(Table.FillDown(Table.FromRows({{null, {"a", "b"}}, {1, null}, {null, {"c"}}}, {"id", "items"}), "id"), "id"), "items"), each Text.Upper(_)))`
	got := evalWithStandardLibrary(t, source).String()
	want := `{{1, "a"}, {1, "b"}, {1, null}, {1, "c"}}`
	if got != want { t.Fatalf("pipeline = %s, want %s", got, want) }
}
