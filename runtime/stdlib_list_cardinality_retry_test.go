package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestListCardinalityRetriesTransientGeneratorCancellation(t *testing.T) {
	tests := []struct {
		name string
		run  func(Value, *EvaluationContext) (Value, error)
		want string
	}{
		{
			name: "count",
			run:  listCountValue,
			want: "3",
		},
		{
			name: "non-null count",
			run:  listNonNullCountValue,
			want: "2",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			values := []Value{
				NumberFromInt64(10),
				NullValue(),
				NumberFromInt64(30),
			}
			generator := &listGeneratorData{}
			generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
				calls++
				// The first attempt fails transiently before publishing item zero.
				// A later consumer must be able to retry the same index.
				if calls == 1 {
					return Value{}, false, context.Canceled
				}
				if index >= int64(len(values)) {
					return Value{}, false, nil
				}
				return values[index], true, nil
			}
			list := Value{kind: KindList, listGenerator: generator}

			if _, err := test.run(list, NewEvaluationContext()); !errors.Is(err, context.Canceled) {
				t.Fatalf("first evaluation error = %v, want context.Canceled", err)
			}

			got, err := test.run(list, NewEvaluationContext())
			if err != nil {
				t.Fatalf("retry evaluation: %v", err)
			}
			if got.String() != test.want {
				t.Fatalf("retry result = %s, want %s", got.String(), test.want)
			}
			if calls != 5 {
				t.Fatalf("generator calls = %d, want 5 (retry item zero, remaining items, and EOF)", calls)
			}
		})
	}
}
