package runtime

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestHostValueCodecRoundTripsTableSchemaAndRows(t *testing.T) {
	table, err := NewTable(
		[]TableColumn{{Name: "id", TypeName: "number"}, {Name: "label", TypeName: "text", Optional: true}},
		[]Value{
			mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)}, RecordField{Name: "label", Value: TextValue("seven")}),
			mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(8)}),
		},
	)
	if err != nil { t.Fatal(err) }
	encoded, err := NewValueCodec().Encode(TableValue(table), nil)
	if err != nil { t.Fatal(err) }
	wire, err := json.Marshal(encoded)
	if err != nil { t.Fatal(err) }
	var envelope HostValue
	if err := json.Unmarshal(wire, &envelope); err != nil { t.Fatal(err) }
	decoded, err := NewValueCodec().Decode(envelope)
	if err != nil { t.Fatal(err) }
	got, ok := decoded.Table()
	if !ok || got.RowCount() != 2 { t.Fatalf("decoded table = %v", decoded) }
	columns := got.Columns()
	if len(columns) != 2 || columns[0].Name != "id" || columns[1].TypeName != "text" || !columns[1].Optional {
		t.Fatalf("decoded schema = %+v", columns)
	}
	row, _, err := got.rows[1].FieldWithContext("label", NewEvaluationContext())
	if err != nil || row.Kind() != KindNull { t.Fatalf("optional field = %v, %v", row, err) }
}

func TestHostValueCodecCountsTableSchemaAgainstNodeBudget(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "id"}}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }
	codec := ValueCodec{MaxDepth: 8, MaxNodes: 2}
	if _, err := codec.Encode(TableValue(table), nil); err != ErrHostValueLimit {
		t.Fatalf("encode node budget error = %v", err)
	}
	encoded, err := NewValueCodec().Encode(TableValue(table), nil)
	if err != nil { t.Fatal(err) }
	codec = ValueCodec{MaxDepth: 8, MaxNodes: 2}
	if _, err := codec.Decode(encoded); !errors.Is(err, ErrHostValueLimit) {
		t.Fatalf("decode node budget error = %v", err)
	}
}
