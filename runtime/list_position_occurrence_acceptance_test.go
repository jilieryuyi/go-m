package runtime

import "testing"

// These cases pin the shared occurrence contract at the M source boundary.
// The direct scanner tests cover iterator lifecycle; these tests ensure both
// public List functions expose the same First/Last/All result shape.
func TestStandardLibraryListPositionOccurrenceContract(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{`List.PositionOf({1, 2, 1}, 1)`, `0`},
		{`List.PositionOf({1, 2, 1}, 1, Occurrence.Last)`, `2`},
		{`List.PositionOf({1, 2, 1}, 1, Occurrence.All)`, `{0, 2}`},
		{`List.PositionOfAny({1, 2, 3, 2}, {2, 3})`, `1`},
		{`List.PositionOfAny({1, 2, 3, 2}, {2, 3}, Occurrence.Last)`, `3`},
		{`List.PositionOfAny({1, 2, 3, 2}, {2, 3}, Occurrence.All)`, `{1, 2, 3}`},
		{`List.PositionOfAny({1, 2, 3}, {})`, `-1`},
		{`List.PositionOfAny({1, 2, 3}, {9}, Occurrence.All)`, `-1`},
		{`List.PositionOfAny({[k=1], [k=2], [k=1]}, {[k=1]}, Occurrence.All, each _[k])`, `{0, 2}`},
	}

	for _, test := range tests {
		t.Run(test.source, func(t *testing.T) {
			value := evalWithStandardLibrary(t, test.source)
			got := value.String()
			if value.Kind() == KindList {
				got = materializedListString(t, value)
			}
			if got != test.want {
				t.Fatalf("%s = %s, want %s", test.source, got, test.want)
			}
		})
	}
}
