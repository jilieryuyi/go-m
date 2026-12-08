package runtime

import (
	"errors"
	"testing"
)

func TestListSortBudgetsCandidateAndResultBuffers(t *testing.T) {
	list := ListValue(NumberFromInt64(7))

	t.Run("exact budget", func(t *testing.T) {
		ctx := NewEvaluationContextWithLimits(nil, 10, 48)
		got, err := listSortValue(list, NullValue(), ctx)
		if err != nil {
			t.Fatalf("List.Sort: %v", err)
		}
		if got.String() != "{7}" {
			t.Fatalf("List.Sort = %s, want {7}", got)
		}
		if consumed := ctx.BytesConsumed(); consumed != 48 {
			t.Fatalf("bytes consumed = %d, want 48 (candidate + result)", consumed)
		}
	})

	t.Run("reject result before allocation", func(t *testing.T) {
		ctx := NewEvaluationContextWithLimits(nil, 10, 47)
		_, err := listSortValue(list, NullValue(), ctx)
		if !errors.Is(err, ErrEvaluationByteLimit) {
			t.Fatalf("List.Sort error = %v, want byte-limit error", err)
		}
		if consumed := ctx.BytesConsumed(); consumed != 24 {
			t.Fatalf("bytes consumed = %d, want 24 (retained candidate only)", consumed)
		}
	})
}

func TestListMaxNBudgetsCandidateAndResultBuffers(t *testing.T) {
	list := ListValue(NumberFromInt64(7))
	count := NumberFromInt64(1)

	t.Run("exact budget", func(t *testing.T) {
		ctx := NewEvaluationContextWithLimits(nil, 10, 48)
		got, err := listTopNValue(list, count, NullValue(), NullValue(), ctx, true, "List.MaxN")
		if err != nil {
			t.Fatalf("List.MaxN: %v", err)
		}
		if got.String() != "{7}" {
			t.Fatalf("List.MaxN = %s, want {7}", got)
		}
		if consumed := ctx.BytesConsumed(); consumed != 48 {
			t.Fatalf("bytes consumed = %d, want 48 (candidate + result)", consumed)
		}
	})

	t.Run("reject result before allocation", func(t *testing.T) {
		ctx := NewEvaluationContextWithLimits(nil, 10, 47)
		_, err := listTopNValue(list, count, NullValue(), NullValue(), ctx, true, "List.MaxN")
		if !errors.Is(err, ErrEvaluationByteLimit) {
			t.Fatalf("List.MaxN error = %v, want byte-limit error", err)
		}
		if consumed := ctx.BytesConsumed(); consumed != 24 {
			t.Fatalf("bytes consumed = %d, want 24 (retained candidate only)", consumed)
		}
	})
}
