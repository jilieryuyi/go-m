package runtime

import (
	"errors"
	"testing"
)

func TestJoinOutputRecordBudgetBoundaries(t *testing.T) {
	for _, test := range []struct{name string; limit int64; wantErr bool}{
		{name: "one byte short", limit: 71, wantErr: true},
		{name: "exact", limit: 72, wantErr: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := NewEvaluationContextWithLimits(nil, 10, test.limit)
			err := chargeJoinOutputRecord(ctx, 2)
			if test.wantErr {
				if !errors.Is(err, ErrEvaluationByteLimit) { t.Fatalf("charge error = %v; want byte limit", err) }
			} else if err != nil { t.Fatalf("exact charge: %v", err) }
		})
	}
}

func TestStreamJoinChargesOutputBeforeOuterRowConstruction(t *testing.T) {
	leftRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	rightRow := mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)})
	right, err := NewTable([]TableColumn{{Name:"key"}}, []Value{rightRow})
	if err != nil { t.Fatal(err) }
	iterator := &streamJoinIterator{
		left: &sliceTableIterator{},
		right: right,
		rightRows: right,
		initialized: true,
		kind: JoinKindLeftOuter,
		leftColumns: []TableColumn{{Name:"id"}},
		currentLeft: leftRow,
		haveLeft: true,
		matched: false,
	}
	ctx := NewEvaluationContextWithLimits(nil, 10, 71)
	_, ok, err := iterator.Next(ctx)
	if ok { t.Fatal("unexpected emitted row") }
	if !errors.Is(err, ErrEvaluationByteLimit) { t.Fatalf("Next error = %v; want byte limit", err) }
	if !iterator.haveLeft { t.Fatal("left row cursor advanced despite output reservation failure") }
}
