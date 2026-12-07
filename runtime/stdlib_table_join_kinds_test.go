package runtime

import "testing"

func TestStandardLibraryTableJoinSemiKinds(t *testing.T) {
	tests := []struct {
		name string
		kind string
		want string
	}{
		{
			name: "left semi",
			kind: "JoinKind.LeftSemi",
			want: `{[id = 2, label = "first"], [id = 2, label = "second"]}`,
		},
		{
			name: "right semi",
			kind: "JoinKind.RightSemi",
			want: `{[key = 2, detail = "matched-first"], [key = 2, detail = "matched-second"]}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			source := `let
				left = Table.FromRecords({[id = 2, label = "first"], [id = 1, label = "unmatched"], [id = 2, label = "second"]}),
				right = Table.FromRecords({[key = 2, detail = "matched-first"], [key = 3, detail = "unmatched"], [key = 2, detail = "matched-second"]})
			in
				Table.ToRecords(Table.Join(left, "id", right, "key", ` + test.kind + `))`
			if got := evalWithStandardLibrary(t, source).String(); got != test.want {
				t.Fatalf("Table.Join %s = %s; want %s", test.kind, got, test.want)
			}
		})
	}
}

func TestStandardLibraryJoinKindExportsSemiValues(t *testing.T) {
	library, err := NewStandardLibrary()
	if err != nil { t.Fatal(err) }
	module, found, err := library["JoinKind"].FieldWithContext("LeftSemi", NewEvaluationContext())
	if err != nil || !found { t.Fatalf("JoinKind.LeftSemi: found=%v err=%v", found, err) }
	if number, _ := module.Number(); number.RatString() != "6" {
		t.Fatalf("JoinKind.LeftSemi = %s; want 6", number.RatString())
	}
	module, found, err = library["JoinKind"].FieldWithContext("RightSemi", NewEvaluationContext())
	if err != nil || !found { t.Fatalf("JoinKind.RightSemi: found=%v err=%v", found, err) }
	if number, _ := module.Number(); number.RatString() != "7" {
		t.Fatalf("JoinKind.RightSemi = %s; want 7", number.RatString())
	}
}
