// Package runtime implements the value model and execution primitives for M.
package runtime

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"

	"github.com/jilieryuyi/go-m/semantic"
)

// Kind identifies the runtime representation of an M value.
type Kind uint8

const (
	KindInvalid Kind = iota
	KindNull
	KindLogical
	KindNumber
	KindText
	KindList
	KindRecord
	KindFunction
	KindType
	KindError
)

// Value is an immutable-by-convention tagged M value. Constructors and
// accessors copy mutable containers so callers cannot mutate stored values
// through slices or big.Rat pointers.
type Value struct {
	kind     Kind
	logical  bool
	number   *big.Rat
	text     string
	list     []Value
	record   []RecordField
	function Callable
	typeInfo semantic.Type
	err      *Error
}

// RecordField is an ordered field in an M record value.
type RecordField struct {
	Name  string
	Value Value
}

// Error is an M error value. Reason is retained as a value rather than being
// flattened to text, allowing later error-record and try/catch support.
type Error struct {
	Message string
	Reason  Value
}

// Callable is implemented by runtime closures and native M functions.
type Callable interface {
	Call(arguments []Value) Value
}

func NullValue() Value { return Value{kind: KindNull} }

func LogicalValue(value bool) Value {
	return Value{kind: KindLogical, logical: value}
}

func NumberValue(value *big.Rat) Value {
	if value == nil {
		return Value{kind: KindNumber, number: new(big.Rat)}
	}
	return Value{kind: KindNumber, number: new(big.Rat).Set(value)}
}

func NumberFromInt64(value int64) Value {
	return NumberValue(new(big.Rat).SetInt64(value))
}

// NumberFromString parses an exact integer, fraction, or decimal representation.
func NumberFromString(value string) (Value, error) {
	number, ok := new(big.Rat).SetString(value)
	if !ok {
		return Value{}, fmt.Errorf("invalid M number %q", value)
	}
	return NumberValue(number), nil
}

func TextValue(value string) Value {
	return Value{kind: KindText, text: value}
}

func ListValue(items ...Value) Value {
	return Value{kind: KindList, list: append([]Value(nil), items...)}
}

// RecordValue constructs a record and rejects duplicate field names.
func RecordValue(fields ...RecordField) (Value, error) {
	seen := make(map[string]struct{}, len(fields))
	copied := make([]RecordField, len(fields))
	for index, field := range fields {
		if _, exists := seen[field.Name]; exists {
			return Value{}, fmt.Errorf("duplicate record field %q", field.Name)
		}
		seen[field.Name] = struct{}{}
		copied[index] = field
	}
	return Value{kind: KindRecord, record: copied}, nil
}

func FunctionValue(function Callable) Value {
	if function == nil {
		return Value{}
	}
	return Value{kind: KindFunction, function: function}
}

func TypeValue(value semantic.Type) Value {
	return Value{kind: KindType, typeInfo: cloneType(value)}
}

func ErrorValue(message string, reason Value) Value {
	return Value{kind: KindError, err: &Error{Message: message, Reason: reason}}
}

func (v Value) Kind() Kind { return v.kind }

func (v Value) IsValid() bool { return v.kind != KindInvalid }

func (v Value) Logical() (bool, bool) {
	return v.logical, v.kind == KindLogical
}

func (v Value) Number() (*big.Rat, bool) {
	if v.kind != KindNumber || v.number == nil {
		return nil, false
	}
	return new(big.Rat).Set(v.number), true
}

func (v Value) Text() (string, bool) {
	return v.text, v.kind == KindText
}

func (v Value) List() ([]Value, bool) {
	if v.kind != KindList {
		return nil, false
	}
	return append([]Value(nil), v.list...), true
}

func (v Value) Fields() ([]RecordField, bool) {
	if v.kind != KindRecord {
		return nil, false
	}
	return append([]RecordField(nil), v.record...), true
}

func (v Value) Field(name string) (Value, bool) {
	if v.kind != KindRecord {
		return Value{}, false
	}
	for _, field := range v.record {
		if field.Name == name {
			return field.Value, true
		}
	}
	return Value{}, false
}

func (v Value) Function() (Callable, bool) {
	return v.function, v.kind == KindFunction && v.function != nil
}

func (v Value) TypeInfo() (semantic.Type, bool) {
	if v.kind != KindType {
		return semantic.Type{}, false
	}
	return cloneType(v.typeInfo), true
}

func (v Value) Error() (*Error, bool) {
	if v.kind != KindError || v.err == nil {
		return nil, false
	}
	copy := *v.err
	return &copy, true
}

// String returns a deterministic diagnostic-oriented representation. It is
// not intended to be a complete M source serializer.
func (v Value) String() string {
	switch v.kind {
	case KindInvalid:
		return "<invalid>"
	case KindNull:
		return "null"
	case KindLogical:
		return strconv.FormatBool(v.logical)
	case KindNumber:
		if v.number == nil {
			return "0"
		}
		return v.number.RatString()
	case KindText:
		return strconv.Quote(v.text)
	case KindList:
		items := make([]string, len(v.list))
		for index, item := range v.list {
			items[index] = item.String()
		}
		return "{" + strings.Join(items, ", ") + "}"
	case KindRecord:
		fields := make([]string, len(v.record))
		for index, field := range v.record {
			fields[index] = field.Name + " = " + field.Value.String()
		}
		return "[" + strings.Join(fields, ", ") + "]"
	case KindFunction:
		return "<function>"
	case KindType:
		return "type " + v.typeInfo.String()
	case KindError:
		if v.err == nil {
			return "error"
		}
		if v.err.Message == "" {
			return "error(" + v.err.Reason.String() + ")"
		}
		return "error(" + strconv.Quote(v.err.Message) + ")"
	default:
		return fmt.Sprintf("<value:%d>", v.kind)
	}
}

func cloneType(source semantic.Type) semantic.Type {
	result := source
	result.Fields = append([]semantic.TypeField(nil), source.Fields...)
	for index := range result.Fields {
		result.Fields[index].Type = cloneType(source.Fields[index].Type)
	}
	result.Parameters = append([]semantic.FunctionTypeParameter(nil), source.Parameters...)
	for index := range result.Parameters {
		result.Parameters[index].Type = cloneType(source.Parameters[index].Type)
	}
	if source.Item != nil {
		item := cloneType(*source.Item)
		result.Item = &item
	}
	if source.Return != nil {
		returnType := cloneType(*source.Return)
		result.Return = &returnType
	}
	if source.Row != nil {
		row := cloneType(*source.Row)
		result.Row = &row
	}
	return result
}
