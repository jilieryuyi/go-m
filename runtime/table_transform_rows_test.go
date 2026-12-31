package runtime

import "testing"

func TestStandardLibraryTableTransformRowsReturnsLazyTransformedList(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.TransformRows(
		Table.FromRows({{1, "a"}, {2, "b"}}, {"ID", "Name"}),
		each [ID] + 10
	)`)
	if got, want := materializedDiagnostic(t, value), `{11, 12}`; got != want {
		t.Fatalf("Table.TransformRows = %s, want %s", got, want)
	}
}

func TestTableTransformRowsPreservesAndReplacesCellMetadataByValueSemantics(t *testing.T) {
	value := evalWithStandardLibrary(t, `let
		source = Table.FromRows({
			{Value.ReplaceMetadata(4, [Origin = "source"])}
		}, {"Value"}),
		result = Table.TransformRows(source, each {
			Value.Metadata(_[Value]),
			Value.Metadata(Value.ReplaceMetadata(_[Value] + 1, [Origin = "transformed"]))
		})
	in result{0}`)
	want := `{[Origin = "source"], [Origin = "transformed"]}`
	if got := materializedDiagnostic(t, value); got != want {
		t.Fatalf("TransformRows metadata = %s, want %s", got, want)
	}
}

func TestTableTransformRowsRepeatedReadsAreStable(t *testing.T) {
	value := evalWithStandardLibrary(t, `let
		source = Table.FromRows({{1}, {2}}, {"ID"}),
		result = Table.TransformRows(source, each [ID] * 3)
	in {result{0}, result{1}, result{0}, result{1}}`)
	if got, want := materializedDiagnostic(t, value), `{3, 6, 3, 6}`; got != want {
		t.Fatalf("TransformRows repeated reads = %s, want %s", got, want)
	}
}

func TestTableTransformRowsDetectsNestedCloseAttemptThroughFusedIterator(t *testing.T) {
	child := &p103704NilClosePendingIterator{pending: true}
	validator := &validatingTableIterator{inner: child}
	iterator := &filterThenProjectDistinctTableIterator{inner: validator}

	if tableIteratorCloseAlreadyAttempted(iterator) {
		t.Fatal("fresh nested iterator reports a Close attempt")
	}

	validator.skipChildCloseOnce = true
	if !tableIteratorCloseAlreadyAttempted(iterator) {
		t.Fatal("TransformRows did not observe the nested validator's deferred Close boundary")
	}

	clearTableIteratorCloseAttemptedFromNext(iterator)
	if tableIteratorCloseAlreadyAttempted(iterator) {
		t.Fatal("TransformRows still observes a Close attempt after the nested boundary was cleared")
	}
}
