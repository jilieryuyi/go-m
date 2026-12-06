package runtime

import "fmt"

// listValueSet indexes value kinds whose equality is cheap, immutable and
// context-free. Lists and records deliberately remain in a structural fallback
// slice because comparing them may force lazy values and return retryable errors.
type listValueKey struct {
	kind Kind
	text string
}

type listValueSet struct {
	scalars    map[listValueKey]struct{}
	composites []Value
	stats      listValueSetStats
}

// listValueSetStats records the work performed by the membership index. It is
// intentionally local to one set so tests and benchmarks can inspect algorithm
// costs without global counters or cross-evaluation contention.
type listValueSetStats struct {
	ScalarLookups       uint64
	CompositeComparisons uint64
	ScalarHits          uint64
	CompositeHits       uint64
}

func scalarListValueKey(value Value) (listValueKey, bool) {
	switch value.Kind() {
	case KindInvalid, KindNull:
		return listValueKey{kind: value.Kind()}, true
	case KindLogical:
		logical, _ := value.Logical()
		if logical {
			return listValueKey{kind: KindLogical, text: "true"}, true
		}
		return listValueKey{kind: KindLogical, text: "false"}, true
	case KindNumber:
		number, _ := value.Number()
		return listValueKey{kind: KindNumber, text: number.RatString()}, true
	case KindText:
		text, _ := value.Text()
		return listValueKey{kind: KindText, text: text}, true
	default:
		return listValueKey{}, false
	}
}

func (set *listValueSet) add(value Value) {
	if key, ok := scalarListValueKey(value); ok {
		if set.scalars == nil {
			set.scalars = make(map[listValueKey]struct{})
		}
		set.scalars[key] = struct{}{}
		return
	}
	if value.Kind() == KindList || value.Kind() == KindRecord {
		set.composites = append(set.composites, value)
	}
}

// contains checks indexed scalar values in O(1), then performs structural
// comparisons. cursor is advanced only after a successful comparison so a
// transient nested-list/record failure can be retried at the same pair.
func (set *listValueSet) contains(value Value, context *EvaluationContext, cursor *int) (bool, error) {
	if key, ok := scalarListValueKey(value); ok {
		set.stats.ScalarLookups++
		_, found := set.scalars[key]
		if found {
			set.stats.ScalarHits++
		}
		return found, nil
	}
	if value.Kind() != KindList && value.Kind() != KindRecord {
		return false, nil
	}
	for *cursor < len(set.composites) {
		set.stats.CompositeComparisons++
		equal, err := valuesEqualWithContext(value, set.composites[*cursor], context)
		if err != nil {
			return false, err
		}
		(*cursor)++
		if equal {
			set.stats.CompositeHits++
			return true, nil
		}
	}
	return false, nil
}

// addWithContext reserves retained index storage before publishing an entry.
// Scalar estimates include map bookkeeping and key bytes; composite values
// are already snapshotted by callers, so only their retained slot is charged.
func (set *listValueSet) addWithContext(value Value, context *EvaluationContext, operation string) error {
	cursor := 0
	return set.addWithContextCursor(value, context, operation, &cursor)
}

// addWithContextCursor exposes the structural duplicate-comparison cursor so
// resumable builders can continue at the first comparison that did not finish.
func (set *listValueSet) addWithContextCursor(value Value, context *EvaluationContext, operation string, cursor *int) error {
	if context == nil {
		context = NewEvaluationContext()
	}
	if cursor == nil {
		local := 0
		cursor = &local
	}

	// Index insertion is idempotent. Membership inputs can contain repeated
	// values, so retained storage must be charged only for a new entry.
	found, err := set.contains(value, context, cursor)
	if err != nil {
		return fmt.Errorf("%s index duplicate check: %w", operation, err)
	}
	if found {
		return nil
	}

	const scalarEntryOverhead int64 = 64
	const compositeEntryBytes int64 = 24
	var bytes int64
	if key, ok := scalarListValueKey(value); ok {
		if int64(len(key.text)) > int64(^uint64(0)>>1)-scalarEntryOverhead {
			return fmt.Errorf("%s index entry size overflow", operation)
		}
		bytes = scalarEntryOverhead + int64(len(key.text))
	} else if value.Kind() == KindList || value.Kind() == KindRecord {
		bytes = compositeEntryBytes
	} else {
		return nil
	}
	if err := context.consumeBytes(bytes); err != nil {
		return fmt.Errorf("%s index: %w", operation, err)
	}
	set.add(value)
	return nil
}
