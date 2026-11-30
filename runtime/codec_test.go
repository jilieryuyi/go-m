package runtime

import (
	"encoding/json"
	"errors"
	"math/big"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestValueCodecRoundTripPreservesExactNumbers(t *testing.T) {
	codec := NewValueCodec()
	original, err := NumberFromString("123456789012345678901234567890.1234567890123456789")
	if err != nil { t.Fatal(err) }
	envelope, err := codec.Encode(original, nil)
	if err != nil { t.Fatal(err) }
	data, err := json.Marshal(envelope)
	if err != nil { t.Fatal(err) }
	var decodedEnvelope HostValue
	if err := json.Unmarshal(data, &decodedEnvelope); err != nil { t.Fatal(err) }
	decoded, err := codec.Decode(decodedEnvelope)
	if err != nil { t.Fatal(err) }
	want, _ := original.Number()
	got, ok := decoded.Number()
	if !ok || got.Cmp(want) != 0 { t.Fatalf("decoded number = %v, want %v", got, want) }
	if decodedEnvelope.Version != HostValueVersion { t.Fatalf("version = %d", decodedEnvelope.Version) }
}

func TestValueCodecNestedListRecordAndError(t *testing.T) {
	codec := NewValueCodec()
	record, err := RecordValue(
		RecordField{Name: "name", Value: TextValue("M")},
		RecordField{Name: "values", Value: ListValue(NullValue(), LogicalValue(true), NumberValue(big.NewRat(7, 3)))},
		RecordField{Name: "failure", Value: ErrorValue("failed", TextValue("reason"))},
	)
	if err != nil { t.Fatal(err) }
	envelope, err := codec.Encode(record, nil)
	if err != nil { t.Fatal(err) }
	decoded, err := codec.Decode(envelope)
	if err != nil { t.Fatal(err) }
	fields, ok := decoded.Fields()
	if !ok || len(fields) != 3 { t.Fatalf("decoded fields = %#v", fields) }
	values, ok := fields[1].Value.List()
	if !ok || len(values) != 3 { t.Fatalf("decoded list = %#v", values) }
	number, _ := values[2].Number()
	if number.Cmp(big.NewRat(7, 3)) != 0 { t.Fatalf("nested number = %s", number) }
	errorValue, ok := fields[2].Value.Error()
	if !ok || errorValue.Message != "failed" || errorValue.Reason.String() != "\"reason\"" {
		t.Fatalf("decoded error = %#v", errorValue)
	}
}

func TestValueCodecMaterializesLazyValuesOnExplicitEncode(t *testing.T) {
	codec := NewValueCodec()
	calls := 0
	lazy := lazyListValue([]*Thunk{
		NewThunk(func(*EvaluationContext) (Value, error) { calls++; return NumberFromInt64(1), nil }),
		NewThunk(func(*EvaluationContext) (Value, error) { calls++; return NumberFromInt64(2), nil }),
	})
	if calls != 0 { t.Fatal("lazy list evaluated before encoding") }
	envelope, err := codec.Encode(lazy, nil)
	if err != nil { t.Fatal(err) }
	if calls != 2 { t.Fatalf("evaluations = %d, want 2", calls) }
	decoded, err := codec.Decode(envelope)
	if err != nil { t.Fatal(err) }
	items, ok := decoded.List()
	if !ok || len(items) != 2 || items[1].String() != "2" { t.Fatalf("decoded lazy list = %#v", items) }
}

func TestValueCodecTypeRoundTrip(t *testing.T) {
	codec := NewValueCodec()
	typeInfo := semantic.Type{
		Kind: semantic.TypeRecord,
		Open: true,
		Fields: []semantic.TypeField{{Name: "id", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}}},
	}
	decoded, err := codec.Encode(TypeValue(typeInfo), nil)
	if err != nil { t.Fatal(err) }
	value, err := codec.Decode(decoded)
	if err != nil { t.Fatal(err) }
	got, ok := value.TypeInfo()
	if !ok || got.Kind != semantic.TypeRecord || !got.Open || len(got.Fields) != 1 || got.Fields[0].Type.Name != "number" {
		t.Fatalf("decoded type = %#v", got)
	}
}

func TestValueCodecRejectsUnsupportedAndMalformedValues(t *testing.T) {
	codec := NewValueCodec()
	if _, err := codec.Encode(FunctionValue(testCallable{}), nil); !errors.Is(err, ErrUnsupportedHostValue) {
		t.Fatalf("function encode error = %v", err)
	}
	if _, err := codec.Decode(HostValue{Version: HostValueVersion, Value: &HostValueNode{Kind: "number", Number: "not-number"}}); !errors.Is(err, ErrInvalidHostValue) {
		t.Fatalf("malformed number error = %v", err)
	}
	if _, err := codec.Decode(HostValue{Version: 99, Value: &HostValueNode{Kind: "null"}}); !errors.Is(err, ErrInvalidHostValue) {
		t.Fatalf("version error = %v", err)
	}
	if _, err := codec.Decode(HostValue{Version: HostValueVersion, Value: &HostValueNode{Kind: "unknown"}}); !errors.Is(err, ErrInvalidHostValue) {
		t.Fatalf("unknown kind error = %v", err)
	}
}

func TestValueCodecEnforcesDepthAndNodeLimits(t *testing.T) {
	codec := ValueCodec{MaxDepth: 1, MaxNodes: 10}
	nested := ListValue(ListValue(NumberFromInt64(1)))
	if _, err := codec.Encode(nested, nil); !errors.Is(err, ErrHostValueLimit) {
		t.Fatalf("depth limit error = %v", err)
	}
	codec = ValueCodec{MaxDepth: 10, MaxNodes: 2}
	if _, err := codec.Encode(ListValue(NumberFromInt64(1), NumberFromInt64(2)), nil); !errors.Is(err, ErrHostValueLimit) {
		t.Fatalf("node limit error = %v", err)
	}
}

func TestHostValueUnmarshalRejectsTrailingJSONAndUnknownFields(t *testing.T) {
	var value HostValue
	if err := json.Unmarshal([]byte(`{"version":1,"value":{"kind":"null"}} {}`), &value); !errors.Is(err, ErrInvalidHostValue) {
		t.Fatalf("trailing JSON error = %v", err)
	}
	if err := json.Unmarshal([]byte(`{"version":1,"unexpected":true,"value":{"kind":"null"}}`), &value); err == nil {
		t.Fatal("expected unknown field rejection")
	}
}


func TestValueCodecDecodeManyUsesAggregateNodeBudget(t *testing.T) {
	codec := ValueCodec{MaxDepth: 8, MaxNodes: 2}
	nullValue := HostValue{Version: HostValueVersion, Value: &HostValueNode{Kind: "null"}}
	values, err := codec.DecodeMany([]HostValue{nullValue, nullValue})
	if err != nil || len(values) != 2 {
		t.Fatalf("DecodeMany at aggregate limit = %#v, %v", values, err)
	}
	if _, err := codec.DecodeMany([]HostValue{nullValue, nullValue, nullValue}); !errors.Is(err, ErrHostValueLimit) {
		t.Fatalf("DecodeMany over aggregate limit error = %v", err)
	}
}


func TestValueCodecRejectsMalformedHostTypeShapes(t *testing.T) {
	codec := NewValueCodec()
	primitiveNumber := &HostType{Kind: uint8(semantic.TypePrimitive), Name: "number"}
	cases := []struct {
		name string
		typeInfo *HostType
	}{
		{name: "primitive without name", typeInfo: &HostType{Kind: uint8(semantic.TypePrimitive)}},
		{name: "list without item", typeInfo: &HostType{Kind: uint8(semantic.TypeList)}},
		{name: "nullable with extraneous name", typeInfo: &HostType{Kind: uint8(semantic.TypeNullable), Name: "bad", Item: primitiveNumber}},
		{name: "record empty field name", typeInfo: &HostType{Kind: uint8(semantic.TypeRecord), Fields: []HostTypeField{{Type: primitiveNumber}}}},
		{name: "record duplicate field", typeInfo: &HostType{Kind: uint8(semantic.TypeRecord), Fields: []HostTypeField{{Name: "x", Type: primitiveNumber}, {Name: "x", Type: primitiveNumber}}}},
		{name: "function missing return", typeInfo: &HostType{Kind: uint8(semantic.TypeFunction)}},
		{name: "function duplicate parameter", typeInfo: &HostType{Kind: uint8(semantic.TypeFunction), Return: primitiveNumber, Parameters: []HostTypeParameter{{Name: "x", Type: primitiveNumber}, {Name: "x", Type: primitiveNumber}}}},
		{name: "table row is not record", typeInfo: &HostType{Kind: uint8(semantic.TypeTable), Row: primitiveNumber}},
		{name: "unknown kind", typeInfo: &HostType{Kind: 255}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			_, err := codec.Decode(HostValue{Version: HostValueVersion, Value: &HostValueNode{Kind: "type", Type: test.typeInfo}})
			if !errors.Is(err, ErrInvalidHostValue) { t.Fatalf("decode error = %v, want ErrInvalidHostValue", err) }
		})
	}
}

func TestValueCodecTypeNodesShareAggregateBudget(t *testing.T) {
	codec := ValueCodec{MaxDepth: 8, MaxNodes: 2}
	typeValue := TypeValue(semantic.Type{Kind: semantic.TypeList, Item: &semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}})
	if _, err := codec.Encode(typeValue, nil); !errors.Is(err, ErrHostValueLimit) {
		t.Fatalf("encode type over aggregate budget error = %v", err)
	}
	envelope := HostValue{Version: HostValueVersion, Value: &HostValueNode{Kind: "type", Type: &HostType{
		Kind: uint8(semantic.TypeList), Item: &HostType{Kind: uint8(semantic.TypePrimitive), Name: "number"},
	}}}
	if _, err := codec.Decode(envelope); !errors.Is(err, ErrHostValueLimit) {
		t.Fatalf("decode type over aggregate budget error = %v", err)
	}
}

func TestValueCodecTypeDepthLimit(t *testing.T) {
	codec := ValueCodec{MaxDepth: 2, MaxNodes: 20}
	typeInfo := semantic.Type{Kind: semantic.TypeList, Item: &semantic.Type{Kind: semantic.TypeList, Item: &semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}}}
	if _, err := codec.Encode(TypeValue(typeInfo), nil); !errors.Is(err, ErrHostValueLimit) {
		t.Fatalf("encode nested type depth error = %v", err)
	}
}


func TestValueCodecRejectsDeepHostTypeOnDecode(t *testing.T) {
	codec := ValueCodec{MaxDepth: 2, MaxNodes: 20}
	envelope := HostValue{Version: HostValueVersion, Value: &HostValueNode{Kind: "type", Type: &HostType{
		Kind: uint8(semantic.TypeList), Item: &HostType{Kind: uint8(semantic.TypeList), Item: &HostType{Kind: uint8(semantic.TypePrimitive), Name: "number"}},
	}}}
	if _, err := codec.Decode(envelope); !errors.Is(err, ErrHostValueLimit) {
		t.Fatalf("decode nested type depth error = %v", err)
	}
}

func TestHostValueUnmarshalRejectsUnknownNestedTypeFields(t *testing.T) {
	var value HostValue
	data := []byte(`{"version":1,"value":{"kind":"type","type":{"kind":3,"item":{"kind":2,"unexpected":true}}}}`)
	if err := json.Unmarshal(data, &value); err == nil {
		t.Fatal("expected unknown nested HostType field rejection")
	}
}


func TestValueCodecEnforcesPayloadByteLimit(t *testing.T) {
	value := TextValue("a moderately sized payload")
	if _, err := (ValueCodec{MaxBytes: 8}).Encode(value, nil); !errors.Is(err, ErrHostValueLimit) {
		t.Fatalf("encode byte limit error = %v", err)
	}
	envelope := HostValue{Version: HostValueVersion, Value: &HostValueNode{Kind: "text", Text: "a moderately sized payload"}}
	if _, err := (ValueCodec{MaxBytes: 8}).Decode(envelope); !errors.Is(err, ErrHostValueLimit) {
		t.Fatalf("decode byte limit error = %v", err)
	}
}

func TestValueCodecChargesSharedEvaluationByteBudget(t *testing.T) {
	codec := NewValueCodec()
	context := NewEvaluationContextWithLimits(nil, 10, 90)
	value := TextValue("payload")
	if _, err := codec.Encode(value, context); err != nil {
		t.Fatalf("first encode: %v", err)
	}
	consumed := context.BytesConsumed()
	if consumed == 0 || consumed >= context.ByteLimit() {
		t.Fatalf("unexpected first byte charge: %d", consumed)
	}
	if _, err := codec.Encode(value, context); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("second encode error = %v", err)
	}
	if context.BytesConsumed() != consumed {
		t.Fatalf("failed encode changed byte count: %d -> %d", consumed, context.BytesConsumed())
	}
}
