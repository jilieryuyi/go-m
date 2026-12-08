package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestJoinFilterGroupPipelineResumesBeforeSort(t *testing.T) {
	leftCloses, rightCloses := 0, 0
	left, right := joinGroupPipelineTables(t, &leftCloses, &rightCloses)
	joined, err := left.JoinLazy(right, []string{"dept_id"}, []string{"id"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}

	host, cancel := context.WithCancel(context.Background())
	predicateCalls := 0
	predicate := FunctionValue(&NativeFunction{
		Name: "P10999KeepRowsAndCancelOnce",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			predicateCalls++
			if predicateCalls == 1 {
				cancel()
			}
			return LogicalValue(true), nil
		},
	})
	filtered, err := joined.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}

	aggregationCalls := 0
	aggregation := TableAggregation{
		Name: "total",
		Function: FunctionValue(&NativeFunction{
			Name: "P10999SumGroupAmounts",
			Parameters: []NativeParameter{{Name: "group"}},
			Contextual: func(args []Value, ctx *EvaluationContext) (Value, error) {
				aggregationCalls++
				group, ok := args[0].Table()
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				total := int64(0)
				for _, row := range group.Rows() {
					value, found, fieldErr := row.FieldWithContext("amount", ctx)
					if fieldErr != nil {
						return Value{}, fieldErr
					}
					if !found {
						return Value{}, errors.New("group row missing amount")
					}
					number, numberOK := value.Number()
					if !numberOK {
						return Value{}, ErrTypeMismatch
					}
					integer, integerOK := number.Int64()
					if !integerOK {
						return Value{}, ErrTypeMismatch
					}
					total += integer
				}
				return NumberFromInt64(total), nil
			},
		}),
	}
	grouped, err := filtered.GroupLocalStreaming([]string{"region"}, []TableAggregation{aggregation})
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := grouped.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	if _, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("first pipeline Next=(ok=%t, err=%v), want cancellation", ok, nextErr)
	}
	if predicateCalls != 1 || aggregationCalls != 0 {
		t.Fatalf("calls after cancellation: predicate=%d aggregation=%d, want 1 and 0", predicateCalls, aggregationCalls)
	}

	rows := make([]Value, 0, 2)
	for {
		row, ok, nextErr := iterator.Next(NewEvaluationContext())
		if nextErr != nil {
			t.Fatalf("resumed pipeline Next: %v", nextErr)
		}
		if !ok {
			break
		}
		rows = append(rows, row)
	}
	if predicateCalls != 4 {
		t.Fatalf("filter callback calls=%d, want 4 joined rows", predicateCalls)
	}
	if aggregationCalls != 2 {
		t.Fatalf("aggregation callback calls=%d, want 2 groups", aggregationCalls)
	}
	if leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("source closes: left=%d right=%d, want one each", leftCloses, rightCloses)
	}

	columns := []TableColumn{{Name: "region"}, {Name: "total"}}
	materialized, err := NewTable(columns, rows)
	if err != nil {
		t.Fatal(err)
	}
	sorted, err := materialized.SortBy(NewEvaluationContext(), []SortCriterion{{Column: "total", Descending: true}}, Value{})
	if err != nil {
		t.Fatal(err)
	}
	if sorted.RowCount() != 2 {
		t.Fatalf("sorted rows=%d, want 2", sorted.RowCount())
	}
	want := []struct {
		region string
		total string
	}{{"North", "12"}, {"South", "7"}}
	for i, expected := range want {
		region, found := sorted.rows[i].Field("region")
		if !found {
			t.Fatalf("sorted row %d missing region", i)
		}
		total, found := sorted.rows[i].Field("total")
		if !found {
			t.Fatalf("sorted row %d missing total", i)
		}
		gotRegion, _ := region.Text()
		if gotRegion != expected.region || total.String() != expected.total {
			t.Fatalf("sorted row %d=(%q,%s), want (%q,%s)", i, gotRegion, total, expected.region, expected.total)
		}
	}
}
