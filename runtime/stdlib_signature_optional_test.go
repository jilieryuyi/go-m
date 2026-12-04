package runtime

import "testing"

func TestP7534StandardLibraryOptionalParameterMetadata(t *testing.T) {
	cases := []struct { module, name string; optional []bool }{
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
	}
	for _, test := range cases {
		t.Run(test.module+"."+test.name, func(t *testing.T) {
			fn := standardLibraryNativeForTest(t, test.module, test.name)
			signature := fn.FunctionType()
			if len(signature.Parameters) != len(test.optional) { t.Fatalf("parameter count = %d, want %d", len(signature.Parameters), len(test.optional)) }
			for index, parameter := range signature.Parameters {
				if parameter.Optional != test.optional[index] { t.Errorf("parameter %q Optional = %v, want %v", parameter.Name, parameter.Optional, test.optional[index]) }
			}
		})
	}
}

func TestP7534StandardLibraryOptionalArgumentsCanBeOmitted(t *testing.T) {
	cases := []struct { source, want string }{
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
			if got := evalWithStandardLibrary(t, test.source).String(); got != test.want { t.Fatalf("%s = %s, want %s", test.source, got, test.want) }
		})
	}
}
