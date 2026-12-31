package semantic

import "testing"

func TestMergeCanonicalGenericBoundSources(t *testing.T) {
	tests := []struct {
		name, first, second, want string
	}{
		{name: "overlap", first: "argument.a; argument.c; result.value", second: "argument.b; argument.c; result.value", want: "argument.a; argument.b; argument.c; result.value"},
		{name: "disjoint", first: "argument.a; argument.c", second: "argument.b; result.value", want: "argument.a; argument.b; argument.c; result.value"},
		{name: "single into list", first: "argument.b", second: "argument.a; argument.c", want: "argument.a; argument.b; argument.c"},
		{name: "empty and list", first: "", second: "argument.a; result.value", want: "argument.a; result.value"},
		{name: "unspecified and list", first: "unspecified", second: "argument.a; result.value", want: "argument.a; result.value"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, ok := mergeCanonicalGenericBoundSources(test.first, test.second)
			if !ok {
				t.Fatal("merge rejected canonical input")
			}
			if got != test.want {
				t.Fatalf("merge = %q, want %q", got, test.want)
			}
			if gotPublic := combineGenericBoundSources(test.first, test.second); gotPublic != test.want {
				t.Fatalf("combine = %q, want %q", gotPublic, test.want)
			}
		})
	}
}

func TestMergeCanonicalGenericBoundSourcesRejectsNonCanonicalInput(t *testing.T) {
	for _, source := range []string{
		"argument.b; argument.a",
		"argument.a; argument.a",
		"argument.a;  result.value",
		"argument.a; ",
		"argument.a;result.value",
		" argument.a",
		"argument.a; unspecified",
	} {
		t.Run(source, func(t *testing.T) {
			if _, ok := mergeCanonicalGenericBoundSources(source, "result.value"); ok {
				t.Fatalf("accepted non-canonical source %q", source)
			}
		})
	}
}

func TestCombineGenericBoundSourcesCanonicalMergeMatchesExpectedSet(t *testing.T) {
	cases := []struct{ first, second, want string }{
		{"a; c; e", "b; c; d", "a; b; c; d; e"},
		{"a; b", "a; b", "a; b"},
		{"a; c", "b; d", "a; b; c; d"},
	}
	for _, test := range cases {
		if got := combineGenericBoundSources(test.first, test.second); got != test.want {
			t.Errorf("combine(%q, %q) = %q, want %q", test.first, test.second, got, test.want)
		}
	}
}
