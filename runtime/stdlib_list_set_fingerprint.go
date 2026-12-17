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

type recordFingerprintFields []RecordField

func (fields recordFingerprintFields) Len() int           { return len(fields) }
func (fields recordFingerprintFields) Less(i, j int) bool { return fields[i].Name < fields[j].Name }
func (fields recordFingerprintFields) Swap(i, j int)      { fields[i], fields[j] = fields[j], fields[i] }

func recordFingerprintFieldsAreSorted(fields []RecordField) bool {
	for index := 1; index < len(fields); index++ {
		if fields[index].Name < fields[index-1].Name {
			return false
		}
	}
	return true
}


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

// eagerCompositeFingerprintQuery builds a fingerprint for query values that
// can be encoded eagerly. Lazy composites are recognized before reserving the
// temporary encoder so structural lookups do not charge unused scratch.
func eagerCompositeFingerprintQuery(value Value, context *EvaluationContext) (string, bool, error) {
	switch value.Kind() {
	case KindList:
		if value.lazyList != nil || value.listRange != nil || value.listView != nil ||
			value.listConcat != nil || value.listZip != nil || value.listGenerator != nil {
			return "", false, nil
		}
	case KindRecord:
		if value.lazyFields != nil {
			return "", false, nil
		}
	}
	return eagerCompositeFingerprintWithContext(value, context)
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
	reservedCapacity := int64(128)

	// strings.Builder grows its backing array when the next write exceeds
	// capacity. Reserve a conservative growth allowance before asking it to
	// allocate so large eager values cannot bypass the evaluation byte limit.
	ensureScratch := func(additional int) bool {
		if additional < 0 || additional > int(^uint(0)>>1)-encoded.Len() {
			fingerprintErr = ErrEvaluationByteLimit
			return false
		}
		if context == nil {
			return true
		}
		required := int64(encoded.Len()) + int64(additional)
		if required <= reservedCapacity {
			return true
		}
		maxInt64 := int64(^uint64(0) >> 1)
		if reservedCapacity > (maxInt64-int64(additional))/2 {
			fingerprintErr = ErrEvaluationByteLimit
			return false
		}
		nextCapacity := reservedCapacity*2 + int64(additional)
		if nextCapacity > int64(^uint(0)>>1) {
			fingerprintErr = ErrEvaluationByteLimit
			return false
		}
		if err := context.consumeBytes(nextCapacity - reservedCapacity); err != nil {
			fingerprintErr = err
			return false
		}
		encoded.Grow(additional)
		reservedCapacity = nextCapacity
		return true
	}
	writeByte := func(value byte) bool {
		if !ensureScratch(1) {
			return false
		}
		encoded.WriteByte(value)
		return true
	}
	writeString := func(value string) bool {
		if !ensureScratch(len(value)) {
			return false
		}
		encoded.WriteString(value)
		return true
	}
	appendLength := func(n int) bool {
		var digits [20]byte
		encodedLength := strconv.AppendInt(digits[:0], int64(n), 10)
		if !ensureScratch(len(encodedLength) + 1) {
			return false
		}
		encoded.Write(encodedLength)
		encoded.WriteByte(':')
		return true
	}
	appendString := func(value string) bool {
		if !appendLength(len(value)) {
			return false
		}
		return writeString(value)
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

		if !writeByte(byte(current.Kind())) {
			return false
		}
		switch current.Kind() {
		case KindInvalid, KindNull:
			return true
		case KindLogical:
			if current.logical {
				return writeByte('1')
			}
			return writeByte('0')
		case KindNumber:
			if current.number == nil {
				return false
			}
			// RatString materializes a temporary decimal string before the
			// builder copies it. Reserve its bounded size before formatting.
			if context != nil {
				size, ok := rationalFingerprintStringUpperBound(current.number)
				if !ok || size > int64(^uint(0)>>1)-21 {
					fingerprintErr = ErrEvaluationByteLimit
					return false
				}
				// Reserve encoder growth before RatString materializes its
				// temporary output. The extra 21 bytes cover the encoded length
				// prefix (up to 20 decimal digits plus the separator).
				if !ensureScratch(int(size) + 21) {
					return false
				}
				// RatString may hold numerator and denominator strings while
				// constructing the combined result. Charge both components and
				// the final string for non-integer rationals; integers format
				// directly without a temporary string allocation.
				if !current.number.IsInt() {
					if size > int64(^uint64(0)>>1)/2 {
						fingerprintErr = ErrEvaluationByteLimit
						return false
					}
					if err := context.consumeBytes(size * 2); err != nil {
						fingerprintErr = err
						return false
					}
				}
			}
			return appendString(current.number.RatString())
		case KindText:
			return appendString(current.text)
		case KindList:
			if current.lazyList != nil || current.listRange != nil || current.listView != nil ||
				current.listConcat != nil || current.listZip != nil || current.listGenerator != nil {
				return false
			}
			if !appendLength(len(current.list)) {
				return false
			}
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
			fields := current.record
			needsSort := !recordFingerprintFieldsAreSorted(fields)
			needsScratch := needsSort
			if !needsScratch {
				// Records with nested composites may still require scratch while
				// canonicalizing nested fields; reserve conservatively.
				for _, field := range fields {
					if field.Value.Kind() == KindList || field.Value.Kind() == KindRecord {
						needsScratch = true
						break
					}
				}
			}
			if needsScratch {
				// The common canonical scalar case needs no sorting copy. For an
				// out-of-order or nested Record, reserve scratch before making the
				// shallow copy so the byte limit still covers the allocation.
				if context != nil && len(fields) > 0 {
					count := int64(len(fields))
					if count > int64(^uint64(0)>>1)/distinctFingerprintRecordFieldScratchBytes {
						fingerprintErr = ErrEvaluationByteLimit
						return false
					}
					if err := context.consumeBytes(count * distinctFingerprintRecordFieldScratchBytes); err != nil {
						fingerprintErr = err
						return false
					}
				}
				if needsSort {
					fields = append([]RecordField(nil), fields...)
					sort.Sort(recordFingerprintFields(fields))
				}
			}
			if !appendLength(len(fields)) {
				return false
			}
			for _, field := range fields {
				if !appendString(field.Name) || !appendValue(field.Value, depth+1) {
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
