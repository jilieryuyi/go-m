package runtime

import "strconv"

// eagerCompositeFingerprint encodes only eager containers and scalar values.
// It is exact (not a probabilistic hash), preserves M equality's field order,
// and never forces lazy members. Unsupported values use structural equality.
func eagerCompositeFingerprint(value Value) (string, bool) {
	fingerprint, ok, _ := eagerCompositeFingerprintWithContext(value, nil)
	return fingerprint, ok
}

// eagerCompositeFingerprintWithContext builds the same exact encoding while
// checking cancellation during traversal and reserving its row cost atomically.
// Unsupported lazy values do not consume rows because they use structural equality.
func eagerCompositeFingerprintWithContext(value Value, context *EvaluationContext) (string, bool, error) {
	encoded := make([]byte, 0, 128)
	var appendValue func(Value, int) bool
	var fingerprintErr error
	var visitedRows int64

	appendLength := func(n int) {
		encoded = strconv.AppendInt(encoded, int64(n), 10)
		encoded = append(encoded, ':')
	}
	appendString := func(value string) {
		appendLength(len(value))
		encoded = append(encoded, value...)
	}

	appendValue = func(current Value, depth int) bool {
		if depth > maxValueEqualityDepth {
			return false
		}
		visitedRows++
		if context != nil {
			if err := context.HostContext().Err(); err != nil {
				fingerprintErr = err
				return false
			}
		}

		encoded = append(encoded, byte(current.Kind()))
		switch current.Kind() {
		case KindInvalid, KindNull:
			return true
		case KindLogical:
			if current.logical {
				encoded = append(encoded, '1')
			} else {
				encoded = append(encoded, '0')
			}
			return true
		case KindNumber:
			if current.number == nil {
				return false
			}
			appendString(current.number.RatString())
			return true
		case KindText:
			appendString(current.text)
			return true
		case KindList:
			if current.lazyList != nil || current.listRange != nil || current.listView != nil ||
				current.listConcat != nil || current.listZip != nil || current.listGenerator != nil {
				return false
			}
			appendLength(len(current.list))
			for _, item := range current.list {
				if !appendValue(item, depth+1) {
					return false
				}
			}
			return true
		case KindRecord:
			if current.lazyFields != nil {
				return false
			}
			appendLength(len(current.record))
			for _, field := range current.record {
				appendString(field.Name)
				if !appendValue(field.Value, depth+1) {
					return false
				}
			}
			return true
		default:
			return false
		}
	}

	if !appendValue(value, 0) {
		if fingerprintErr != nil {
			return "", false, fingerprintErr
		}
		return "", false, nil
	}
	if context != nil {
		if err := context.consumeRows(visitedRows); err != nil {
			return "", false, err
		}
	}
	return string(encoded), true, nil
}
