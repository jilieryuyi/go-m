package semantic

import (
	"sort"
	"strings"
	"testing"
)

// referenceCombineGenericBoundSources mirrors the normalization semantics
// without using any optimized fast path. Keep this deliberately simple so
// fuzzing can compare the production implementation against an independent
// reference algorithm.
func referenceCombineGenericBoundSources(first, second string) string {
	paths := make(map[string]struct{})
	for _, source := range []string{first, second} {
		for _, path := range strings.Split(source, ";") {
			path = strings.TrimSpace(path)
			if path == "" || path == "unspecified" {
				continue
			}
			paths[path] = struct{}{}
		}
	}
	if len(paths) == 0 {
		return "unspecified"
	}
	ordered := make([]string, 0, len(paths))
	for path := range paths {
		ordered = append(ordered, path)
	}
	sort.Strings(ordered)
	return strings.Join(ordered, "; ")
}

func FuzzCombineGenericBoundSourcesMatchesReference(f *testing.F) {
	seeds := [][2]string{
		{"", ""},
		{"unspecified", "argument.value"},
		{"argument.a", "result.value"},
		{"argument.a; argument.c", "argument.b; argument.c"},
		{"argument.b; argument.a", "argument.a"},
		{"argument.a;  result.value", "argument.a"},
		{"argument.a;;result.value", "unspecified"},
		{"a; b; c", "b; c; d"},
		{"a; a; b", "b; c"},
	}
	for _, seed := range seeds {
		f.Add(seed[0], seed[1])
	}
	f.Fuzz(func(t *testing.T, first, second string) {
		got := combineGenericBoundSources(first, second)
		want := referenceCombineGenericBoundSources(first, second)
		if got != want {
			t.Fatalf("combine(%q, %q) = %q, reference = %q", first, second, got, want)
		}
	})
}
