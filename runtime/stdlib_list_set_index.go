package runtime

import "fmt"

type listValueKey struct {
	kind Kind
	text string
}

type listValueSet struct {
	scalars               map[listValueKey]struct{}
	composites            []Value
	lazyComposites        []Value
	fingerprinted         map[string]struct{}
	stats                 listValueSetStats
}

type listValueSetStats struct {
	ScalarLookups         uint64
	CompositeComparisons uint64
	ScalarHits            uint64
	CompositeHits         uint64
	FingerprintLookups    uint64
	FingerprintHits       uint64
}

func scalarListValueKey(value Value) (listValueKey, bool) {
	switch value.Kind() {
	case KindInvalid, KindNull:
		return listValueKey{kind: value.Kind()}, true
	case KindLogical:
		if value.logical {
			return listValueKey{kind: KindLogical, text: "true"}, true
		}
		return listValueKey{kind: KindLogical, text: "false"}, true
	case KindNumber:
		if value.number == nil {
			return listValueKey{}, false
		}
		return listValueKey{kind: KindNumber, text: value.number.RatString()}, true
	case KindText:
		return listValueKey{kind: KindText, text: value.text}, true
	default:
		return listValueKey{}, false
	}
}

func (set *listValueSet) add(value Value) {
	var fingerprint string
	fingerprintOK := false
	if value.Kind() == KindList || value.Kind() == KindRecord {
		fingerprint, fingerprintOK = eagerCompositeFingerprint(value)
	}
	set.addWithFingerprint(value, fingerprint, fingerprintOK)
}

func (set *listValueSet) addWithFingerprint(value Value, fingerprint string, fingerprintOK bool) {
	if key, ok := scalarListValueKey(value); ok {
		if set.scalars == nil {
			set.scalars = make(map[listValueKey]struct{})
		}
		set.scalars[key] = struct{}{}
		return
	}
	if value.Kind() != KindList && value.Kind() != KindRecord {
		return
	}
	if !fingerprintOK {
		fingerprint = ""
	}
	set.composites = append(set.composites, value)
	if fingerprint == "" {
		set.lazyComposites = append(set.lazyComposites, value)
	}
	if fingerprint != "" {
		if set.fingerprinted == nil {
			set.fingerprinted = make(map[string]struct{})
		}
		set.fingerprinted[fingerprint] = struct{}{}
	}
}

func (set *listValueSet) contains(value Value, context *EvaluationContext, cursor *int) (bool, error) {
	found, _, _, err := set.containsWithFingerprint(value, context, cursor)
	return found, err
}

func (set *listValueSet) containsWithFingerprint(value Value, context *EvaluationContext, cursor *int) (bool, string, bool, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	// Scalar map lookups must observe the same cancellation boundary as
	// composite fingerprinting and structural equality.
	if err := context.HostContext().Err(); err != nil {
		return false, "", false, err
	}
	if key, ok := scalarListValueKey(value); ok {
		set.stats.ScalarLookups++
		_, found := set.scalars[key]
		if found {
			set.stats.ScalarHits++
		}
		return found, "", false, nil
	}
	if value.Kind() != KindList && value.Kind() != KindRecord {
		return false, "", false, nil
	}
	if cursor == nil {
		local := 0
		cursor = &local
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	queryFingerprint, queryIsEager, err := eagerCompositeFingerprintWithContext(value, context)
	if err != nil {
		return false, "", false, err
	}
	if queryIsEager {
		set.stats.FingerprintLookups++
		if _, found := set.fingerprinted[queryFingerprint]; found {
			set.stats.FingerprintHits++
			set.stats.CompositeHits++
			return true, queryFingerprint, true, nil
		}
	}
	candidates := set.composites
	if queryIsEager {
		candidates = set.lazyComposites
	}
	for *cursor < len(candidates) {
		index := *cursor
		set.stats.CompositeComparisons++
		equal, err := valuesEqualWithContext(value, candidates[index], context)
		if err != nil {
			return false, queryFingerprint, queryIsEager, err
		}
		(*cursor)++
		if equal {
			set.stats.CompositeHits++
			return true, queryFingerprint, queryIsEager, nil
		}
	}
	return false, queryFingerprint, queryIsEager, nil
}

func (set *listValueSet) addWithContext(value Value, context *EvaluationContext, operation string) error {
	cursor := 0
	return set.addWithContextCursor(value, context, operation, &cursor)
}

func (set *listValueSet) addWithContextCursor(value Value, context *EvaluationContext, operation string, cursor *int) error {
	if context == nil {
		context = NewEvaluationContext()
	}
	if cursor == nil {
		local := 0
		cursor = &local
	}
	found, fingerprint, fingerprintOK, err := set.containsWithFingerprint(value, context, cursor)
	if err != nil {
		return fmt.Errorf("%s index duplicate check: %w", operation, err)
	}
	if found {
		return nil
	}

	const (
		scalarEntryOverhead      int64 = 64
		compositeEntryBytes      int64 = 24
		fingerprintEntryOverhead int64 = 64
	)
	var bytes int64
	if key, ok := scalarListValueKey(value); ok {
		if int64(len(key.text)) > int64(^uint64(0)>>1)-scalarEntryOverhead {
			return fmt.Errorf("%s index entry size overflow", operation)
		}
		bytes = scalarEntryOverhead + int64(len(key.text))
	} else if value.Kind() == KindList || value.Kind() == KindRecord {
		bytes = compositeEntryBytes
		if fingerprintOK {
			if fingerprintEntryOverhead > int64(^uint64(0)>>1)-bytes {
				return fmt.Errorf("%s index entry size overflow", operation)
			}
			bytes += fingerprintEntryOverhead
			if int64(len(fingerprint)) > int64(^uint64(0)>>1)-bytes {
				return fmt.Errorf("%s index entry size overflow", operation)
			}
			bytes += int64(len(fingerprint))
		}
	} else {
		return nil
	}
	if err := context.consumeBytes(bytes); err != nil {
		return fmt.Errorf("%s index: %w", operation, err)
	}
	set.addWithFingerprint(value, fingerprint, fingerprintOK)
	return nil
}
