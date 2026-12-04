package runtime

import "testing"

func TestTableCombinePreservesPerInputCellMetadataAcrossHeterogeneousSchemas(t *testing.T) {
	value := evalWithStandardLibrary(t, `let
		left = Table.FromRows({
			{Value.ReplaceMetadata("left", [Source = "left"]), 1}
		}, {"Shared", "LeftOnly"}),
		right = Table.FromRows({
			{Value.ReplaceMetadata("right", [Source = "right"]), true}
		}, {"Shared", "RightOnly"}),
		combined = Table.Combine({left, right}),
		firstPass = Table.ToRecords(combined),
		secondPass = Table.ToRecords(combined)
	in {
		Value.Metadata(firstPass{0}[Shared]),
		Value.Metadata(firstPass{1}[Shared]),
		Value.Metadata(secondPass{0}[Shared]),
		Value.Metadata(secondPass{1}[Shared])
	}`)

	want := `{[Source = "left"], [Source = "right"], [Source = "left"], [Source = "right"]}`
	if got := value.String(); got != want {
		t.Fatalf("combined cell metadata = %s, want %s", got, want)
	}
}

func TestTableCombineDoesNotBorrowMetadataFromSameNamedColumns(t *testing.T) {
	value := evalWithStandardLibrary(t, `let
		left = Table.FromRows({
			{Value.ReplaceMetadata(10, [Owner = "left"])}
		}, {"Value"}),
		right = Table.FromRows({
			{Value.ReplaceMetadata(20, [Owner = "right"])}
		}, {"Value"}),
		combined = Table.Combine({left, right}),
		rows = Table.ToRecords(combined)
	in {
		Value.Metadata(rows{0}[Value]),
		Value.Metadata(rows{1}[Value]),
		rows{0}[Value],
		rows{1}[Value]
	}`)

	want := `{[Owner = "left"], [Owner = "right"], 10, 20}`
	if got := value.String(); got != want {
		t.Fatalf("same-name source metadata = %s, want %s", got, want)
	}
}
