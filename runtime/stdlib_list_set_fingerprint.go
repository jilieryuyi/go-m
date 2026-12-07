package runtime

import (
	"math/big"
	"sort"
	"strconv"
	"strings"
	"unsafe"
)

// eagerCompositeFingerprint encodes only eager containers and scalar values.
// It is exact (not a probabilistic hash), canonicalizes Records according to
// M equality, and never forces lazy members. Unsupported values use structural equality.
const distinctFingerprintRecordFieldScratchBytes int64 = int64(unsafe.Sizeof(RecordField{}))


// rationalFingerprintStringUpperBound estimates the decimal bytes needed by
// RatString without materializing that string. 30103/100000 is a strict
// upper approximation of log10(2), so the result safely bounds each integer.
func rationalFingerprintStringUpperBound(value *big.Rat) (int64, bool) {
	if value == nil {
		return 0, false
	}
	digits := func(bits int) (int64, bool) {
		if bits <= 0 {
			return 1, true
		}
		const scale int64 = 100000
		const log10TwoUpper int64 = 30103
		bitCount := int64(bits)
		if bitCount > (int64(^uint64(0)>>1)-scale+1)/log10TwoUpper {
			return 0, false
		}
		return (bitCount*log10TwoUpper + scale - 1) / scale, true
	}
	numeratorDigits, ok := digits(value.Num().BitLen())
	if !ok {
		return 0, false
	}
	if value.Sign() < 0 {
		numeratorDigits++
	}
	denominator := value.Denom()
	if value.IsInt() {
		return numeratorDigits, true
	}
	denominatorDigits, ok := digits(denominator.BitLen())
	if !ok || numeratorDigits > int64(^uint64(0)>>1)-1-denominatorDigits {
		return 0, false
	}
	return numeratorDigits + 1 + denominatorDigits, true
}

func eagerCompositeFingerprint(value Value) (string, bool) {
	fingerprint, ok, _ := eagerCompositeFingerprintWithContext(value, nil)
	return fingerprint, ok
}

// eagerCompositeFingerprintWithContext builds the same exact encoding while
// checking cancellation during traversal and reserving its row cost atomically.
// Unsupported lazy values do not consume rows because they use structural equality.
func eagerCompositeFingerprintWithContext(value Value, context *EvaluationContext) (string, bool, error) {
	// Account for the initial scratch buffer before allocating it. The final
	// fingerprint is separately charged when it becomes a persistent index key.
	if context != nil {
		if err := context.consumeBytes(128); err != nil {
			return "", false, err
		}
	}
	var encoded strings.Builder
	encoded.Grow(128)
	var appendValue func(Value, int) bool
	var fingerprintErr error
	var visitedRows int64

	appendLength := func(n int) {
		var digits [20]byte
		encoded.Write(strconv.AppendInt(digits[:0], int64(n), 10))
		encoded.WriteByte(':')
	}
	appendString := func(value string) {
		appendLength(len(value))
		encoded.WriteString(value)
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

		encoded.WriteByte(byte(current.Kind()))
		switch current.Kind() {
		case KindInvalid, KindNull:
			return true
		case KindLogical:
			if current.logical {
				encoded.WriteByte('1')
			} else {
				encoded.WriteByte('0')
			}
			return true
		case KindNumber:
			if current.number == nil {
				return false
			}
			// RatString materializes a temporary decimal string before the
			// builder copies it. Reserve its bounded size before formatting.
			if context != nil {
				size, ok := rationalFingerprintStringUpperBound(current.number)
				if !ok {
					fingerprintErr = ErrEvaluationByteLimit
					return false
				}
				// RatString may hold numerator and denominator strings while
				// constructing the combined result. Charge both components and
				// the final string for non-integer rationals.
				if !current.number.IsInt() {
					if size > int64(^uint64(0)>>1)/2 {
						fingerprintErr = ErrEvaluationByteLimit
						return false
					}
					size *= 2
				}
				if err := context.consumeBytes(size); err != nil {
					fingerprintErr = err
					return false
				}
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
			// M record equality is field-name based and ignores declaration
			// order. Canonicalize a shallow copy so equal records share keys
			// without mutating the immutable-by-convention Value.
			// Sorting needs a shallow field slice. Reserve its backing storage before
			// copying so large Records cannot bypass the evaluation byte limit.
			if context != nil && len(current.record) > 0 {
				count := int64(len(current.record))
				if count > int64(^uint64(0)>>1)/distinctFingerprintRecordFieldScratchBytes {
					fingerprintErr = ErrEvaluationByteLimit
					return false
				}
				if err := context.consumeBytes(count * distinctFingerprintRecordFieldScratchBytes); err != nil {
					fingerprintErr = err
					return false
				}
			}
			fields := append([]RecordField(nil), current.record...)
			sort.Slice(fields, func(i, j int) bool {
				return fields[i].Name < fields[j].Name
			})
			appendLength(len(fields))
			for _, field := range fields {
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
	return encoded.String(), true, nil
}
