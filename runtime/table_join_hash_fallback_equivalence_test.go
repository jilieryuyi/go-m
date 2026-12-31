package runtime

import "testing"

// P10-699: Hash-indexed scalar keys and semantic-fallback list keys must
// produce identical row multiplicity, ordering, and side-selection semantics.
func TestStreamJoinHashAndSemanticFallbackHaveEquivalentResults(t *testing.T) {
	type rowSignature struct {
		left  string
		right string
	}
	readTag := func(t *testing.T, row Value, name string) string {
		t.Helper()
		value, found, err := row.FieldWithContext(name, NewEvaluationContext())
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if !found || value.Kind() == KindNull {
			return ""
		}
		got, ok := value.Text()
		if !ok {
			t.Fatalf("%s is not text: %v", name, value)
		}
		return got
	}
	collect := func(t *testing.T, leftKey, rightKey func(int64) Value, kind JoinKind) []rowSignature {
		t.Helper()
		left := joinTestTable(t, []TableColumn{{Name: "id"}, {Name: "left_tag"}},
			joinTestNumberRow(t, RecordField{Name: "id", Value: leftKey(2)}, RecordField{Name: "left_tag", Value: TextValue("L0")}),
			joinTestNumberRow(t, RecordField{Name: "id", Value: leftKey(1)}, RecordField{Name: "left_tag", Value: TextValue("L1")}),
			joinTestNumberRow(t, RecordField{Name: "id", Value: leftKey(2)}, RecordField{Name: "left_tag", Value: TextValue("L2")}),
			joinTestNumberRow(t, RecordField{Name: "id", Value: leftKey(4)}, RecordField{Name: "left_tag", Value: TextValue("L3")}),
		)
		right := joinTestTable(t, []TableColumn{{Name: "key"}, {Name: "right_tag"}},
			joinTestNumberRow(t, RecordField{Name: "key", Value: rightKey(2)}, RecordField{Name: "right_tag", Value: TextValue("R0")}),
			joinTestNumberRow(t, RecordField{Name: "key", Value: rightKey(3)}, RecordField{Name: "right_tag", Value: TextValue("R1")}),
			joinTestNumberRow(t, RecordField{Name: "key", Value: rightKey(2)}, RecordField{Name: "right_tag", Value: TextValue("R2")}),
		)
		joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, kind)
		if err != nil {
			t.Fatalf("JoinLazy(%v): %v", kind, err)
		}
		result, err := joined.Materialize(NewEvaluationContext(), 0)
		if err != nil {
			t.Fatalf("Materialize(%v): %v", kind, err)
		}
		signatures := make([]rowSignature, 0, result.RowCount())
		for _, row := range result.rows {
			signatures = append(signatures, rowSignature{
				left: readTag(t, row, "left_tag"),
				right: readTag(t, row, "right_tag"),
			})
		}
		return signatures
	}

	scalar := func(value int64) Value { return NumberFromInt64(value) }
	composite := func(value int64) Value { return ListValue(NumberFromInt64(value)) }
	kinds := []struct {
		name string
		kind JoinKind
	}{
		{"inner", JoinKindInner},
		{"left outer", JoinKindLeftOuter},
		{"right outer", JoinKindRightOuter},
		{"full outer", JoinKindFullOuter},
		{"left anti", JoinKindLeftAnti},
		{"right anti", JoinKindRightAnti},
		{"left semi", JoinKindLeftSemi},
		{"right semi", JoinKindRightSemi},
	}
	for _, test := range kinds {
		t.Run(test.name, func(t *testing.T) {
			hashRows := collect(t, scalar, scalar, test.kind)
			fallbackRows := collect(t, composite, composite, test.kind)
			if len(hashRows) != len(fallbackRows) {
				t.Fatalf("row counts differ: hash=%v fallback=%v", hashRows, fallbackRows)
			}
			for i := range hashRows {
				if hashRows[i] != fallbackRows[i] {
					t.Fatalf("row %d differs: hash=%#v fallback=%#v", i, hashRows[i], fallbackRows[i])
				}
			}
		})
	}
}
