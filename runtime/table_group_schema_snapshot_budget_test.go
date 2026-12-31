package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestGroupOperatorsBudgetSchemaBeforePublishingPlan(t *testing.T) {
	for _, operation := range []struct {
		name string
		call func(*EvaluationContext, *Table) error
	}{
		{name: "GroupLazy", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := table.GroupLazyWithComparerAndContext(ctx, []string{"payload"}, nil, GroupKindGlobal, Value{})
			return err
		}},
		{name: "GroupLocalStreaming", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := table.GroupLocalStreamingWithContext(ctx, []string{"payload"}, nil)
			return err
		}},
	} {
		t.Run(operation.name, func(t *testing.T) {
			source := newExtendedSchemaSnapshotTable(t, nil)
			ctx := NewEvaluationContextWithLimits(nil, 100, 127)
			err := operation.call(ctx, source)
			if !errors.Is(err, ErrEvaluationByteLimit) {
				t.Fatalf("%s error = %v, want byte limit", operation.name, err)
			}
			if got := ctx.BytesConsumed(); got != 0 {
				t.Fatalf("%s retained %d bytes after rejected schema snapshot, want 0", operation.name, got)
			}
		})
	}
}

func TestGroupOperatorsRetainCorrectSchemaBudget(t *testing.T) {
	t.Run("GroupLazy", func(t *testing.T) {
		source := newExtendedSchemaSnapshotTable(t, nil)
		ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
		if _, err := source.GroupLazyWithComparerAndContext(ctx, []string{"payload"}, nil, GroupKindGlobal, Value{}); err != nil {
			t.Fatal(err)
		}
		if got := ctx.BytesConsumed(); got != 48 {
			t.Fatalf("GroupLazy retained %d bytes, want 48 for output schema", got)
		}
	})
	t.Run("GroupLocalStreaming", func(t *testing.T) {
		source := newExtendedSchemaSnapshotTable(t, nil)
		ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
		if _, err := source.GroupLocalStreamingWithContext(ctx, []string{"payload"}, nil); err != nil {
			t.Fatal(err)
		}
		// The input snapshot owns 380 bytes (64 outer column slots plus the
		// detached nested type graph); the independent output schema owns 48.
		if got := ctx.BytesConsumed(); got != 428 {
			t.Fatalf("GroupLocalStreaming retained %d bytes, want 380 input-schema bytes + 48 output-schema bytes = 428", got)
		}
	})
}

// The input schema reservation succeeds at 380 bytes (64 outer slots plus
// the detached nested type graph), then the independent 48-byte output schema
// fails under a 427-byte budget. The constructor must roll back the already-
// admitted input snapshot instead of leaking its token.
func TestGroupLocalStreamingRollsBackInputSchemaWhenOutputBudgetFails(t *testing.T) {
	source := newExtendedSchemaSnapshotTable(t, nil)
	ctx := NewEvaluationContextWithLimits(nil, 100, 427)
	if _, err := source.GroupLocalStreamingWithContext(ctx, []string{"payload"}, nil); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("GroupLocalStreaming with 427-byte budget error = %v, want byte limit", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("GroupLocalStreaming retained %d bytes after output-schema rejection, want complete input-schema rollback", got)
	}
}

func TestGroupOperatorsObserveCancellationAfterSchemaSnapshot(t *testing.T) {
	for _, operation := range []struct {
		name string
		call func(*EvaluationContext, *Table) error
	}{
		{name: "GroupLazy", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := table.GroupLazyWithComparerAndContext(ctx, []string{"payload"}, nil, GroupKindGlobal, Value{})
			return err
		}},
		{name: "GroupLocalStreaming", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := table.GroupLocalStreamingWithContext(ctx, []string{"payload"}, nil)
			return err
		}},
	} {
		t.Run(operation.name, func(t *testing.T) {
			source := newExtendedSchemaSnapshotTable(t, nil)
			host, cancel := context.WithCancel(context.Background())
			defer cancel()
			ctx := NewEvaluationContextWithLimits(&cancelOnSecondContextErr{Context: host, cancel: cancel}, 100, 1<<20)
			err := operation.call(ctx, source)
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("%s error = %v, want context cancellation", operation.name, err)
			}
			if got := ctx.BytesConsumed(); got != 0 {
				t.Fatalf("%s retained %d bytes after cancellation, want 0", operation.name, got)
			}
		})
	}
}
