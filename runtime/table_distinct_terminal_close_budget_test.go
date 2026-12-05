package runtime

import (
	"errors"
	"testing"
)

func TestDistinctTerminalCloseErrorIsStableAndReleasesBudget(t *testing.T) {
	closeFailure := errors.New("distinct upstream close failed")
	builders := []struct {
		name string
		build func(*p8130CloseErrorIterator) TableRowIterator
	}{
		{
			name: "distinct",
			build: func(source *p8130CloseErrorIterator) TableRowIterator {
				return &distinctTableIterator{inner: source, keyNames: []string{"id"}}
			},
		},
		{
			name: "project distinct",
			build: func(source *p8130CloseErrorIterator) TableRowIterator {
				return &projectDistinctTableIterator{
					inner: source,
					names: []string{"id"},
					distinct: distinctTableIterator{keyNames: []string{"id"}},
				}
			},
		},
	}

	for _, test := range builders {
		t.Run(test.name, func(t *testing.T) {
			source := &p8130CloseErrorIterator{closeErr: closeFailure}
			iterator := test.build(source)
			ctx := NewEvaluationContextWithLimits(nil, 100, 4096)

			_, ok, firstErr := iterator.Next(ctx)
			if ok || !errors.Is(firstErr, closeFailure) {
				t.Fatalf("first Next() = (ok=%v, err=%v), want cached close failure at EOF", ok, firstErr)
			}
			if got := ctx.BytesConsumed(); got != 0 {
				t.Fatalf("retained byte budget after terminal EOF = %d, want 0", got)
			}

			_, ok, secondErr := iterator.Next(NewEvaluationContext())
			if ok || !errors.Is(secondErr, closeFailure) {
				t.Fatalf("second Next() = (ok=%v, err=%v), want same terminal close failure", ok, secondErr)
			}
			if closeErr := iterator.Close(); !errors.Is(closeErr, closeFailure) {
				t.Fatalf("Close() = %v, want cached close failure", closeErr)
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls = %d, want exactly one", source.closeCalls)
			}
		})
	}
}
