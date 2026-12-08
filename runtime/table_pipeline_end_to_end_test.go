package runtime

import "testing"

// P10-876 validates the M-level execution path across filtering, a blocking
// reverse, a streaming removal window, and stable distinct-key selection.
func TestStandardLibraryTablePipelineFilterReverseRemoveDistinct(t *testing.T) {
	source := `Table.ToRecords(Table.Distinct(Table.RemoveRows(Table.ReverseRows(Table.SelectRows(Table.FromRecords({[id = 1, keep = true], [id = 2, keep = true], [id = 2, keep = true], [id = 3, keep = false], [id = 4, keep = true], [id = 4, keep = true]}), each [keep])), 1, 1), {"id"}))`
	want := `{[id = 4, keep = true], [id = 2, keep = true], [id = 1, keep = true]}`
	if got := evalWithStandardLibrary(t, source).String(); got != want {
		t.Fatalf("composed M table pipeline = %s, want %s", got, want)
	}
}

func TestStandardLibraryTablePipelineOperatorOrderIsObservable(t *testing.T) {
	input := `Table.FromRecords({[id = 1], [id = 2], [id = 3], [id = 4], [id = 5]})`
	first := `Table.ToRecords(Table.RemoveRows(Table.ReverseRows(` + input + `), 1, 2))`
	second := `Table.ToRecords(Table.ReverseRows(Table.RemoveRows(` + input + `, 1, 2)))`
	if got, want := evalWithStandardLibrary(t, first).String(), `{[id = 5], [id = 2], [id = 1]}`; got != want {
		t.Fatalf("ReverseRows -> RemoveRows = %s, want %s", got, want)
	}
	if got, want := evalWithStandardLibrary(t, second).String(), `{[id = 5], [id = 4], [id = 1]}`; got != want {
		t.Fatalf("RemoveRows -> ReverseRows = %s, want %s", got, want)
	}
}
