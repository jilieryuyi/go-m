package runtime

import "testing"

// P10-826: each emitted right-tail row must detach its own charge. Reusing
// the iterator with a different EvaluationContext must transfer only the
// provisional reservation, never a previously emitted row's caller-owned one.
func TestStreamRightSemiAndAntiDetachEachOutputAcrossContexts(t *testing.T) {
	const rowBytes int64 = 24 + 2*24

	tests := []struct {
		name string
		kind JoinKind
		matched []bool
		want []string
	}{
		{name: "right semi", kind: JoinKindRightSemi, matched: []bool{true, false, true}, want: []string{"semi-1", "semi-3"}},
		{name: "right anti", kind: JoinKindRightAnti, matched: []bool{true, false, true}, want: []string{"anti-2"}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			rows := []Value{
				joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(1)}, RecordField{Name: "tag", Value: TextValue("semi-1")}),
				joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(2)}, RecordField{Name: "tag", Value: TextValue("anti-2")}),
				joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(3)}, RecordField{Name: "tag", Value: TextValue("semi-3")}),
			}
			iterator := &streamJoinIterator{
				kind: test.kind,
				initialized: true,
				leftDone: true,
				trackRight: true,
				rightRows: &Table{
					columns: []TableColumn{{Name: "key"}, {Name: "tag"}},
					rows: rows,
				},
				rightMatched: append([]bool(nil), test.matched...),
			}

			contexts := make([]*EvaluationContext, 0, len(test.want))
			for i, want := range test.want {
				ctx := NewEvaluationContextWithLimits(nil, 10, rowBytes)
				row, ok, err := iterator.Next(ctx)
				if err != nil || !ok {
					t.Fatalf("output %d Next=(ok=%t, err=%v), want row", i, ok, err)
				}
				tag, found, err := row.FieldWithContext("tag", ctx)
				if err != nil || !found {
					t.Fatalf("output %d tag: found=%t err=%v", i, found, err)
				}
				if got, _ := tag.Text(); got != want {
					t.Fatalf("output %d tag=%q, want %q", i, got, want)
				}
				if got := ctx.BytesConsumed(); got != rowBytes {
					t.Fatalf("output %d context charge=%d, want %d", i, got, rowBytes)
				}
				contexts = append(contexts, ctx)
			}

			if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
				t.Fatalf("final Next=(ok=%t, err=%v), want EOF", ok, err)
			}
			if err := iterator.Close(); err != nil {
				t.Fatalf("Close: %v", err)
			}
			for i, ctx := range contexts {
				if got := ctx.BytesConsumed(); got != rowBytes {
					t.Fatalf("context %d charge after Close=%d, want detached row charge %d", i, got, rowBytes)
				}
			}
		})
	}
}
