package runtime

import "testing"

type p8193CountingRowsIterator struct { rows []Value; onClose func() }
func (it *p8193CountingRowsIterator) Next(*EvaluationContext) (Value, bool, error) {
 if len(it.rows)==0 { return Value{}, false, nil }; row:=it.rows[0]; it.rows=it.rows[1:]; return row,true,nil
}
func (it *p8193CountingRowsIterator) Close() error { if it.onClose!=nil { it.onClose(); it.onClose=nil }; return nil }

func (it *p8193CountingRowsIterator) tableIteratorCleanupPending() bool { return false }

// P8-193 verifies that each traversal of a lazy ExpandTableColumn plan owns
// fresh outer and nested cursors. An early Close must not poison later passes.
func TestExpandTableColumnReopensOuterAndNestedSourcesForEachTraversal(t *testing.T) {
	outerOpens, outerCloses := 0, 0
	nestedOpens, nestedCloses := 0, 0

	nested, err := NewLazyTable([]TableColumn{{Name: "payload"}}, func() (TableRowIterator, error) {
		nestedOpens++
		return &p8193CountingRowsIterator{
			rows: []Value{mustRecord(t, RecordField{Name: "payload", Value: TextValue("kept")})},
			onClose: func() { nestedCloses++ },
		}, nil
	})
	if err != nil {
		t.Fatalf("NewLazyTable nested: %v", err)
	}

	outer, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "matches"}}, func() (TableRowIterator, error) {
		outerOpens++
		return &p8193CountingRowsIterator{
			rows: []Value{mustRecord(t,
				RecordField{Name: "id", Value: NumberFromInt64(7)},
				RecordField{Name: "matches", Value: TableValue(nested)},
			)},
			onClose: func() { outerCloses++ },
		}, nil
	})
	if err != nil {
		t.Fatalf("NewLazyTable outer: %v", err)
	}

	// The Go helper materializes eagerly; the M-level plan is the lazy form
	// whose per-traversal cursor ownership this test exercises.
	value, err := tableExpandTableColumn([]Value{
		TableValue(outer),
		TextValue("matches"),
		ListValue(TextValue("payload")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatalf("ExpandTableColumn: %v", err)
	}
	expanded, ok := value.Table()
	if !ok {
		t.Fatal("ExpandTableColumn produced a non-table result")
	}
	if outerOpens != 0 || nestedOpens != 0 {
		t.Fatalf("planning opened sources: outer=%d nested=%d; want both zero", outerOpens, nestedOpens)
	}

	for pass := 1; pass <= 2; pass++ {
		iterator, err := expanded.Iterate()
		if err != nil {
			t.Fatalf("pass %d Iterate: %v", pass, err)
		}
		row, ok, err := iterator.Next(NewEvaluationContext())
		if err != nil || !ok {
			t.Fatalf("pass %d first Next: ok=%t err=%v; want row", pass, ok, err)
		}
		payload, found, err := row.FieldWithContext("payload", NewEvaluationContext())
		if err != nil || !found {
			t.Fatalf("pass %d payload found=%t err=%v", pass, found, err)
		}
		if got, _ := payload.Text(); got != "kept" {
			t.Fatalf("pass %d payload=%q; want kept", pass, got)
		}
		if err := iterator.Close(); err != nil {
			t.Fatalf("pass %d Close: %v", pass, err)
		}
		if outerOpens != pass || nestedOpens != pass {
			t.Fatalf("pass %d opens: outer=%d nested=%d; want %d each", pass, outerOpens, nestedOpens, pass)
		}
		if outerCloses != pass || nestedCloses != pass {
			t.Fatalf("pass %d closes: outer=%d nested=%d; want %d each", pass, outerCloses, nestedCloses, pass)
		}
	}
}
