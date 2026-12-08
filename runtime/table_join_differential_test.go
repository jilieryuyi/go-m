package runtime

import (
	"fmt"
	"strconv"
	"testing"
)

func TestTableJoinMatchesStableNestedLoopReference(t *testing.T) {
	const leftCount, rightCount = 73, 61
	leftRows := make([]Value, leftCount)
	rightRows := make([]Value, rightCount)
	type pair struct{ left, right int64 }
	var want []pair
	state := uint32(0x9e3779b9)
	next := func() uint32 {
		state ^= state << 13
		state ^= state >> 17
		state ^= state << 5
		return state
	}
	leftKeys := make([]int64, leftCount)
	rightKeys := make([]int64, rightCount)
	for i := range leftRows {
		key := int64(next() % 11)
		leftKeys[i] = key
		leftRows[i] = mustRecord(t,
			RecordField{Name: "key", Value: NumberFromInt64(key)},
			RecordField{Name: "left_ordinal", Value: NumberFromInt64(int64(i))},
		)
	}
	for i := range rightRows {
		key := int64(next() % 11)
		rightKeys[i] = key
		rightRows[i] = mustRecord(t,
			RecordField{Name: "key_right", Value: NumberFromInt64(key)},
			RecordField{Name: "right_ordinal", Value: NumberFromInt64(int64(i))},
		)
	}
	// Independent left-major nested-loop oracle. This also specifies stable
	// ordering for duplicate keys on both sides.
	for i, leftKey := range leftKeys {
		for j, rightKey := range rightKeys {
			if leftKey == rightKey {
				want = append(want, pair{left: int64(i), right: int64(j)})
			}
		}
	}
	left, err := NewTable([]TableColumn{{Name: "key"}, {Name: "left_ordinal"}}, leftRows)
	if err != nil { t.Fatal(err) }
	right, err := NewTable([]TableColumn{{Name: "key_right"}, {Name: "right_ordinal"}}, rightRows)
	if err != nil { t.Fatal(err) }
	joined, err := left.Join(NewEvaluationContext(), right, []string{"key"}, []string{"key_right"}, JoinKindInner)
	if err != nil { t.Fatalf("Join: %v", err) }
	if joined.RowCount() != int64(len(want)) {
		t.Fatalf("join rows = %d, reference rows = %d", joined.RowCount(), len(want))
	}
	for i, expected := range want {
		leftValue, found, fieldErr := joined.rows[i].FieldWithContext("left_ordinal", NewEvaluationContext())
		if fieldErr != nil || !found { t.Fatalf("row %d left ordinal: found=%t err=%v", i, found, fieldErr) }
		rightValue, found, fieldErr := joined.rows[i].FieldWithContext("right_ordinal", NewEvaluationContext())
		if fieldErr != nil || !found { t.Fatalf("row %d right ordinal: found=%t err=%v", i, found, fieldErr) }
		leftNumber, ok := leftValue.Number()
		if !ok || !leftNumber.IsInt() || leftNumber.Num().Int64() != expected.left {
			t.Fatalf("row %d left ordinal = %v, want %d", i, leftValue, expected.left)
		}
		rightNumber, ok := rightValue.Number()
		if !ok || !rightNumber.IsInt() || rightNumber.Num().Int64() != expected.right {
			t.Fatalf("row %d right ordinal = %v, want %d", i, rightValue, expected.right)
		}
	}
}

func BenchmarkTableJoinCompositeKeyArity(b *testing.B) {
	for _, arity := range []int{1, 2, 4, 8} {
		b.Run(strconv.Itoa(arity), func(b *testing.B) {
			const rows = 512
			leftRows := make([]Value, rows)
			rightRows := make([]Value, rows)
			leftColumns := make([]TableColumn, arity+1)
			rightColumns := make([]TableColumn, arity+1)
			leftKeys := make([]string, arity)
			rightKeys := make([]string, arity)
			for k := 0; k < arity; k++ {
				leftKeys[k], rightKeys[k] = fmt.Sprintf("lk%d", k), fmt.Sprintf("rk%d", k)
				leftColumns[k], rightColumns[k] = TableColumn{Name: leftKeys[k]}, TableColumn{Name: rightKeys[k]}
			}
			leftColumns[arity], rightColumns[arity] = TableColumn{Name: "left_ordinal"}, TableColumn{Name: "right_ordinal"}
			for i := 0; i < rows; i++ {
				leftFields := make([]RecordField, 0, arity+1)
				rightFields := make([]RecordField, 0, arity+1)
				for k := 0; k < arity; k++ {
					value := NumberFromInt64(int64((i*37+k*13)%257))
					leftFields = append(leftFields, RecordField{Name: leftKeys[k], Value: value})
					rightFields = append(rightFields, RecordField{Name: rightKeys[k], Value: value})
				}
				leftFields = append(leftFields, RecordField{Name: "left_ordinal", Value: NumberFromInt64(int64(i))})
				rightFields = append(rightFields, RecordField{Name: "right_ordinal", Value: NumberFromInt64(int64(i))})
				var err error
				leftRows[i], err = RecordValue(leftFields...)
				if err != nil { b.Fatal(err) }
				rightRows[i], err = RecordValue(rightFields...)
				if err != nil { b.Fatal(err) }
			}
			left, err := NewTable(leftColumns, leftRows)
			if err != nil { b.Fatal(err) }
			right, err := NewTable(rightColumns, rightRows)
			if err != nil { b.Fatal(err) }
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := left.Join(NewEvaluationContext(), right, leftKeys, rightKeys, JoinKindInner); err != nil { b.Fatal(err) }
			}
		})
	}
}
