// Package runtime implements the value model and execution primitives for M.
package runtime

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unsafe"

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
	KindTable
	KindEmbeddedDocument
	KindTemporal
	KindDuration
)

// Value is an immutable-by-convention tagged M value. Constructors and
// accessors copy mutable containers so callers cannot mutate stored values
// through slices or big.Rat pointers.
type Value struct {
	kind             Kind
	logical          bool
	number           *big.Rat
	text             string
	list             []Value
	lazyList         []*Thunk
	lazyFields       []LazyRecordField
	listRange        *numericListRange
	listView         *listViewData
	listConcat       *listConcatData
	listZip          *listZipData
	listGenerator    *listGeneratorData
	record           []RecordField
	recordIndex      map[string]int
	lazyRecordIndex  map[string]int
	function         Callable
	typeInfo         semantic.Type
	err              *Error
	table            *Table
	embeddedDocument *EmbeddedDocument
	temporal         Temporal
	duration         Duration
	declaredType     *semantic.Type
	metadata         *Value
}

// RecordField is an ordered field in an M record value.
type RecordField struct {
	Name  string
	Value Value
}

// Error is an M error value. Reason is retained as a value rather than being
// flattened to text, allowing later error-record and try/catch support.
type LazyRecordField struct {
	Name  string
	Thunk *Thunk
}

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
	return Value{kind: KindList, list: append([]Value{}, items...)}
}

// listValueOwned wraps a slice whose backing storage is exclusively owned by
// an immutable runtime object. The slice must never be mutated after transfer.
func listValueOwned(items []Value) Value {
	if items == nil {
		items = []Value{}
	}
	return Value{kind: KindList, list: items}
}

// RecordValue constructs a record and rejects duplicate field names.
func RecordValue(fields ...RecordField) (Value, error) {
	copied := append([]RecordField(nil), fields...)
	return recordValueOwned(copied)
}

// recordValueOwned constructs a record from a field slice exclusively owned by
// the caller. Unlike RecordValue, it transfers the slice without copying it.
func recordValueOwned(fields []RecordField) (Value, error) {
	indexByName := make(map[string]int, len(fields))
	for index, field := range fields {
		if _, exists := indexByName[field.Name]; exists {
			return Value{}, fmt.Errorf("duplicate record field %q", field.Name)
		}
		indexByName[field.Name] = index
	}
	return Value{kind: KindRecord, record: fields, recordIndex: indexByName}, nil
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

// EmbeddedDocumentValue creates an opaque M value that retains the identity
// and lazy shared exports of a validated linked document.
func EmbeddedDocumentValue(document *EmbeddedDocument) (Value, error) {
	if document == nil || document.document == nil || document.document.exports.Kind() != KindRecord {
		return Value{}, ErrInvalidEmbeddedDocument
	}
	return Value{kind: KindEmbeddedDocument, embeddedDocument: document}, nil
}

// EmbeddedDocument returns the host embedding handle carried by this value.
func (v Value) EmbeddedDocument() (*EmbeddedDocument, bool) {
	if v.kind != KindEmbeddedDocument || v.embeddedDocument == nil || v.embeddedDocument.document == nil {
		return nil, false
	}
	return v.embeddedDocument, true
}

// TemporalValue wraps a validated temporal scalar as an M runtime value.
func TemporalValue(value Temporal) (Value, error) {
	if !value.IsValid() {
		return Value{}, fmt.Errorf("invalid temporal value")
	}
	return Value{kind: KindTemporal, temporal: value}, nil
}

// Temporal returns the immutable temporal scalar carried by the value.
func (v Value) Temporal() (Temporal, bool) {
	return v.temporal, v.kind == KindTemporal && v.temporal.IsValid()
}

// DurationValue wraps an exact time span as an M runtime value.
func DurationValue(value Duration) (Value, error) {
	if !value.IsValid() {
		return Value{}, fmt.Errorf("invalid duration value")
	}
	seconds, _ := value.Seconds()
	duration, _ := DurationFromSeconds(seconds)
	return Value{kind: KindDuration, duration: duration}, nil
}

// Duration returns a defensive copy of the duration scalar.
func (v Value) Duration() (Duration, bool) {
	if v.kind != KindDuration || !v.duration.IsValid() {
		return Duration{}, false
	}
	seconds, _ := v.duration.Seconds()
	value, _ := DurationFromSeconds(seconds)
	return value, true
}

// TableValue wraps an immutable table snapshot as an M value.
func TableValue(table *Table) Value {
	if table == nil {
		return Value{}
	}
	return Value{kind: KindTable, table: table.clone()}
}

// tableValueOwned transfers a freshly constructed immutable table into a Value.
// Unlike TableValue, it does not clone the row/schema backing slices: callers
// must relinquish all mutable aliases after calling this helper.
func tableValueOwned(table *Table) Value {
	if table == nil {
		return Value{}
	}
	return Value{kind: KindTable, table: table}
}

// Table returns an independent table snapshot.
func (v Value) Table() (*Table, bool) {
	if v.kind != KindTable || v.table == nil {
		return nil, false
	}
	return v.table.clone(), true
}

// DeclaredType returns the optional M type annotation attached by Value.ReplaceType.
// The returned type is a deep copy; callers cannot mutate the value's metadata.
func (v Value) DeclaredType() (semantic.Type, bool) {
	if v.declaredType == nil {
		return semantic.Type{}, false
	}
	return cloneType(*v.declaredType), true
}

// WithDeclaredType returns a value snapshot carrying the supplied declared type.
// The underlying value and any lazy containers remain unchanged.
func (v Value) WithDeclaredType(valueType semantic.Type) Value {
	copied := cloneType(valueType)
	v.declaredType = &copied
	return v
}

// Metadata returns the metadata record attached by the M `meta` operator.
// The returned Value is a snapshot; false means no metadata was attached.
func (v Value) Metadata() (Value, bool) {
	if v.metadata == nil {
		return Value{}, false
	}
	return *v.metadata, true
}

// WithMetadata attaches an M record as metadata without changing the value's
// underlying kind or payload. Metadata is stored as an immutable snapshot.
// WithoutMetadata returns the same value with its M metadata record cleared.
// Other annotations, including the runtime's declared-type annotation, are untouched.
func (v Value) WithoutMetadata() Value {
	v.metadata = nil
	return v
}

func (v Value) WithMetadata(metadata Value) (Value, error) {
	if metadata.Kind() != KindRecord {
		return Value{}, fmt.Errorf("%w: metadata must be a record", ErrTypeMismatch)
	}
	copy := metadata
	v.metadata = &copy
	return v, nil
}

// WithMergedMetadata implements M's metadata-combination semantics: existing
// fields are retained and fields in the new record take precedence.
func (v Value) WithMergedMetadata(metadata Value) (Value, error) {
	return v.WithMergedMetadataContext(metadata, NewEvaluationContext())
}

// WithMergedMetadataContext merges metadata using the caller's evaluation
// context, preserving cancellation and resource-budget accounting while
// combining lazy metadata records.
func (v Value) WithMergedMetadataContext(metadata Value, context *EvaluationContext) (Value, error) {
	if metadata.Kind() != KindRecord {
		return Value{}, fmt.Errorf("%w: metadata must be a record", ErrTypeMismatch)
	}
	if v.metadata == nil {
		return v.WithMetadata(metadata)
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	merged, err := mergeRecordValues([]Value{*v.metadata, metadata}, context)
	if err != nil {
		return Value{}, fmt.Errorf("merge value metadata: %w", err)
	}
	return v.WithMetadata(merged)
}

// Compare returns the default M ordering of v and other.
// It returns -1 when v is smaller, 0 when equal, and 1 when greater.
// Null sorts before every non-null scalar; other values must be supported
// scalar values of the same kind. Use a custom comparer when another order
// is required.
func (v Value) Compare(other Value) (int, error) {
	return compareSortableValues(v, other)
}

func (v Value) Kind() Kind { return v.kind }

func (v Value) IsValid() bool { return v.kind != KindInvalid }

// IsRecordLike reports whether a value supports M record field operations.
// Linked embedded documents are opaque record-like values with lazy shared exports.
func (v Value) IsRecordLike() bool {
	return v.kind == KindRecord || (v.kind == KindEmbeddedDocument && v.embeddedDocument != nil && v.embeddedDocument.document != nil)
}

// recordBackingValue returns the record storage exposed by a record-like value.
// It does not force lazy fields and is intended for runtime internals only.
func (v Value) recordBackingValue() (Value, bool) {
	if v.kind == KindRecord {
		return v, true
	}
	if v.kind == KindEmbeddedDocument && v.embeddedDocument != nil && v.embeddedDocument.document != nil {
		backing := v.embeddedDocument.document.exports
		return backing, backing.kind == KindRecord
	}
	return Value{}, false
}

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

// listBackingValid distinguishes a valid empty eager list, whose backing
// slice is non-nil, from a zero value tagged as KindList with no representation.
func (v Value) listBackingValid() bool {
	if v.kind != KindList {
		return false
	}
	return v.list != nil || v.lazyList != nil || v.listRange != nil || v.listView != nil ||
		v.listConcat != nil || v.listZip != nil || v.listGenerator != nil
}

func (v Value) List() ([]Value, bool) {
	if !v.listBackingValid() || v.lazyList != nil || v.listRange != nil || v.listView != nil || v.listConcat != nil || v.listZip != nil || v.listGenerator != nil {
		return nil, false
	}
	return append([]Value{}, v.list...), true
}

// ListWithContext materializes a list in index order. Lazy elements are forced
// only when requested, and the supplied context preserves cycle detection.
func (v Value) ListWithContext(context *EvaluationContext) ([]Value, error) {
	if v.kind != KindList {
		return nil, ErrTypeMismatch
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	length := int64(0)
	knownLength := v.listGenerator == nil
	if knownLength {
		length, _ = v.ListLength()
		if length > int64(int(^uint(0)>>1)) {
			return nil, ErrListTooLarge
		}
	}
	iterator, err := NewListIterator(v, context)
	if err != nil {
		return nil, err
	}
	// Materialization owns this cursor. Release its list and evaluation-context
	// references on success, cancellation, budget failure, or producer error.
	defer iterator.Close()
	result := make([]Value, 0)
	if knownLength && length > 0 {
		// Known-length lists should allocate their final backing array once.
		// Repeated geometric growth both allocates transient arrays and charges
		// the evaluation budget for storage that the exact-size allocation avoids.
		const maxInt64 = int64(^uint64(0) >> 1)
		valueBytes := int64(unsafe.Sizeof(Value{}))
		if length > maxInt64/valueBytes {
			return nil, fmt.Errorf("Value.ListWithContext output size overflow")
		}
		if err := context.consumeBytes(length * valueBytes); err != nil {
			return nil, err
		}
		result = make([]Value, 0, int(length))
	}
	for {
		item, ok, nextErr := iterator.Next()
		if nextErr != nil {
			return nil, nextErr
		}
		if !ok {
			break
		}
		if !knownLength {
			result, err = growBudgetedValueSlice(result, context, "Value.ListWithContext")
			if err != nil {
				return nil, err
			}
		}
		result = append(result, item)
	}
	return result, nil
}

// ListLength returns a known list length without evaluating dynamic generators.
// Use ListLengthWithContext when the caller explicitly permits consuming a generator.
func (v Value) ListLength() (int64, bool) {
	if !v.listBackingValid() {
		return 0, false
	}
	if v.listRange != nil {
		return v.listRange.length, true
	}
	if v.listView != nil {
		return v.listView.length, true
	}
	if v.listConcat != nil {
		return v.listConcat.length, true
	}
	if v.listZip != nil {
		return v.listZip.length, true
	}
	if v.listGenerator != nil {
		return 0, false
	}
	if v.lazyList != nil {
		return int64(len(v.lazyList)), true
	}
	return int64(len(v.list)), true
}

// ListLengthWithContext returns the finite length, completing a dynamic list only when required.
func (v Value) ListLengthWithContext(context *EvaluationContext) (int64, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	if v.kind != KindList {
		return 0, ErrTypeMismatch
	}
	if v.listGenerator != nil {
		iterator, err := NewListIterator(v, context)
		if err != nil {
			return 0, err
		}
		// Length discovery may stop on any producer or budget error. Always
		// release the traversal cursor before returning to the caller.
		defer iterator.Close()
		var length int64
		for {
			_, ok, nextErr := iterator.NextWithContextCommitCallbackResultWithoutCacheCharge(context)
			if nextErr != nil {
				return 0, nextErr
			}
			if !ok {
				return length, nil
			}
			if length == int64(^uint64(0)>>1) {
				return 0, ErrListTooLarge
			}
			length++
		}
	}
	length, ok := v.ListLength()
	if !ok {
		return 0, ErrTypeMismatch
	}
	return length, nil
}

// ListItem retrieves one zero-based list item without forcing other elements.
func (v Value) ListItem(context *EvaluationContext, index int64) (Value, error) {
	return v.listItemWithContextMode(context, index, false)
}

// listItemWithContextCommitCallbackResultTraversal commits a generated item
// when its callback completed before cancellation, but does not charge the
// generator's persistent memoization cache to the equality traversal. Equality
// accounts for its own traversal rows and does not own the generator cache.
func (v Value) listItemWithContextCommitCallbackResultTraversal(context *EvaluationContext, index int64) (Value, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	if err := context.HostContext().Err(); err != nil {
		return Value{}, err
	}
	if v.kind == KindList && v.listGenerator != nil {
		return v.listGenerator.itemWithCacheBudgetMode(context, index, false, true)
	}
	return v.listItemWithContextMode(context, index, true)
}

// listItemWithContextMode serves indexed reads. Traversal mode skips generator
// cache budget charges because iterator row accounting owns that budget; the
// direct ListItem API keeps exact cache-allocation accounting.
// listItemWithContextCommitCallbackResult is reserved for resumable consumers
// that can retain a produced item before surfacing post-callback cancellation.
func (v Value) listItemWithContextCommitCallbackResult(context *EvaluationContext, index int64) (Value, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	if err := context.HostContext().Err(); err != nil {
		return Value{}, err
	}
	if v.kind == KindList && v.listGenerator != nil {
		// Commit callback results for resumable cursors while charging the
		// persistent memoization cache to the context that first publishes it.
		// The cache outlives this comparison frame, so its reservation must not
		// be refunded when the comparison is abandoned or its frame is transferred.
		return v.listGenerator.itemWithCacheBudgetMode(context, index, true, true)
	}
	return v.listItemWithContextMode(context, index, true)
}

func (v Value) listItemWithContextMode(context *EvaluationContext, index int64, traversal bool) (Value, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	// All list representations share the same consumer cancellation boundary.
	// Check before bounds, cache, or composition reads so immutable and
	// composite lists do not silently bypass cancellation semantics.
	if err := context.HostContext().Err(); err != nil {
		return Value{}, err
	}
	if v.kind != KindList {
		return Value{}, ErrTypeMismatch
	}
	if index < 0 {
		return Value{}, ErrListIndexOutOfRange
	}
	if v.listRange != nil {
		if index >= v.listRange.length {
			return Value{}, ErrListIndexOutOfRange
		}
		delta := new(big.Int).Mul(big.NewInt(index), v.listRange.step)
		n := new(big.Int).Add(v.listRange.start, delta)
		// n and the Rat are freshly allocated here, so transferring ownership
		// avoids NumberValue's defensive copy without exposing mutable state.
		return Value{kind: KindNumber, number: new(big.Rat).SetInt(n)}, nil
	}
	if v.listConcat != nil {
		if index >= v.listConcat.length {
			return Value{}, ErrListIndexOutOfRange
		}
		segment := sort.Search(len(v.listConcat.ends), func(i int) bool { return index < v.listConcat.ends[i] })
		start := int64(0)
		if segment > 0 {
			start = v.listConcat.ends[segment-1]
		}
		return v.listConcat.segments[segment].listItemWithContextMode(context, index-start, traversal)
	}
	if v.listGenerator != nil {
		return v.listGenerator.itemWithCacheBudgetMode(context, index, !traversal, false)
	}
	if v.listZip != nil {
		if index >= v.listZip.length {
			return Value{}, ErrListIndexOutOfRange
		}
		// Reserve the complete tuple before evaluating any source. This keeps
		// a rejected allocation from consuming source work or partially
		// publishing a zipped row.
		items := make([]Value, 0)
		for range v.listZip.sources {
			var err error
			items, err = growBudgetedValueSlice(items, context, "List.Zip item")
			if err != nil {
				return Value{}, err
			}
			items = append(items, Value{})
		}
		for i, source := range v.listZip.sources {
			item, err := source.listItemWithContextMode(context, index, true)
			if err != nil {
				return Value{}, err
			}
			items[i] = item
		}
		// items is newly allocated and exclusively owned by this Value.
		return Value{kind: KindList, list: items}, nil
	}
	if v.listView != nil {
		if index >= v.listView.length {
			return Value{}, ErrListIndexOutOfRange
		}
		sourceIndex := v.listView.start + index*v.listView.step
		item, err := v.listView.source.listItemWithContextMode(context, sourceIndex, traversal)
		if err != nil {
			return Value{}, err
		}
		if v.listView.transform != nil {
			item, err = invokeHostFunctionWithBudgetedArg(*v.listView.transform, item, context, "List.Transform view callback")
			if err != nil {
				return Value{}, fmt.Errorf("List.Transform item %d: %w", index, err)
			}
		}
		return item, nil
	}
	if v.lazyList != nil {
		if index >= int64(len(v.lazyList)) {
			return Value{}, ErrListIndexOutOfRange
		}
		return v.lazyList[index].Force(context)
	}
	if index >= int64(len(v.list)) {
		return Value{}, ErrListIndexOutOfRange
	}
	return v.list[index], nil
}

type numericListRange struct {
	start  *big.Int
	step   *big.Int
	length int64
}

// listConcatValue builds an indexed concatenation when every segment has a
// known finite length. It does not force segment elements; generated segments
// with unknown lengths remain on the streaming Combine path.
func listConcatValue(segments []Value) (Value, bool) {
	if len(segments) == 0 {
		return ListValue(), true
	}

	// Flatten existing concatenations before building the cumulative index.
	// This keeps repeated Combine operations from creating a tree whose lookup
	// cost grows with the number of composition layers.
	flat := make([]Value, 0, len(segments))
	stack := make([]Value, 0, len(segments))
	for index := len(segments) - 1; index >= 0; index-- {
		stack = append(stack, segments[index])
	}
	for len(stack) > 0 {
		last := len(stack) - 1
		segment := stack[last]
		stack = stack[:last]
		if segment.Kind() != KindList {
			return Value{}, false
		}
		if segment.listConcat != nil {
			for index := len(segment.listConcat.segments) - 1; index >= 0; index-- {
				stack = append(stack, segment.listConcat.segments[index])
			}
			continue
		}
		length, known := segment.ListLength()
		if !known || length < 0 {
			return Value{}, false
		}
		// Empty segments have no observable items and need no index entry.
		if length == 0 {
			continue
		}
		flat = append(flat, segment)
	}
	if len(flat) == 0 {
		return ListValue(), true
	}

	ends := make([]int64, len(flat))
	var total int64
	const maxInt64 = int64(^uint64(0) >> 1)
	for index, segment := range flat {
		length, known := segment.ListLength()
		if !known || length < 0 || length > maxInt64-total {
			return Value{}, false
		}
		total += length
		ends[index] = total
	}
	return Value{kind: KindList, listConcat: &listConcatData{
		segments: flat,
		ends:     ends,
		length:   total,
	}}, true
}

type listConcatData struct {
	segments []Value
	ends     []int64
	length   int64
}
type listZipData struct {
	sources []Value
	length  int64
}

type listGeneratorState uint8

const (
	listGeneratorIdle listGeneratorState = iota
	listGeneratorRunning
	listGeneratorExhausted
	listGeneratorFailed
	listGeneratorInvalid
)

func (state listGeneratorState) String() string {
	switch state {
	case listGeneratorIdle:
		return "idle"
	case listGeneratorRunning:
		return "running"
	case listGeneratorExhausted:
		return "exhausted"
	case listGeneratorFailed:
		return "failed"
	default:
		return "invalid"
	}
}

// lifecycleStateLocked derives the externally meaningful lifecycle from the
// fields protected by mu. The item cache is deliberately orthogonal: a failed
// generator may still serve its already-published prefix.
// beginProductionLocked claims the next unpublished index. The caller must
// hold g.mu; the returned callback is invoked only after the mutex is released.
func (g *listGeneratorData) beginProductionLocked() (func(*EvaluationContext, int64) (Value, bool, error), int64, error) {
	if state := g.lifecycleStateLocked(); state != listGeneratorIdle {
		return nil, 0, fmt.Errorf("cannot begin list generator production from state %s", state)
	}
	index := int64(len(g.items))
	next := g.next
	g.generating = true
	return next, index, nil
}

// publishProductionLocked is the single publication transition for a claimed
// producer callback. The caller must hold g.mu. Transient errors release the
// in-flight claim but keep the producer retryable; permanent errors and EOF
// release all producer-only references.
func (g *listGeneratorData) publishProductionLocked(value Value, ok bool, produceErr error) {
	g.generating = false
	switch {
	case produceErr != nil:
		if !isTransientEvaluationError(produceErr) {
			g.err = produceErr
			g.next = nil
			g.pipeline = nil
		}
	case !ok:
		g.done = true
		g.next = nil
		g.pipeline = nil
	default:
		g.items = append(g.items, value)
	}
	g.cond.Broadcast()
}

func (g *listGeneratorData) lifecycleStateLocked() listGeneratorState {
	if g == nil {
		return listGeneratorInvalid
	}
	// A completed callback whose cache admission failed is retained as a
	// pending value. It is a valid retryable idle state, but it must never
	// overlap an active producer or a terminal state. Conversely, a value
	// without the ownership flag would be silently retained and leaked.
	if g.hasPendingValue {
		if g.generating || g.done || g.err != nil || g.next == nil || !g.pendingValue.IsValid() {
			return listGeneratorInvalid
		}
	} else if g.pendingValue.IsValid() {
		return listGeneratorInvalid
	}
	if g.generating {
		if g.done || g.err != nil || g.next == nil {
			return listGeneratorInvalid
		}
		return listGeneratorRunning
	}
	if g.done {
		if g.err != nil || g.next != nil || g.pipeline != nil {
			return listGeneratorInvalid
		}
		return listGeneratorExhausted
	}
	if g.err != nil {
		if g.next != nil || g.pipeline != nil {
			return listGeneratorInvalid
		}
		return listGeneratorFailed
	}
	if g.next == nil {
		if g.pipeline != nil {
			return listGeneratorInvalid
		}
		return listGeneratorExhausted
	}
	return listGeneratorIdle
}

type listGeneratorData struct {
	mu              sync.Mutex
	cond            *sync.Cond
	generating      bool
	waiters         int
	items           []Value
	pendingValue    Value
	hasPendingValue bool
	done            bool
	err             error
	next            func(*EvaluationContext, int64) (Value, bool, error)
	pipeline        *listTransformPipeline
	// budgetStage marks lazy adapters whose output is a separately budgeted
	// pipeline row even when producing it also advances a nested source.
	budgetStage     bool
	records         *tableRecordsListState
	retryCleanup    func() error
	// retryCleanupStableError is returned to callers that were already waiting
	// for terminal publication when a cleanup attempt was in flight. Such
	// callers should observe the stable producer failure, not a recovered
	// attempt-local cleanup diagnostic retained for later sequential reads.
	retryCleanupStableError error
}

// item returns a memoized item, allowing exactly one producer callback at a
// time. The callback runs without g.mu held so cached reads and cancellation
// checks by other consumers are not blocked by arbitrary producer work.
func (g *listGeneratorData) item(ctx *EvaluationContext, index int64) (Value, error) {
	return g.itemWithCacheBudget(ctx, index, true)
}

func (g *listGeneratorData) itemWithCacheBudget(ctx *EvaluationContext, index int64, chargeCache bool) (Value, error) {
	return g.itemWithCacheBudgetMode(ctx, index, chargeCache, false)
}

func (g *listGeneratorData) itemWithCacheBudgetMode(ctx *EvaluationContext, index int64, chargeCache, commitCallbackResult bool) (Value, error) {
	if index < 0 {
		return Value{}, ErrListIndexOutOfRange
	}
	if ctx == nil {
		ctx = NewEvaluationContext()
	}
	waitedForProduction := false
	growCache := func(values []Value) ([]Value, error) {
		if chargeCache {
			return growBudgetedValueSlice(values, ctx, "List generator cache")
		}
		return growUnbudgetedValueSlice(values, "List generator cache")
	}

	g.mu.Lock()
	if g.cond == nil {
		g.cond = sync.NewCond(&g.mu)
	}
	for {
		// Cancellation applies to cache hits as well as producer work. Check
		// while holding the publication mutex so a caller cannot cross the
		// cache-read boundary after its host context has been canceled.
		if err := ctx.HostContext().Err(); err != nil {
			g.mu.Unlock()
			return Value{}, err
		}
		// Published prefix items remain readable after a later production
		// failure. The terminal error applies only at and beyond the first
		// unpublished index, so check the cache before the failure state.
		if index < int64(len(g.items)) {
			value := g.items[index]
			g.mu.Unlock()
			return value, nil
		}
		// Validate the complete state before acting on pending data. In
		// particular, a pending value must not bypass checks for impossible
		// combinations such as pending+running or pending+terminal.
		switch state := g.lifecycleStateLocked(); state {
		case listGeneratorFailed:
			err := g.err
			stableWaiterErr := g.retryCleanupStableError
			records := g.records
			retryCleanup := g.retryCleanup
			g.mu.Unlock()
			// Some adapters own cleanup independently of the generator callback.
			// Retry retained cleanup after publishing a terminal callback error,
			// without rerunning the callback or changing its cached result.
			if retryCleanup != nil {
				if cleanupErr := retryCleanup(); cleanupErr != nil {
					// A caller already waiting for terminal publication observes
					// the stable producer failure, not the attempt-local cleanup
					// diagnostic produced by the serialized retry.
					if waitedForProduction && stableWaiterErr != nil {
						return Value{}, stableWaiterErr
					}
					return Value{}, joinTableIteratorCloseErrors(err, fmt.Errorf("list generator cleanup retry: %w", cleanupErr))
				}
			}
			if records != nil {
				if cleanupErr := records.retryPendingClose(); cleanupErr != nil {
					return Value{}, joinTableIteratorCloseErrors(err, fmt.Errorf("Table.ToRecords iterator close retry: %w", cleanupErr))
				}
			}
			// Select the waiter-specific diagnostic only after the serialized
			// cleanup retry has completed. The producer's cached error remains
			// unchanged for later sequential reads.
			if waitedForProduction && stableWaiterErr != nil {
				return Value{}, stableWaiterErr
			}
			return Value{}, err
		case listGeneratorExhausted:
			g.mu.Unlock()
			return Value{}, ErrListIndexOutOfRange
		case listGeneratorInvalid:
			g.mu.Unlock()
			return Value{}, fmt.Errorf("invalid list generator lifecycle state: %s", state)
		}
		// A producer callback may already have completed while the active
		// consumer lacked enough byte budget to grow the cache. Publish that
		// value on a later attempt without executing the callback again.
		if g.hasPendingValue {
			grown, growErr := growCache(g.items)
			if growErr != nil {
				g.mu.Unlock()
				return Value{}, growErr
			}
			g.items = grown
			g.items = append(g.items, g.pendingValue)
			g.pendingValue = Value{}
			g.hasPendingValue = false
			g.cond.Broadcast()
			continue
		}
		if err := ctx.HostContext().Err(); err != nil {
			g.mu.Unlock()
			return Value{}, err
		}
		if g.generating {
			hostContext := ctx.HostContext()
			stopCancellationWake := context.AfterFunc(hostContext, func() {
				g.mu.Lock()
				g.cond.Broadcast()
				g.mu.Unlock()
			})
			g.waiters++
			g.cond.Wait()
			g.waiters--
			waitedForProduction = true
			stopCancellationWake()
			if err := hostContext.Err(); err != nil {
				g.mu.Unlock()
				return Value{}, err
			}
			continue
		}

		// If this caller waited for an earlier production but now claims
		// a new one itself, a later failure belongs to this caller's attempt,
		// not to the production it previously waited on.
		waitedForProduction = false
		next, generatingIndex, beginErr := g.beginProductionLocked()
		if beginErr != nil {
			g.mu.Unlock()
			return Value{}, beginErr
		}
		g.mu.Unlock()

		value, ok, produceErr := produceListGeneratorItem(next, ctx, generatingIndex)

		g.mu.Lock()
		// Match Thunk publication semantics: a producer callback may be
		// supplied by an extension and may ignore its context. Recheck the
		// owner's cancellation while holding the publication mutex so a
		// canceled evaluation cannot publish a value or permanent error.
		if contextErr := ctx.HostContext().Err(); contextErr != nil &&
			!(commitCallbackResult && produceErr == nil && ok) {
			if produceErr == nil || !errors.Is(produceErr, contextErr) {
				value = Value{}
				ok = false
				produceErr = contextErr
			}
		}
		if produceErr == nil && ok {
			grown, growErr := growCache(g.items)
			if growErr != nil {
				// The producer has committed its result, but cache admission is
				// retryable. Retain the value and release the producer claim so
				// another consumer can publish it under a sufficient budget.
				g.pendingValue = value
				g.hasPendingValue = true
				g.generating = false
				g.cond.Broadcast()
				g.mu.Unlock()
				return Value{}, growErr
			}
			g.items = grown
		}
		g.publishProductionLocked(value, ok, produceErr)
		if produceErr != nil {
			g.mu.Unlock()
			return Value{}, produceErr
		}
		// Loop back through the published state. Another waiter may have
		// already requested a later index and can continue producing it.
	}
}

// transformPipelineSnapshot returns immutable fusion metadata under the
// generator lock. Terminal generators clear this metadata to release captured
// source values and callbacks.
func (g *listGeneratorData) transformPipelineSnapshot() *listTransformPipeline {
	if g == nil {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.pipeline
}

func produceListGeneratorItem(next func(*EvaluationContext, int64) (Value, bool, error), context *EvaluationContext, index int64) (value Value, ok bool, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			value = Value{}
			ok = false
			err = fmt.Errorf("list generator panic: %v", recovered)
		}
	}()
	value, ok, err = next(context, index)
	if err == nil && ok && !value.IsValid() {
		return Value{}, false, fmt.Errorf("list generator returned an invalid value at index %d", index)
	}
	return value, ok, err
}

type listViewData struct {
	source    Value
	start     int64
	step      int64
	length    int64
	transform *Value
}

func listViewValue(source Value, start, step, length int64, transform *Value) Value {
	view := &listViewData{source: source, start: start, step: step, length: length}
	if transform != nil {
		copied := *transform
		view.transform = &copied
		return Value{kind: KindList, listView: view}
	}

	// A view over another view can usually collapse into one coordinate
	// transform. Keep the innermost transform attached to the flattened view;
	// this preserves the order in which source elements are transformed.
	for source.listView != nil {
		inner := source.listView
		newStart := new(big.Int).Mul(big.NewInt(view.start), big.NewInt(inner.step))
		newStart.Add(newStart, big.NewInt(inner.start))
		newStep := new(big.Int).Mul(big.NewInt(view.step), big.NewInt(inner.step))
		if !newStart.IsInt64() || !newStep.IsInt64() {
			break
		}
		view.start = newStart.Int64()
		view.step = newStep.Int64()
		source = inner.source
		if inner.transform != nil {
			copied := *inner.transform
			view.transform = &copied
			break
		}
	}
	view.source = source
	return Value{kind: KindList, listView: view}
}

func lazyListValue(items []*Thunk) Value {
	return Value{kind: KindList, lazyList: append([]*Thunk{}, items...)}
}

func numericRangeValue(start *big.Int, length int64) Value {
	return numericRangeValueStep(start, big.NewInt(1), length)
}

func numericRangeValueStep(start, step *big.Int, length int64) Value {
	return Value{kind: KindList, listRange: &numericListRange{start: new(big.Int).Set(start), step: new(big.Int).Set(step), length: length}}
}

func lazyRecordValue(fields []LazyRecordField) Value {
	// Keep an allocated empty slice for empty records. A nil lazyFields slice
	// is the representation discriminator for records without lazy backing.
	copied := make([]LazyRecordField, len(fields))
	copy(copied, fields)
	indexByName := make(map[string]int, len(copied))
	for index, field := range copied {
		// Lazy record fields are independently addressable and may be replayed
		// by Join fallback for each candidate. Preserve only these producers;
		// ordinary transient thunks still release their evaluator after Force.
		field.Thunk.enableFreshReplay()
		if _, exists := indexByName[field.Name]; !exists {
			indexByName[field.Name] = index
		}
	}
	return Value{kind: KindRecord, lazyFields: copied, lazyRecordIndex: indexByName}
}

// FieldsWithContext forces record fields in declaration order.
// RecordFieldAtWithContext retrieves one ordered record field without
// materializing or forcing the remaining fields.
func (v Value) RecordFieldAtWithContext(index int64, context *EvaluationContext) (RecordField, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	if err := context.HostContext().Err(); err != nil {
		return RecordField{}, err
	}
	if v.kind == KindEmbeddedDocument {
		if v.embeddedDocument == nil || v.embeddedDocument.document == nil {
			return RecordField{}, ErrInvalidEmbeddedDocument
		}
		return v.embeddedDocument.document.exports.RecordFieldAtWithContext(index, context)
	}
	if v.kind != KindRecord {
		return RecordField{}, ErrTypeMismatch
	}
	if index < 0 {
		return RecordField{}, ErrListIndexOutOfRange
	}
	if v.lazyFields != nil {
		if index >= int64(len(v.lazyFields)) {
			return RecordField{}, ErrListIndexOutOfRange
		}
		field := v.lazyFields[index]
		field.Thunk.enableFreshReplay()
		value, err := field.Thunk.Force(context)
		if err != nil {
			return RecordField{}, err
		}
		return RecordField{Name: field.Name, Value: value}, nil
	}
	if index >= int64(len(v.record)) {
		return RecordField{}, ErrListIndexOutOfRange
	}
	return v.record[index], nil
}

// RecordFieldCount returns the number of fields without forcing lazy values.
func (v Value) RecordFieldCount() (int64, bool) {
	if v.kind == KindEmbeddedDocument {
		if v.embeddedDocument == nil || v.embeddedDocument.document == nil {
			return 0, false
		}
		return v.embeddedDocument.document.exports.RecordFieldCount()
	}
	if v.kind != KindRecord {
		return 0, false
	}
	if v.lazyFields != nil {
		return int64(len(v.lazyFields)), true
	}
	return int64(len(v.record)), true
}

// FieldsWithContext forces record fields in declaration order.
func (v Value) FieldsWithContext(context *EvaluationContext) ([]RecordField, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	if err := context.HostContext().Err(); err != nil {
		return nil, err
	}
	if v.kind == KindEmbeddedDocument {
		if v.embeddedDocument == nil || v.embeddedDocument.document == nil {
			return nil, ErrInvalidEmbeddedDocument
		}
		return v.embeddedDocument.document.exports.FieldsWithContext(context)
	}
	if v.kind != KindRecord {
		return nil, ErrTypeMismatch
	}
	if v.lazyFields == nil {
		return append([]RecordField(nil), v.record...), nil
	}
	fields := make([]RecordField, len(v.lazyFields))
	for i, field := range v.lazyFields {
		value, err := field.Thunk.Force(context)
		if err != nil {
			return nil, err
		}
		fields[i] = RecordField{Name: field.Name, Value: value}
	}
	return fields, nil
}

// FieldWithContext evaluates only the requested field of a record.
// fieldsWithContextCommitCallbackResults materializes lazy fields while
// retaining each successful field callback result if that callback cancels
// the consumer. Resumable operators can retry the remaining fields without
// repeating already completed user callbacks.
func (v Value) fieldsWithContextCommitCallbackResults(context *EvaluationContext) ([]RecordField, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	if err := context.HostContext().Err(); err != nil {
		return nil, fmt.Errorf("record field materialization context: %w", err)
	}
	if v.kind == KindEmbeddedDocument {
		if v.embeddedDocument == nil || v.embeddedDocument.document == nil {
			return nil, ErrInvalidEmbeddedDocument
		}
		fields, err := v.embeddedDocument.document.exports.fieldsWithContextCommitCallbackResults(context)
		if err != nil {
			return nil, fmt.Errorf("embedded document exports: %w", err)
		}
		return fields, nil
	}
	if v.kind != KindRecord {
		return nil, fmt.Errorf("cannot materialize record fields from value kind %d: %w", v.kind, ErrTypeMismatch)
	}
	if v.lazyFields == nil {
		return append([]RecordField(nil), v.record...), nil
	}
	fields := make([]RecordField, len(v.lazyFields))
	for i, field := range v.lazyFields {
		value, err := field.Thunk.ForceWithCallbackCompletion(context)
		if err != nil {
			return nil, fmt.Errorf("record field %q: %w", field.Name, err)
		}
		fields[i] = RecordField{Name: field.Name, Value: value}
	}
	return fields, nil
}

func (v Value) FieldWithContext(name string, context *EvaluationContext) (Value, bool, error) {
	return v.fieldWithContext(name, context, false)
}

// fieldWithFreshThunkContext forces one lazy record field through a fresh
// thunk memoization cell. The original record/thunk is left untouched. Join
// uses this only after classifying a key as candidate-local deferred work.
func (v Value) fieldWithFreshThunkContext(name string, context *EvaluationContext) (Value, bool, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	if err := context.HostContext().Err(); err != nil {
		return Value{}, false, err
	}
	if v.kind == KindEmbeddedDocument {
		if v.embeddedDocument == nil || v.embeddedDocument.document == nil {
			return Value{}, false, ErrInvalidEmbeddedDocument
		}
		return v.embeddedDocument.document.exports.fieldWithFreshThunkContext(name, context)
	}
	if v.kind != KindRecord || v.lazyFields == nil {
		return v.FieldWithContext(name, context)
	}
	if index, exists := v.lazyRecordIndex[name]; exists {
		field := v.lazyFields[index]
		field.Thunk.enableFreshReplay()
		var value Value
		var err error
		if context.postCancellationDeferred() {
			value, err = field.Thunk.ForceFreshWithCallbackCompletion(context)
		} else {
			value, err = field.Thunk.ForceFresh(context)
		}
		return value, true, err
	}
	if v.lazyRecordIndex == nil {
		for _, field := range v.lazyFields {
			if field.Name != name {
				continue
			}
			field.Thunk.enableFreshReplay()
			var value Value
			var err error
			if context.postCancellationDeferred() {
				value, err = field.Thunk.ForceFreshWithCallbackCompletion(context)
			} else {
				value, err = field.Thunk.ForceFresh(context)
			}
			return value, true, err
		}
	}
	return Value{}, false, nil
}

// fieldWithContextCommitCallbackResult is used by resumable iterators that
// retain a successfully evaluated field before returning post-callback cancel.
func (v Value) fieldWithContextCommitCallbackResult(name string, context *EvaluationContext) (Value, bool, error) {
	return v.fieldWithContext(name, context, true)
}

func (v Value) fieldWithContext(name string, context *EvaluationContext, commitCallbackResult bool) (Value, bool, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	if err := context.HostContext().Err(); err != nil {
		return Value{}, false, err
	}
	if v.kind == KindEmbeddedDocument {
		if v.embeddedDocument == nil || v.embeddedDocument.document == nil {
			return Value{}, false, ErrInvalidEmbeddedDocument
		}
		return v.embeddedDocument.document.exports.FieldWithContext(name, context)
	}
	if v.kind != KindRecord {
		return Value{}, false, ErrTypeMismatch
	}
	if v.lazyFields != nil {
		if index, exists := v.lazyRecordIndex[name]; exists {
			v.lazyFields[index].Thunk.enableFreshReplay()
			var value Value
			var err error
			if commitCallbackResult || context.postCancellationDeferred() {
				// A lazy field forced from inside a stateful callback is part
				// of that callback's completion boundary. Publish a successful
				// field value before the outer iterator observes cancellation,
				// so retrying the callback does not repeat completed work.
				value, err = v.lazyFields[index].Thunk.ForceWithCallbackCompletion(context)
			} else {
				value, err = v.lazyFields[index].Thunk.Force(context)
			}
			return value, true, err
		}
		if v.lazyRecordIndex == nil {
			for _, field := range v.lazyFields {
				if field.Name == name {
					field.Thunk.enableFreshReplay()
					var value Value
					var err error
					if commitCallbackResult || context.postCancellationDeferred() {
						value, err = field.Thunk.ForceWithCallbackCompletion(context)
					} else {
						value, err = field.Thunk.Force(context)
					}
					return value, true, err
				}
			}
		}
		return Value{}, false, nil
	}
	value, ok := v.Field(name)
	return value, ok, nil
}

// recordFieldsView returns the backing field slice of a materialized record
// without copying it. The view is read-only and must not escape into mutable
// caller-owned state. It is intended for same-package validators and builders
// that only inspect fields while the immutable Value remains alive.
func (v Value) recordFieldsView() ([]RecordField, bool) {
	if v.kind != KindRecord || v.lazyFields != nil {
		return nil, false
	}
	return v.record, true
}

func (v Value) Fields() ([]RecordField, bool) {
	if v.kind == KindEmbeddedDocument {
		if v.embeddedDocument == nil || v.embeddedDocument.document == nil {
			return nil, false
		}
		return v.embeddedDocument.document.exports.Fields()
	}
	if v.kind != KindRecord || v.lazyFields != nil {
		return nil, false
	}
	return append([]RecordField(nil), v.record...), true
}

func (v Value) Field(name string) (Value, bool) {
	if v.kind == KindEmbeddedDocument {
		if v.embeddedDocument == nil || v.embeddedDocument.document == nil {
			return Value{}, false
		}
		return v.embeddedDocument.document.exports.Field(name)
	}
	if v.kind != KindRecord || v.lazyFields != nil {
		return Value{}, false
	}
	if index, exists := v.recordIndex[name]; exists && index >= 0 && index < len(v.record) {
		return v.record[index].Value, true
	}
	if v.recordIndex == nil {
		for _, field := range v.record {
			if field.Name == name {
				return field.Value, true
			}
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

// GoString implements fmt.GoStringer so %#v does not expose internal runtime state.
// It deliberately shares String's non-evaluating diagnostic representation.
func (v Value) GoString() string { return v.String() }

// diagnosticMaterializationLimit caps how many elements String renders for a
// known-length composed list before falling back to a structural marker. Views,
// concatenations and zips already have their elements pinned by the caller, so
// showing them up to this bound costs no extra evaluation; generators, ranges
// and thunk-backed lists stay non-forcing regardless of size.
const diagnosticMaterializationLimit = 1000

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
		// String is a diagnostic formatter, not an evaluation operation.
		// Never force lazy elements or invoke a generator while formatting.
		if v.lazyList != nil {
			return fmt.Sprintf("<lazy-list:%d>", len(v.lazyList))
		}
		if v.listRange != nil {
			return fmt.Sprintf("<range-list:%d>", v.listRange.length)
		}
		if v.listGenerator != nil {
			// A records adapter walks a table through an independent iterator on
			// every request, so a bounded diagnostic snapshot can render it
			// without disturbing the adapter's committed cursor.
			if v.listGenerator.records != nil {
				if values, ok := v.listGenerator.records.diagnosticSnapshot(diagnosticMaterializationLimit); ok {
					items := make([]string, len(values))
					for index, item := range values {
						items[index] = item.String()
					}
					return "{" + strings.Join(items, ", ") + "}"
				}
			}
			return "<lazy-list:dynamic>"
		}
		if v.listView != nil || v.listConcat != nil || v.listZip != nil {
			length, known := v.ListLength()
			if !known {
				return "<lazy-list:dynamic>"
			}
			if length <= diagnosticMaterializationLimit {
				if values, err := v.ListWithContext(NewEvaluationContext()); err == nil && int64(len(values)) == length {
					items := make([]string, len(values))
					for index, item := range values {
						items[index] = item.String()
					}
					return "{" + strings.Join(items, ", ") + "}"
				}
			}
			return fmt.Sprintf("<lazy-list:%d>", length)
		}
		items := make([]string, len(v.list))
		for index, item := range v.list {
			items[index] = item.String()
		}
		return "{" + strings.Join(items, ", ") + "}"
	case KindRecord:
		if v.lazyFields != nil {
			return fmt.Sprintf("<lazy-record:%d>", len(v.lazyFields))
		}
		fields := make([]string, len(v.record))
		for index, field := range v.record {
			fields[index] = field.Name + " = " + field.Value.String()
		}
		return "[" + strings.Join(fields, ", ") + "]"
	case KindTemporal:
		if !v.temporal.IsValid() {
			return "<invalid-temporal>"
		}
		return v.temporal.String()
	case KindDuration:
		return v.duration.String()
	case KindEmbeddedDocument:
		if v.embeddedDocument == nil {
			return "<invalid-embedded-document>"
		}
		return "<embedded-document>"
	case KindFunction:
		return "<function>"
	case KindType:
		return "type " + v.typeInfo.String()
	case KindTable:
		if v.table == nil {
			return "<invalid-table>"
		}
		return fmt.Sprintf("<table:%d rows,%d columns>", len(v.table.rows), len(v.table.columns))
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
