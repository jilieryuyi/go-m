package runtime

import (
	"fmt"
	"math/big"
)

// CountRowsAccumulator counts every row in a group, including rows whose
// non-key fields contain null. It implements the common Table.RowCount(_)
// aggregation without retaining subgroup rows.
type CountRowsAccumulator struct { count int64 }

func NewCountRowsAccumulator() TableAccumulator { return &CountRowsAccumulator{} }

func (a *CountRowsAccumulator) Add(_ Value, _ *EvaluationContext) error {
	if a.count == int64(^uint64(0)>>1) { return fmt.Errorf("row count overflow") }
	a.count++
	return nil
}

func (a *CountRowsAccumulator) Result(_ *EvaluationContext) (Value, error) {
	return NumberFromInt64(a.count), nil
}

// SumColumnAccumulator incrementally sums a numeric column. Null values are
// ignored; an empty or all-null input produces null, matching List.Sum's
// empty-numeric-input behavior. Numbers remain exact rational values.
type SumColumnAccumulator struct {
	Column string
	sum *big.Rat
	hasValue bool
}

func NewSumColumnAccumulator(column string) *SumColumnAccumulator {
	return &SumColumnAccumulator{Column:column, sum:new(big.Rat)}
}

func (a *SumColumnAccumulator) Add(row Value, context *EvaluationContext) error {
	if a.Column == "" { return fmt.Errorf("sum column must not be empty") }
	value, found, err := row.FieldWithContext(a.Column, context)
	if err != nil { return err }
	if !found { return fmt.Errorf("sum row is missing column %q", a.Column) }
	if value.Kind() == KindNull { return nil }
	number, ok := value.Number()
	if !ok { return fmt.Errorf("sum column %q: %w: expected number or null, got %v", a.Column, ErrTypeMismatch, value.Kind()) }
	a.sum.Add(a.sum, number)
	a.hasValue = true
	return nil
}

func (a *SumColumnAccumulator) RetainedBytes() int64 {
	if !a.hasValue { return 0 }
	return rationalRetainedBytes(a.sum)
}

func (a *SumColumnAccumulator) Result(_ *EvaluationContext) (Value, error) {
	if !a.hasValue { return NullValue(), nil }
	return NumberValue(a.sum), nil
}

// MinNumberColumnAccumulator returns the smallest non-null numeric value.
// Empty and all-null groups produce null.
type MinNumberColumnAccumulator struct {
	Column string
	value *big.Rat
}

func NewMinNumberColumnAccumulator(column string) *MinNumberColumnAccumulator {
	return &MinNumberColumnAccumulator{Column:column}
}

func (a *MinNumberColumnAccumulator) Add(row Value, context *EvaluationContext) error {
	if a.Column == "" { return fmt.Errorf("min column must not be empty") }
	value, found, err := row.FieldWithContext(a.Column, context)
	if err != nil { return err }
	if !found { return fmt.Errorf("min row is missing column %q", a.Column) }
	if value.Kind() == KindNull { return nil }
	number, ok := value.Number()
	if !ok { return fmt.Errorf("min column %q: %w: expected number or null, got %v", a.Column, ErrTypeMismatch, value.Kind()) }
	if a.value == nil || number.Cmp(a.value) < 0 { a.value = number }
	return nil
}

func (a *MinNumberColumnAccumulator) RetainedBytes() int64 { return rationalRetainedBytes(a.value) }

func (a *MinNumberColumnAccumulator) Result(_ *EvaluationContext) (Value, error) {
	if a.value == nil { return NullValue(), nil }
	return NumberValue(a.value), nil
}

// MaxNumberColumnAccumulator returns the largest non-null numeric value.
// Empty and all-null groups produce null.
type MaxNumberColumnAccumulator struct {
	Column string
	value *big.Rat
}

func NewMaxNumberColumnAccumulator(column string) *MaxNumberColumnAccumulator {
	return &MaxNumberColumnAccumulator{Column:column}
}

func (a *MaxNumberColumnAccumulator) Add(row Value, context *EvaluationContext) error {
	if a.Column == "" { return fmt.Errorf("max column must not be empty") }
	value, found, err := row.FieldWithContext(a.Column, context)
	if err != nil { return err }
	if !found { return fmt.Errorf("max row is missing column %q", a.Column) }
	if value.Kind() == KindNull { return nil }
	number, ok := value.Number()
	if !ok { return fmt.Errorf("max column %q: %w: expected number or null, got %v", a.Column, ErrTypeMismatch, value.Kind()) }
	if a.value == nil || number.Cmp(a.value) > 0 { a.value = number }
	return nil
}

func (a *MaxNumberColumnAccumulator) RetainedBytes() int64 { return rationalRetainedBytes(a.value) }

func (a *MaxNumberColumnAccumulator) Result(_ *EvaluationContext) (Value, error) {
	if a.value == nil { return NullValue(), nil }
	return NumberValue(a.value), nil
}


// rationalRetainedBytes estimates the backing storage for an exact rational's
// numerator and denominator, plus a fixed header allowance.
func rationalRetainedBytes(value *big.Rat) int64 {
	if value == nil { return 0 }
	numerator := int64((value.Num().BitLen()+7)/8)
	denominator := int64((value.Denom().BitLen()+7)/8)
	return 32 + numerator + denominator
}


// CountNonNullColumnAccumulator counts non-null values in a column. Missing
// fields are errors, while explicit nulls are ignored.
type CountNonNullColumnAccumulator struct {
	Column string
	count int64
}

func NewCountNonNullColumnAccumulator(column string) *CountNonNullColumnAccumulator {
	return &CountNonNullColumnAccumulator{Column: column}
}

func (a *CountNonNullColumnAccumulator) Add(row Value, context *EvaluationContext) error {
	if a.Column == "" { return fmt.Errorf("count column must not be empty") }
	value, found, err := row.FieldWithContext(a.Column, context)
	if err != nil { return err }
	if !found { return fmt.Errorf("count row is missing column %q", a.Column) }
	if value.Kind() == KindNull { return nil }
	if a.count == int64(^uint64(0)>>1) { return fmt.Errorf("non-null count overflow") }
	a.count++
	return nil
}

func (a *CountNonNullColumnAccumulator) Result(_ *EvaluationContext) (Value, error) {
	return NumberFromInt64(a.count), nil
}

// AverageColumnAccumulator computes an exact arithmetic mean. Null values are
// ignored; empty and all-null groups produce null.
type AverageColumnAccumulator struct {
	Column string
	sum *big.Rat
	count int64
}

func NewAverageColumnAccumulator(column string) *AverageColumnAccumulator {
	return &AverageColumnAccumulator{Column: column, sum: new(big.Rat)}
}

func (a *AverageColumnAccumulator) Add(row Value, context *EvaluationContext) error {
	if a.Column == "" { return fmt.Errorf("average column must not be empty") }
	value, found, err := row.FieldWithContext(a.Column, context)
	if err != nil { return err }
	if !found { return fmt.Errorf("average row is missing column %q", a.Column) }
	if value.Kind() == KindNull { return nil }
	number, ok := value.Number()
	if !ok { return fmt.Errorf("average column %q: %w: expected number or null, got %v", a.Column, ErrTypeMismatch, value.Kind()) }
	if a.count == int64(^uint64(0)>>1) { return fmt.Errorf("average count overflow") }
	a.sum.Add(a.sum, number)
	a.count++
	return nil
}

func (a *AverageColumnAccumulator) RetainedBytes() int64 {
	if a.count == 0 { return 0 }
	return rationalRetainedBytes(a.sum) + 8
}

func (a *AverageColumnAccumulator) Result(_ *EvaluationContext) (Value, error) {
	if a.count == 0 { return NullValue(), nil }
	return NumberValue(new(big.Rat).Quo(a.sum, new(big.Rat).SetInt64(a.count))), nil
}


// CountDistinctColumnAccumulator counts distinct values in a column using M
// equality semantics. Null is a value for distinctness and is counted once.
// The implementation deliberately uses equality rather than Go comparability:
// M values may be composite or require evaluation-context-aware comparison.
type CountDistinctColumnAccumulator struct {
	Column string

	// Scalar M values have stable, equality-safe encodings and use an index.
	// Composite values remain on the context-aware structural comparison path.
	scalarKeys map[string]struct{}
	scalarKeyBytes int64
	fallback   []Value
	count      int64
}

func NewCountDistinctColumnAccumulator(column string) *CountDistinctColumnAccumulator {
	return &CountDistinctColumnAccumulator{Column: column}
}

func (a *CountDistinctColumnAccumulator) Add(row Value, context *EvaluationContext) error {
	if a.Column == "" {
		return fmt.Errorf("distinct count column must not be empty")
	}
	value, found, err := row.FieldWithContext(a.Column, context)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("distinct count row is missing column %q", a.Column)
	}
	if encoded, hashable, err := tableValuesKey([]Value{value}); err != nil {
		return err
	} else if hashable {
		if _, exists := a.scalarKeys[encoded]; exists {
			return nil
		}
		if a.count == int64(^uint64(0)>>1) {
			return fmt.Errorf("distinct count cardinality overflow")
		}
		keyBytes := int64(len(encoded))
		maxInt64 := int64(^uint64(0) >> 1)
		if keyBytes < 0 || a.scalarKeyBytes > maxInt64-keyBytes {
			return fmt.Errorf("distinct scalar key storage overflow")
		}
		if a.scalarKeys == nil {
			a.scalarKeys = make(map[string]struct{})
		}
		a.scalarKeys[encoded] = struct{}{}
		a.scalarKeyBytes += keyBytes
		a.count++
		return nil
	}
	for _, existing := range a.fallback {
		equal, compareErr := valuesEqualWithContext(existing, value, context)
		if compareErr != nil {
			return compareErr
		}
		if equal {
			return nil
		}
	}
	if a.count == int64(^uint64(0)>>1) {
		return fmt.Errorf("distinct count cardinality overflow")
	}
	a.fallback = append(a.fallback, value)
	a.count++
	return nil
}

func (a *CountDistinctColumnAccumulator) RetainedBytes() int64 {
	// These deterministic estimates cover the index header/entries and
	// composite-value descriptors, not Go allocator or map bucket overhead.
	var bytes int64
	if len(a.scalarKeys) > 0 {
		bytes += 64 + int64(len(a.scalarKeys))*48 + a.scalarKeyBytes
	}
	if len(a.fallback) > 0 {
		bytes += 24 + int64(len(a.fallback))*24
	}
	return bytes
}

func (a *CountDistinctColumnAccumulator) Result(_ *EvaluationContext) (Value, error) {
	return NumberFromInt64(a.count), nil
}
