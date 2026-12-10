package runtime

import (
	"fmt"
	"testing"
)

type p1896SequenceCloseSource struct {
	rows       []Value
	nextIndex  int
	closeCalls int
}

func (it *p1896SequenceCloseSource) Next(*EvaluationContext) (Value, bool, error) {
	if it.nextIndex >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.nextIndex]
	it.nextIndex++
	return row, true, nil
}

func (it *p1896SequenceCloseSource) Close() error {
	it.closeCalls++
	return nil
}

func TestThreeNestedLocalGroupsCloseSourceExactlyOnceBeforeEOF(t *testing.T) {
	rows := make([]Value, 12)
	for i := range rows {
		rows[i] = mustRecord(t, RecordField{Name: "key", Value: TextValue(fmt.Sprintf("K%02d", i))})
	}
	source := &p1896SequenceCloseSource{rows: rows}
	input, err := NewLazyTable([]TableColumn{{Name: "key", TypeName: "text"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	level1, err := input.GroupLocalStreaming([]string{"key"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	level2, err := level1.GroupLocalStreaming([]string{"key"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	level3, err := level2.GroupLocalStreaming([]string{"key"}, nil)
	if err != nil {
		t.Fatal(err)
	}

	iterator, err := level3.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("first outer Next=(ok=%t, err=%v), want first grouped row", ok, err)
	}
	key, found := row.Field("key")
	if !found || key.String() != `"K00"` {
		t.Fatalf("first outer key=%v found=%t, want K00", key, found)
	}
	if source.nextIndex >= len(rows) {
		t.Fatalf("source consumed all %d rows before outer Close; want early-close checkpoint", len(rows))
	}
	if source.closeCalls != 0 {
		t.Fatalf("source Close calls before outer Close=%d, want 0", source.closeCalls)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("outer Close()=%v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated outer Close()=%v", err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d after nested cleanup, want exactly 1", source.closeCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || err == nil {
		t.Fatalf("Next after outer Close=(ok=%t, err=%v), want closed-iterator error", ok, err)
	}
}
