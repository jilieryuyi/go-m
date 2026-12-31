package runtime

import (
	"strings"
	"testing"
)

// P10-1905 covers panic containment for the blocking Table.Group comparer.
// Composite keys force the semantic comparer path instead of the scalar hash index.
func TestTableGroupComparerPanicReturnsEvaluationError(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(1))}),
		mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(1))}),
	})
	if err != nil {
		t.Fatalf("TableFromRecords: %v", err)
	}
	comparer := FunctionValue(&NativeFunction{
		Name: "P101905PanickingGroupComparer",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			panic("group comparer callback failure")
		},
	})
	_, err = source.groupWithStats(NewEvaluationContext(), []string{"key"}, nil, GroupKindGlobal, nil, comparer)
	if err == nil || !strings.Contains(err.Error(), "Table.Group comparer panicked") {
		t.Fatalf("Group error = %v, want contained comparer panic", err)
	}
}
