package runtime

import (
	"fmt"
	"strings"
)

// listRankedValue keeps each source item beside its precomputed sort key.
// The original index is retained for diagnostics; stable ordering itself is
// provided by sort.SliceStable.
type listRankedValue struct {
	item  Value
	key   Value
	index int64
}

// compareSortableValues implements the default scalar ordering shared by
// List.Sort and Table.Sort. M ordering is homogeneous: null sorts before every
// supported scalar type, while non-null values must have the same kind.
func compareSortableValues(left, right Value) (int, error) {
	if left.Kind() == KindNull {
		if right.Kind() == KindNull {
			return 0, nil
		}
		return -1, nil
	}
	if right.Kind() == KindNull {
		return 1, nil
	}
	if left.Kind() != right.Kind() {
		return 0, fmt.Errorf("%w: values of types %s and %s are not comparable", ErrTypeMismatch, sortValueTypeName(left), sortValueTypeName(right))
	}

	switch left.Kind() {
	case KindLogical:
		l, _ := left.Logical()
		r, _ := right.Logical()
		if l == r {
			return 0, nil
		}
		if !l {
			return -1, nil
		}
		return 1, nil
	case KindNumber:
		l, _ := left.Number()
		r, _ := right.Number()
		return l.Cmp(r), nil
	case KindText:
		l, _ := left.Text()
		r, _ := right.Text()
		return strings.Compare(l, r), nil
	case KindTemporal:
		l, _ := left.Temporal()
		r, _ := right.Temporal()
		if l.Kind() != r.Kind() { return 0, fmt.Errorf("%w: temporal domains %d and %d are not comparable", ErrTypeMismatch, l.Kind(), r.Kind()) }
		lt, _ := l.Time()
		rt, _ := r.Time()
		if l.Kind() == TemporalDateTimeZone { return lt.UTC().Compare(rt.UTC()), nil }
		if lt.Before(rt) { return -1, nil }
		if lt.After(rt) { return 1, nil }
		return 0, nil
	case KindDuration:
		l, _ := left.Duration(); r, _ := right.Duration(); ls, _ := l.Seconds(); rs, _ := r.Seconds(); return ls.Cmp(rs), nil

	default:
		return 0, fmt.Errorf("%w: values of type %s do not support default ordering", ErrTypeMismatch, sortValueTypeName(left))
	}
}

func sortValueTypeName(value Value) string {
	switch value.Kind() {
	case KindInvalid:
		return "invalid"
	case KindNull:
		return "null"
	case KindLogical:
		return "logical"
	case KindNumber:
		return "number"
	case KindText:
		return "text"
	case KindDuration:
		return "duration"
	case KindTemporal:
		t, _ := value.Temporal()
		switch t.Kind() { case TemporalDate: return "date"; case TemporalTime: return "time"; case TemporalDateTime: return "datetime"; case TemporalDateTimeZone: return "datetimezone" }
		return "temporal"
	case KindList:
		return "list"
	case KindRecord, KindEmbeddedDocument:
		return "record"
	case KindFunction:
		return "function"
	case KindType:
		return "type"
	case KindError:
		return "error"
	case KindTable:
		return "table"
	default:
		return fmt.Sprintf("kind(%d)", value.Kind())
	}
}

func compareListRankedValues(left, right listRankedValue, operation string) (int, error) {
	comparison, err := compareSortableValues(left.key, right.key)
	if err != nil {
		return 0, fmt.Errorf("%s items %d and %d: %w", operation, left.index, right.index, err)
	}
	return comparison, nil
}

// comparisonResultSign validates a custom three-way comparer result. The
// runtime contract is deliberately strict: only the integer values -1, 0,
// and 1 are accepted, rather than silently normalizing arbitrary numbers.
func comparisonResultSign(value Value, operation string) (int, error) {
	number, ok := value.Number()
	if !ok {
		return 0, fmt.Errorf("%s comparer must return an integer -1, 0, or 1: %w", operation, ErrTypeMismatch)
	}
	if !number.IsInt() {
		return 0, fmt.Errorf("%s comparer must return an integer -1, 0, or 1", operation)
	}
	switch number.RatString() {
	case "-1":
		return -1, nil
	case "0":
		return 0, nil
	case "1":
		return 1, nil
	default:
		return 0, fmt.Errorf("%s comparer must return -1, 0, or 1; got %s", operation, number.RatString())
	}
}
