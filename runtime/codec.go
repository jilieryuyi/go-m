package runtime

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"strconv"
	"strings"

	"github.com/jilieryuyi/go-m/semantic"
)

const HostValueVersion = 1

var (
	ErrInvalidHostValue = errors.New("invalid host value")
	ErrUnsupportedHostValue = errors.New("unsupported host value")
	ErrHostValueLimit = errors.New("host value codec limit exceeded")
)

// HostValue is a versioned, JSON-compatible envelope for values crossing a
// process or language boundary. Number is encoded as an exact rational string.
type HostValue struct {
	Version int            `json:"version"`
	Value   *HostValueNode `json:"value"`
}

 
// HostValueNode is a tagged wire value. Only fields relevant to Kind are used.
type HostValueNode struct {
	Kind   string           `json:"kind"`
	Bool   bool             `json:"bool,omitempty"`
	Number string           `json:"number,omitempty"`
	Text   string           `json:"text,omitempty"`
	TemporalKind string `json:"temporalKind,omitempty"`
	Temporal string `json:"temporal,omitempty"`
	Duration string `json:"duration,omitempty"`
	List   []*HostValueNode `json:"list,omitempty"`
	Record []HostRecordField `json:"record,omitempty"`
	Type   *HostType        `json:"type,omitempty"`
	Error  *HostError       `json:"error,omitempty"`
	Table  *HostTable       `json:"table,omitempty"`
}

type HostTable struct {
	Columns []HostTableColumn `json:"columns"`
	Rows    []*HostValueNode  `json:"rows"`
}

type HostTableColumn struct {
	Name     string `json:"name"`
	TypeName string `json:"typeName,omitempty"`
	Optional bool   `json:"optional,omitempty"`
}

type HostRecordField struct {
	Name  string         `json:"name"`
	Value *HostValueNode `json:"value"`
}

type HostError struct {
	Message string         `json:"message"`
	Reason  *HostValueNode `json:"reason"`
}

// HostType mirrors semantic.Type without exposing Go pointers or interface
// values in the wire representation.
type HostType struct {
	Kind       uint8                 `json:"kind"`
	Name       string                `json:"name,omitempty"`
	Item       *HostType             `json:"item,omitempty"`
	Fields     []HostTypeField       `json:"fields,omitempty"`
	Open       bool                  `json:"open,omitempty"`
	Parameters []HostTypeParameter   `json:"parameters,omitempty"`
	Return     *HostType             `json:"return,omitempty"`
	Row        *HostType             `json:"row,omitempty"`
}

type HostTypeField struct {
	Name     string    `json:"name"`
	Type     *HostType `json:"type"`
	Optional bool      `json:"optional,omitempty"`
}

type HostTypeParameter struct {
	Name     string    `json:"name"`
	Type     *HostType `json:"type"`
	Optional bool      `json:"optional,omitempty"`
}

// ValueCodec controls bounded conversion between runtime Values and the
// versioned HostValue envelope. Lists and records are materialized explicitly
// by Encode using the supplied evaluation context.
type ValueCodec struct {
	MaxDepth int
	MaxNodes int
	MaxBytes int64
}

func NewValueCodec() ValueCodec {
	return ValueCodec{MaxDepth: 128, MaxNodes: 100000, MaxBytes: DefaultEvaluationByteLimit}
}

func (c ValueCodec) byteLimit() int64 {
	if c.MaxBytes <= 0 { return DefaultEvaluationByteLimit }
	return c.MaxBytes
}

func (c ValueCodec) limits() (int, int) {
	depth, nodes := c.MaxDepth, c.MaxNodes
	if depth <= 0 { depth = 128 }
	if nodes <= 0 { nodes = 100000 }
	return depth, nodes
}

// Encode materializes lazy lists and records in declaration/index order.
// Function values and invalid values are intentionally not serializable.
func (c ValueCodec) Encode(value Value, evaluation *EvaluationContext) (HostValue, error) {
	if evaluation == nil { evaluation = NewEvaluationContext() }
	node, err := c.encodeNode(value, evaluation, 0, new(int))
	if err != nil { return HostValue{}, err }
	envelope := HostValue{Version: HostValueVersion, Value: node}
	wire, err := json.Marshal(envelope)
	if err != nil { return HostValue{}, err }
	if int64(len(wire)) > c.byteLimit() { return HostValue{}, ErrHostValueLimit }
	if err := evaluation.consumeBytes(int64(len(wire))); err != nil { return HostValue{}, err }
	return envelope, nil
}

func (c ValueCodec) encodeNode(value Value, evaluation *EvaluationContext, depth int, count *int) (*HostValueNode, error) {
	maxDepth, maxNodes := c.limits()
	if depth > maxDepth { return nil, ErrHostValueLimit }
	*count++
	if *count > maxNodes { return nil, ErrHostValueLimit }
	if err := evaluation.HostContext().Err(); err != nil { return nil, err }

	node := &HostValueNode{}
	switch value.Kind() {
	case KindNull:
		node.Kind = "null"
	case KindLogical:
		node.Kind = "logical"
		node.Bool, _ = value.Logical()
	case KindNumber:
		node.Kind = "number"
		number, _ := value.Number()
		if number == nil { return nil, ErrInvalidHostValue }
		node.Number = number.RatString()
	case KindText:
		node.Kind = "text"
		node.Text, _ = value.Text()
	case KindTemporal:
		temporal, ok := value.Temporal()
		if !ok { return nil, ErrInvalidHostValue }
		node.Kind = "temporal"
		node.TemporalKind = strconv.Itoa(int(temporal.Kind()))
		node.Temporal = temporal.String()
	case KindDuration:
		duration, ok := value.Duration()
		if !ok { return nil, ErrInvalidHostValue }
		node.Kind = "duration"
		seconds, _ := duration.Seconds()
		node.Duration = seconds.RatString()
	case KindList:
		node.Kind = "list"
		items, err := value.ListWithContext(evaluation)
		if err != nil { return nil, err }
		node.List = make([]*HostValueNode, len(items))
		for i, item := range items {
			node.List[i], err = c.encodeNode(item, evaluation, depth+1, count)
			if err != nil { return nil, err }
		}
	case KindRecord:
		node.Kind = "record"
		fields, err := value.FieldsWithContext(evaluation)
		if err != nil { return nil, err }
		node.Record = make([]HostRecordField, len(fields))
		for i, field := range fields {
			child, childErr := c.encodeNode(field.Value, evaluation, depth+1, count)
			if childErr != nil { return nil, childErr }
			node.Record[i] = HostRecordField{Name: field.Name, Value: child}
		}
	case KindTable:
		node.Kind = "table"
		table, ok := value.Table()
		if !ok || table == nil { return nil, ErrInvalidHostValue }
		materialized, err := table.Materialize(evaluation, maxNodes)
		if errors.Is(err, ErrTableMaterializationLimit) { return nil, ErrHostValueLimit }
		if err != nil { return nil, err }
		columns := materialized.Columns()
		node.Table = &HostTable{Columns: make([]HostTableColumn, len(columns)), Rows: make([]*HostValueNode, materialized.RowCount())}
		for i, column := range columns {
			*count++
			if *count > maxNodes { return nil, ErrHostValueLimit }
			node.Table.Columns[i] = HostTableColumn{Name: column.Name, TypeName: column.TypeName, Optional: column.Optional}
		}
		for i, row := range materialized.Rows() {
			child, err := c.encodeNode(row, evaluation, depth+1, count)
			if err != nil { return nil, err }
			node.Table.Rows[i] = child
		}
	case KindType:
		node.Kind = "type"
		typeInfo, _ := value.TypeInfo()
		encodedType, typeErr := c.encodeHostType(typeInfo, depth+1, count)
		if typeErr != nil { return nil, typeErr }
		node.Type = encodedType
	case KindError:
		node.Kind = "error"
		errorValue, ok := value.Error()
		if !ok || errorValue == nil { return nil, ErrInvalidHostValue }
		reason, err := c.encodeNode(errorValue.Reason, evaluation, depth+1, count)
		if err != nil { return nil, err }
		node.Error = &HostError{Message: errorValue.Message, Reason: reason}
	case KindFunction:
		return nil, fmt.Errorf("%w: function values require a host function handle", ErrUnsupportedHostValue)
	case KindInvalid:
		return nil, ErrInvalidHostValue
	default:
		return nil, fmt.Errorf("%w: kind %d", ErrUnsupportedHostValue, value.Kind())
	}
	return node, nil
}

// Decode validates the envelope and constructs eager, immutable-by-convention
// runtime values. It never creates executable closures from wire data.
func (c ValueCodec) Decode(envelope HostValue) (Value, error) {
	values, err := c.DecodeMany([]HostValue{envelope})
	if err != nil {
		return Value{}, err
	}
	return values[0], nil
}

// DecodeMany decodes a batch under one shared node budget. This prevents a
// protocol caller from multiplying the configured limit by splitting a large
// payload into many individually-small arguments.
func (c ValueCodec) DecodeMany(envelopes []HostValue) ([]Value, error) {
	_, maxNodes := c.limits()
	wire, err := json.Marshal(envelopes)
	if err != nil { return nil, err }
	if int64(len(wire)) > c.byteLimit() { return nil, ErrHostValueLimit }
	count := new(int)
	values := make([]Value, len(envelopes))
	for index, envelope := range envelopes {
		if envelope.Version != HostValueVersion || envelope.Value == nil {
			return nil, fmt.Errorf("%w: argument %d has an unsupported version or missing value", ErrInvalidHostValue, index)
		}
		value, err := c.decodeNode(envelope.Value, 0, count)
		if err != nil {
			return nil, fmt.Errorf("decode value %d: %w", index, err)
		}
		if *count > maxNodes {
			return nil, ErrHostValueLimit
		}
		values[index] = value
	}
	return values, nil
}

func (c ValueCodec) decodeNode(node *HostValueNode, depth int, count *int) (Value, error) {
	maxDepth, maxNodes := c.limits()
	if node == nil { return Value{}, ErrInvalidHostValue }
	if depth > maxDepth { return Value{}, ErrHostValueLimit }
	*count++
	if *count > maxNodes { return Value{}, ErrHostValueLimit }
	switch node.Kind {
	case "null":
		return NullValue(), nil
	case "logical":
		return LogicalValue(node.Bool), nil
	case "number":
		number, ok := new(big.Rat).SetString(node.Number)
		if !ok { return Value{}, fmt.Errorf("%w: malformed number", ErrInvalidHostValue) }
		return NumberValue(number), nil
	case "text":
		return TextValue(node.Text), nil
	case "duration":
		seconds, ok := new(big.Rat).SetString(node.Duration)
		if !ok { return Value{}, fmt.Errorf("%w: invalid duration payload", ErrInvalidHostValue) }
		duration, err := DurationFromSeconds(seconds); if err != nil { return Value{}, ErrInvalidHostValue }; return DurationValue(duration)
	case "temporal":
		kind, err := strconv.Atoi(node.TemporalKind)
		if err != nil { return Value{}, ErrInvalidHostValue }
		var temporal Temporal
		switch TemporalKind(kind) {
		case TemporalDate:
			temporal, err = ParseDateText(node.Temporal, "invariant")
		case TemporalTime:
			temporal, err = ParseTimeText(node.Temporal)
		case TemporalDateTime:
			temporal, err = ParseDateTimeText(strings.Replace(node.Temporal, "T", " ", 1), "invariant")
		case TemporalDateTimeZone:
			temporal, err = ParseDateTimeZoneText(node.Temporal)
		default:
			return Value{}, ErrInvalidHostValue
		}
		if err != nil { return Value{}, fmt.Errorf("%w: invalid temporal payload", ErrInvalidHostValue) }
		return TemporalValue(temporal)
	case "list":
		items := make([]Value, len(node.List))
		for i, child := range node.List {
			value, err := c.decodeNode(child, depth+1, count)
			if err != nil { return Value{}, err }
			items[i] = value
		}
		return ListValue(items...), nil
	case "record":
		fields := make([]RecordField, len(node.Record))
		for i, field := range node.Record {
			value, err := c.decodeNode(field.Value, depth+1, count)
			if err != nil { return Value{}, err }
			fields[i] = RecordField{Name: field.Name, Value: value}
		}
		value, err := RecordValue(fields...)
		if err != nil { return Value{}, fmt.Errorf("%w: %v", ErrInvalidHostValue, err) }
		return value, nil
	case "table":
		if node.Table == nil { return Value{}, ErrInvalidHostValue }
		columns := make([]TableColumn, len(node.Table.Columns))
		for i, column := range node.Table.Columns {
			*count++
			if *count > maxNodes { return Value{}, ErrHostValueLimit }
			columns[i] = TableColumn{Name: column.Name, TypeName: column.TypeName, Optional: column.Optional}
		}
		rows := make([]Value, len(node.Table.Rows))
		for i, child := range node.Table.Rows {
			value, err := c.decodeNode(child, depth+1, count)
			if err != nil { return Value{}, err }
			rows[i] = value
		}
		table, err := NewTable(columns, rows)
		if err != nil { return Value{}, fmt.Errorf("%w: %v", ErrInvalidHostValue, err) }
		return TableValue(table), nil
	case "type":
		if node.Type == nil { return Value{}, ErrInvalidHostValue }
		typeInfo, err := c.decodeHostType(node.Type, depth+1, count)
		if err != nil { return Value{}, err }
		return TypeValue(typeInfo), nil
	case "error":
		if node.Error == nil || node.Error.Reason == nil { return Value{}, ErrInvalidHostValue }
		reason, err := c.decodeNode(node.Error.Reason, depth+1, count)
		if err != nil { return Value{}, err }
		return ErrorValue(node.Error.Message, reason), nil
	default:
		return Value{}, fmt.Errorf("%w: unknown kind %q", ErrInvalidHostValue, node.Kind)
	}
}

// MarshalJSON encodes the envelope using the standard library only.
func (v HostValue) MarshalJSON() ([]byte, error) {
	type wire HostValue
	return json.Marshal(wire(v))
}

// UnmarshalJSON rejects trailing JSON values while retaining strict envelope
// validation for Decode.
func (v *HostValue) UnmarshalJSON(data []byte) error {
	if v == nil { return ErrInvalidHostValue }
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var decoded struct {
		Version int `json:"version"`
		Value *HostValueNode `json:"value"`
	}
	if err := decoder.Decode(&decoded); err != nil { return fmt.Errorf("%w: %v", ErrInvalidHostValue, err) }
	if err := ensureJSONEOF(decoder); err != nil { return fmt.Errorf("%w: %v", ErrInvalidHostValue, err) }
	v.Version, v.Value = decoded.Version, decoded.Value
	return nil
}

func ensureJSONEOF(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil { return fmt.Errorf("%w: trailing JSON value", ErrInvalidHostValue) }
		return err
	}
	return nil
}

// encodeHostType applies the same depth and aggregate node budget as value
// encoding. Semantic types are pointer-linked, so the limits also stop cycles.
func (c ValueCodec) encodeHostType(source semantic.Type, depth int, count *int) (*HostType, error) {
	maxDepth, maxNodes := c.limits()
	if depth > maxDepth { return nil, ErrHostValueLimit }
	*count++
	if *count > maxNodes { return nil, ErrHostValueLimit }

	result := &HostType{Kind: uint8(source.Kind), Name: source.Name, Open: source.Open}
	var err error
	if source.Item != nil {
		result.Item, err = c.encodeHostType(*source.Item, depth+1, count)
		if err != nil { return nil, err }
	}
	if source.Return != nil {
		result.Return, err = c.encodeHostType(*source.Return, depth+1, count)
		if err != nil { return nil, err }
	}
	if source.Row != nil {
		result.Row, err = c.encodeHostType(*source.Row, depth+1, count)
		if err != nil { return nil, err }
	}
	if source.Fields != nil {
		result.Fields = make([]HostTypeField, len(source.Fields))
		for i, field := range source.Fields {
			child, childErr := c.encodeHostType(field.Type, depth+1, count)
			if childErr != nil { return nil, childErr }
			result.Fields[i] = HostTypeField{Name: field.Name, Type: child, Optional: field.Optional}
		}
	}
	if source.Parameters != nil {
		result.Parameters = make([]HostTypeParameter, len(source.Parameters))
		for i, parameter := range source.Parameters {
			child, childErr := c.encodeHostType(parameter.Type, depth+1, count)
			if childErr != nil { return nil, childErr }
			result.Parameters[i] = HostTypeParameter{Name: parameter.Name, Type: child, Optional: parameter.Optional}
		}
	}
	return result, nil
}

// decodeHostType validates the tagged type shape while decoding it. The
// shared counter prevents a deeply branched type from bypassing MaxNodes.
func (c ValueCodec) decodeHostType(source *HostType, depth int, count *int) (semantic.Type, error) {
	maxDepth, maxNodes := c.limits()
	if source == nil { return semantic.Type{}, ErrInvalidHostValue }
	if depth > maxDepth { return semantic.Type{}, ErrHostValueLimit }
	*count++
	if *count > maxNodes { return semantic.Type{}, ErrHostValueLimit }
	if semantic.TypeKind(source.Kind) > semantic.TypeTable { return semantic.Type{}, ErrInvalidHostValue }

	kind := semantic.TypeKind(source.Kind)
	hasItem := source.Item != nil
	hasFields := len(source.Fields) != 0
	hasParameters := len(source.Parameters) != 0
	hasReturn := source.Return != nil
	hasRow := source.Row != nil
	invalid := func() (semantic.Type, error) { return semantic.Type{}, ErrInvalidHostValue }
	switch kind {
	case semantic.TypeUnknown, semantic.TypeAny, semantic.TypeNull:
		if source.Name != "" || hasItem || hasFields || source.Open || hasParameters || hasReturn || hasRow { return invalid() }
	case semantic.TypePrimitive:
		if source.Name == "" || hasItem || hasFields || source.Open || hasParameters || hasReturn || hasRow { return invalid() }
	case semantic.TypeNullable, semantic.TypeList:
		if source.Name != "" || !hasItem || hasFields || source.Open || hasParameters || hasReturn || hasRow { return invalid() }
	case semantic.TypeRecord:
		if source.Name != "" || hasItem || hasParameters || hasReturn || hasRow { return invalid() }
	case semantic.TypeFunction:
		if source.Name != "" || hasItem || hasFields || source.Open || !hasReturn || hasRow { return invalid() }
	case semantic.TypeTable:
		if source.Name != "" || hasItem || hasFields || source.Open || hasParameters || hasReturn || !hasRow { return invalid() }
	}

	result := semantic.Type{Kind: kind, Name: source.Name, Open: source.Open}
	if hasItem {
		item, decodeErr := c.decodeHostType(source.Item, depth+1, count)
		if decodeErr != nil { return semantic.Type{}, decodeErr }
		result.Item = &item
	}
	if hasReturn {
		item, decodeErr := c.decodeHostType(source.Return, depth+1, count)
		if decodeErr != nil { return semantic.Type{}, decodeErr }
		result.Return = &item
	}
	if hasRow {
		item, decodeErr := c.decodeHostType(source.Row, depth+1, count)
		if decodeErr != nil { return semantic.Type{}, decodeErr }
		if item.Kind != semantic.TypeRecord { return invalid() }
		result.Row = &item
	}
	seenFields := make(map[string]struct{}, len(source.Fields))
	for _, field := range source.Fields {
		if field.Name == "" { return invalid() }
		if _, exists := seenFields[field.Name]; exists { return invalid() }
		seenFields[field.Name] = struct{}{}
		item, decodeErr := c.decodeHostType(field.Type, depth+1, count)
		if decodeErr != nil { return semantic.Type{}, decodeErr }
		result.Fields = append(result.Fields, semantic.TypeField{Name: field.Name, Type: item, Optional: field.Optional})
	}
	seenParameters := make(map[string]struct{}, len(source.Parameters))
	for _, parameter := range source.Parameters {
		if parameter.Name == "" { return invalid() }
		if _, exists := seenParameters[parameter.Name]; exists { return invalid() }
		seenParameters[parameter.Name] = struct{}{}
		item, decodeErr := c.decodeHostType(parameter.Type, depth+1, count)
		if decodeErr != nil { return semantic.Type{}, decodeErr }
		result.Parameters = append(result.Parameters, semantic.FunctionTypeParameter{Name: parameter.Name, Type: item, Optional: parameter.Optional})
	}
	return result, nil
}
