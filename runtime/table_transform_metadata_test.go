package runtime

import "testing"

func TestTransformColumnsMetadataFollowsReturnedValues(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{
			name: "identity transform retains original metadata",
			source: `let
				source = Table.FromRows({
					{
						Value.ReplaceMetadata(1, [Origin = "id"]),
						Value.ReplaceMetadata("keep", [Origin = "sibling"])
					}
				}, {"Value", "Sibling"}),
				result = Table.TransformColumns(source, {{"Value", each _}})
			in
				let row = Table.ToRecords(result){0}
				in {Value.Metadata(row[Value]), Value.Metadata(row[Sibling])}`,
			want: `{[Origin = "id"], [Origin = "sibling"]}`,
		},
		{
			name: "callback replacement metadata wins and sibling metadata survives",
			source: `let
				source = Table.FromRows({
					{
						Value.ReplaceMetadata(1, [Origin = "source"]),
						Value.ReplaceMetadata("keep", [Origin = "sibling"])
					}
				}, {"Value", "Sibling"}),
				result = Table.TransformColumns(source, {
					{"Value", each Value.ReplaceMetadata(_ + 1, [Origin = "callback"])}
				})
			in
				let row = Table.ToRecords(result){0}
				in {Value.Metadata(row[Value]), Value.Metadata(row[Sibling]), row[Value]}`,
			want: `{[Origin = "callback"], [Origin = "sibling"], 2}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := evalToString(t, test.source)
			if got != test.want {
				t.Fatalf("result = %s, want %s", got, test.want)
			}
		})
	}
}

func TestAddColumnGeneratedValueMetadataSurvivesTableMaterialization(t *testing.T) {
	value := evalWithStandardLibrary(t, `let
		source = Table.FromRows({{1}}, {"ID"}),
		result = Table.AddColumn(source, "Generated", each Value.ReplaceMetadata([ID] + 1, [Origin = "generator"])),
		row = Table.ToRecords(result){0}
	in Value.Metadata(row[Generated])`)
	if got, want := materializedDiagnostic(t, value), `[Origin = "generator"]`; got != want {
		t.Fatalf("generated metadata = %s, want %s", got, want)
	}
}

func TestAddColumnMetadataIsStableAcrossIndependentTraversals(t *testing.T) {
	value := evalWithStandardLibrary(t, `let
		source = Table.FromRows({
			{Value.ReplaceMetadata(5, [Origin = "source"])}
		}, {"Value"}),
		result = Table.AddColumn(source, "Generated", each
			Value.ReplaceMetadata([Value] + 1, [Origin = "generated"])),
		first = Table.ToRecords(result),
		second = Table.ToRecords(result)
	in {
		Value.Metadata(first{0}[Value]),
		Value.Metadata(first{0}[Generated]),
		Value.Metadata(second{0}[Value]),
		Value.Metadata(second{0}[Generated])
	}`)

	want := `{[Origin = "source"], [Origin = "generated"], [Origin = "source"], [Origin = "generated"]}`
	if got := materializedDiagnostic(t, value); got != want {
		t.Fatalf("AddColumn metadata across traversals = %s, want %s", got, want)
	}
}

func TestTransformColumnsDefaultTransformationPreservesReturnedMetadata(t *testing.T) {
	value := evalWithStandardLibrary(t, `let
		source = Table.FromRows({
			{
				Value.ReplaceMetadata(1, [Origin = "first"]),
				Value.ReplaceMetadata(2, [Origin = "second"])
			}
		}, {"A", "B"}),
		result = Table.TransformColumns(source, {}, each
			Value.ReplaceMetadata(_ + 10, [Origin = "default"]))
	in {
		Value.Metadata(Table.ToRecords(result){0}[A]),
		Value.Metadata(Table.ToRecords(result){0}[B]),
		Table.ToRows(result)
	}`)
	want := `{[Origin = "default"], [Origin = "default"], {{11, 12}}}`
	if got := materializedDiagnostic(t, value); got != want {
		t.Fatalf("default transformation metadata = %s, want %s", got, want)
	}
}

func TestTransformColumnsUseNullCallbackMetadataIsDistinctFromSiblingMetadata(t *testing.T) {
	value := evalWithStandardLibrary(t, `let
		source = Table.FromRows({
			{Value.ReplaceMetadata(3, [Origin = "source"])}
		}, {"ID"}),
		result = Table.TransformColumns(source, {
			{"Generated", each Value.ReplaceMetadata(if _ = null then 1 else _ + 1, [Origin = "missing-field-callback"])}
		}, null, MissingField.UseNull),
		row = Table.ToRecords(result){0}
	in {
		Value.Metadata(row[ID]),
		Value.Metadata(row[Generated]),
		row[Generated]
	}`)
	want := `{[Origin = "source"], [Origin = "missing-field-callback"], 1}`
	if got := materializedDiagnostic(t, value); got != want {
		t.Fatalf("UseNull callback metadata = %s, want %s", got, want)
	}
}
