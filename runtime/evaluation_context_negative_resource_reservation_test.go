package runtime

import "testing"

func TestEvaluationContextRejectsNegativeResourceReservations(t *testing.T) {
	tests := []struct {
		name string
		reserve func(*EvaluationContext) error
	}{
		{
			name: "combined rows",
			reserve: func(ctx *EvaluationContext) error {
				return ctx.consumeResources(-1, 0)
			},
		},
		{
			name: "combined bytes",
			reserve: func(ctx *EvaluationContext) error {
				return ctx.consumeResources(0, -1)
			},
		},
		{
			name: "combined mixed",
			reserve: func(ctx *EvaluationContext) error {
				return ctx.consumeResources(1, -1)
			},
		},
		{
			name: "rows",
			reserve: func(ctx *EvaluationContext) error {
				return ctx.consumeRows(-1)
			},
		},
		{
			name: "bytes",
			reserve: func(ctx *EvaluationContext) error {
				return ctx.consumeBytes(-1)
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := NewEvaluationContextWithLimits(nil, 10, 100)
			if err := ctx.consumeResources(2, 32); err != nil {
				t.Fatalf("initial reservation: %v", err)
			}
			if err := test.reserve(ctx); err == nil {
				t.Fatal("negative reservation unexpectedly succeeded")
			}
			rows, bytes := ctx.ResourceUsage()
			if rows != 2 || bytes != 32 {
				t.Fatalf("negative reservation mutated usage: rows=%d bytes=%d", rows, bytes)
			}
		})
	}
}

func TestEvaluationContextZeroResourceReservationsRemainNoOp(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 10, 100)
	if err := ctx.consumeResources(0, 0); err != nil {
		t.Fatalf("zero combined reservation: %v", err)
	}
	if err := ctx.consumeRows(0); err != nil {
		t.Fatalf("zero row reservation: %v", err)
	}
	if err := ctx.consumeBytes(0); err != nil {
		t.Fatalf("zero byte reservation: %v", err)
	}
	rows, bytes := ctx.ResourceUsage()
	if rows != 0 || bytes != 0 {
		t.Fatalf("zero reservations changed usage: rows=%d bytes=%d", rows, bytes)
	}
}
