package runtime

import "testing"

func TestP7536StandardLibraryOptionalParameterMetadata(t *testing.T) {
	cases := []struct {
		module, name string
		optional     []bool
	}{
		{"Record", "FieldOrDefault", []bool{false, false, true}},
		{"Number", "FromText", []bool{false, true}},
		{"Number", "From", []bool{false, true}},
		{"Number", "ToText", []bool{false, true, true}},
		{"Text", "Combine", []bool{false, true}},
		{"Text", "Range", []bool{false, false, true}},
		{"Text", "PadStart", []bool{false, false, true}},
		{"Text", "PadEnd", []bool{false, false, true}},
		{"Text", "BeforeDelimiter", []bool{false, false, true}},
		{"Text", "AfterDelimiter", []bool{false, false, true}},
		{"Text", "BetweenDelimiters", []bool{false, false, false, true, true}},
		{"Text", "From", []bool{false, true}},
		{"Number", "Round", []bool{false, true, true}},
		{"Number", "RoundDown", []bool{false, true}},
		{"Number", "RoundUp", []bool{false, true}},
		{"Splitter", "SplitByDelimiter", []bool{false, true}},
		{"Splitter", "SplitTextByDelimiter", []bool{false, true}},
		{"Combiner", "CombineTextByDelimiter", []bool{false, true}},
		{"Table", "RemoveRows", []bool{false, false, true}},
		{"Table", "Buffer", []bool{false, true}},
		{"Table", "Pivot", []bool{false, false, false, false, true}},
		{"Table", "Contains", []bool{false, false, true}},
		{"Table", "ContainsAny", []bool{false, false, true}},
		{"Table", "ContainsAll", []bool{false, false, true}},
		{"Table", "RemoveMatchingRows", []bool{false, false, true}},
		{"Table", "ReplaceMatchingRows", []bool{false, false, true}},
		{"Table", "Transpose", []bool{false, true}},
		{"Table", "Combine", []bool{false, true}},
		{"Table", "PromoteHeaders", []bool{false, true}},
		{"Table", "FromRows", []bool{false, true}},
		{"Table", "FromColumns", []bool{false, true}},
		{"Table", "FromList", []bool{false, true, true, true, true}},
		{"Table", "SplitColumn", []bool{false, false, false, true, true, true}},
		{"Table", "ReorderColumns", []bool{false, false, true}},
		{"Table", "ToList", []bool{false, true}},
		{"Table", "AddColumn", []bool{false, false, false, true}},
		{"Table", "TransformColumns", []bool{false, false, true, true}},
		{"Table", "TransformColumnNames", []bool{false, false, true}},
		{"Table", "ExpandRecordColumn", []bool{false, false, false, true}},
		{"Table", "ExpandTableColumn", []bool{false, false, false, true}},
		{"Table", "Group", []bool{false, false, false, true, true}},
		{"Table", "NestedJoin", []bool{false, false, false, false, false, true, true}},
		{"Table", "Range", []bool{false, false, true}},
		{"Table", "TransformColumnTypes", []bool{false, false, true, true}},
		{"Table", "AddIndexColumn", []bool{false, false, true, true, true}},
		{"Table", "SelectColumns", []bool{false, false, true}},
		{"Table", "RemoveColumns", []bool{false, false, true}},
		{"Table", "RenameColumns", []bool{false, false, true}},
		{"Table", "Distinct", []bool{false, true}},
		{"List", "Contains", []bool{false, false, true}},
		{"List", "ContainsAll", []bool{false, false, true}},
		{"List", "ContainsAny", []bool{false, false, true}},
	}
	for _, test := range cases {
		t.Run(test.module+"."+test.name, func(t *testing.T) {
			fn := standardLibraryNativeForTest(t, test.module, test.name)
			signature := fn.FunctionType()
			if len(signature.Parameters) != len(test.optional) {
				t.Fatalf("parameter count = %d, want %d", len(signature.Parameters), len(test.optional))
			}
			for index, parameter := range signature.Parameters {
				if parameter.Optional != test.optional[index] {
					t.Errorf("parameter %q Optional = %v, want %v", parameter.Name, parameter.Optional, test.optional[index])
				}
			}
		})
	}
}

func TestP7534StandardLibraryOptionalArgumentsCanBeOmitted(t *testing.T) {
	cases := []struct{ source, want string }{
		{`Number.FromText("42")`, `42`},
		{`Number.From(42)`, `42`},
		{`Number.ToText(42)`, `"42"`},
		{`Text.Combine({"a", "b"})`, `"ab"`},
		{`Text.Range("abcd", 1)`, `"bcd"`},
		{`Text.PadStart("7", 3)`, `"  7"`},
		{`Text.PadEnd("7", 3)`, `"7  "`},
		{`Text.BeforeDelimiter("a-b-c", "-")`, `"a"`},
		{`Text.AfterDelimiter("a-b-c", "-")`, `"b-c"`},
		{`Text.BetweenDelimiters("[value]", "[", "]")`, `"value"`},
		{`Text.From(42)`, `"42"`},
	}
	for _, test := range cases {
		t.Run(test.source, func(t *testing.T) {
			if got := evalToString(t, test.source); got != test.want {
				t.Fatalf("%s = %s, want %s", test.source, got, test.want)
			}
		})
	}
}
