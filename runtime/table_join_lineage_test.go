package runtime

import "testing"

func TestJoinPlanRecordsExplicitLeftAndRightColumnLineage(t *testing.T) {
	left, err := NewTable([]TableColumn{{Name: "id"}, {Name: "left_value"}}, nil)
	if err != nil { t.Fatal(err) }
	right, err := NewTable([]TableColumn{{Name: "key"}, {Name: "right_value"}}, nil)
	if err != nil { t.Fatal(err) }

	cases := []struct {
		name string
		kind JoinKind
		want []ColumnLineage
	}{
		{"inner", JoinKindInner, []ColumnLineage{
			{OutputName:"id", SourceName:"id", SourceOperation:"Materialized"},
			{OutputName:"left_value", SourceName:"left_value", SourceOperation:"Materialized"},
			{OutputName:"key", SourceName:"key", SourceOperation:"Materialized", SourceInputIndex:1},
			{OutputName:"right_value", SourceName:"right_value", SourceOperation:"Materialized", SourceInputIndex:1},
		}},
		{"left anti", JoinKindLeftAnti, []ColumnLineage{
			{OutputName:"id", SourceName:"id", SourceOperation:"Materialized"},
			{OutputName:"left_value", SourceName:"left_value", SourceOperation:"Materialized"},
		}},
		{"right anti", JoinKindRightAnti, []ColumnLineage{
			{OutputName:"key", SourceName:"key", SourceOperation:"Materialized", SourceInputIndex:1},
			{OutputName:"right_value", SourceName:"right_value", SourceOperation:"Materialized", SourceInputIndex:1},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			joined, joinErr := left.JoinLazy(right, []string{"id"}, []string{"key"}, tc.kind)
			if joinErr != nil { t.Fatal(joinErr) }
			plan := joined.Plan()
			if len(plan.ColumnLineage) != len(tc.want) {
				t.Fatalf("lineage = %#v, want %#v", plan.ColumnLineage, tc.want)
			}
			for i, want := range tc.want {
				if plan.ColumnLineage[i] != want {
					t.Fatalf("lineage[%d] = %#v, want %#v", i, plan.ColumnLineage[i], want)
				}
				trace, traceErr := joined.TraceColumnLineage(want.OutputName)
				if traceErr != nil { t.Fatalf("trace %q: %v", want.OutputName, traceErr) }
				if len(trace) != 1 || trace[0] != want {
					t.Fatalf("trace %q = %#v, want %#v", want.OutputName, trace, want)
				}
			}
		})
	}
}

func TestJoinLineageSelectsRightInputWhenNamesOverlapInInputs(t *testing.T) {
	left, err := NewTable([]TableColumn{{Name:"left_id"}, {Name:"shared"}}, nil)
	if err != nil { t.Fatal(err) }
	right, err := NewTable([]TableColumn{{Name:"right_id"}, {Name:"shared"}}, nil)
	if err != nil { t.Fatal(err) }

	// Join's public flat schema currently rejects duplicate output names. Rename
	// the right-side field first; lineage must still follow the correct child.
	renamed, err := right.RenameColumnsLazy(map[string]string{"shared":"right_shared"})
	if err != nil { t.Fatal(err) }
	joined, err := left.JoinLazy(renamed, []string{"left_id"}, []string{"right_id"}, JoinKindInner)
	if err != nil { t.Fatal(err) }
	trace, err := joined.TraceColumnLineage("right_shared")
	if err != nil { t.Fatal(err) }
	if len(trace) != 2 || trace[0].SourceInputIndex != 1 || trace[1].OutputName != "shared" {
		t.Fatalf("right-side lineage trace = %#v", trace)
	}
}
