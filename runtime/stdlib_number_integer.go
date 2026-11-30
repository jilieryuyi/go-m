package runtime

import (
	"fmt"
	"math/big"
)

const maxNumberCombinatorialInput int64 = 10000

func numberIntegerArgument(value Value, function, parameter string) (*big.Int, error) {
	n, ok := value.Number()
	if !ok || !n.IsInt() {
		return nil, fmt.Errorf("%s: %s must be an integer", function, parameter)
	}
	return new(big.Int).Set(n.Num()), nil
}

func numberBoundedNonNegative(value Value, function, parameter string) (*big.Int, error) {
	n, err := numberIntegerArgument(value, function, parameter)
	if err != nil {
		return nil, err
	}
	if n.Sign() < 0 {
		return nil, fmt.Errorf("%s: %s must not be negative", function, parameter)
	}
	if !n.IsInt64() || n.Int64() > maxNumberCombinatorialInput {
		return nil, fmt.Errorf("%s: %s exceeds supported limit %d", function, parameter, maxNumberCombinatorialInput)
	}
	return n, nil
}

func numberFactorial(n *big.Int) *big.Int {
	result := big.NewInt(1)
	for i := int64(2); i <= n.Int64(); i++ {
		result.Mul(result, big.NewInt(i))
	}
	return result
}

func numberPermutation(n, k *big.Int) *big.Int {
	result := big.NewInt(1)
	start := new(big.Int).Sub(n, k)
	for i := new(big.Int).Add(start, big.NewInt(1)); i.Cmp(n) <= 0; i.Add(i, big.NewInt(1)) {
		result.Mul(result, i)
	}
	return result
}

func numberCombination(n, k *big.Int) *big.Int {
	kk := new(big.Int).Set(k)
	complement := new(big.Int).Sub(n, k)
	if complement.Cmp(kk) < 0 {
		kk.Set(complement)
	}
	result := big.NewInt(1)
	for i := int64(1); i <= kk.Int64(); i++ {
		result.Mul(result, new(big.Int).Sub(n, big.NewInt(kk.Int64()-i)))
		result.Quo(result, big.NewInt(i))
	}
	return result
}

func numberIntegerFunctions() []*NativeFunction {
	return []*NativeFunction{
		stdlibFunction("Number.IntegerDivide", []string{"number", "divisor"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
			if a[0].Kind() == KindNull || a[1].Kind() == KindNull {
				return NullValue(), nil
			}
			x, xok := a[0].Number()
			y, yok := a[1].Number()
			if !xok || !yok {
				return Value{}, ErrTypeMismatch
			}
			if y.Sign() == 0 {
				return Value{}, fmt.Errorf("Number.IntegerDivide: divisor must not be zero")
			}
			quotient := new(big.Rat).Quo(x, y)
			integer := new(big.Int).Quo(quotient.Num(), quotient.Denom())
			return NumberValue(new(big.Rat).SetInt(integer)), nil
		}),
		stdlibFunction("Number.IsEven", []string{"number"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
			if a[0].Kind() == KindNull {
				return NullValue(), nil
			}
			n, ok := a[0].Number()
			if !ok {
				return Value{}, ErrTypeMismatch
			}
			if !n.IsInt() {
				return LogicalValue(false), nil
			}
			return LogicalValue(new(big.Int).And(new(big.Int).Abs(n.Num()), big.NewInt(1)).Sign() == 0), nil
		}),
		stdlibFunction("Number.IsOdd", []string{"number"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
			if a[0].Kind() == KindNull {
				return NullValue(), nil
			}
			n, ok := a[0].Number()
			if !ok {
				return Value{}, ErrTypeMismatch
			}
			if !n.IsInt() {
				return LogicalValue(false), nil
			}
			return LogicalValue(new(big.Int).And(new(big.Int).Abs(n.Num()), big.NewInt(1)).Sign() != 0), nil
		}),
		stdlibFunction("Number.Factorial", []string{"number"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
			if a[0].Kind() == KindNull {
				return NullValue(), nil
			}
			n, err := numberBoundedNonNegative(a[0], "Number.Factorial", "number")
			if err != nil {
				return Value{}, err
			}
			return NumberValue(new(big.Rat).SetInt(numberFactorial(n))), nil
		}),
		stdlibFunction("Number.Combinations", []string{"number", "k"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
			if a[0].Kind() == KindNull || a[1].Kind() == KindNull {
				return NullValue(), nil
			}
			n, err := numberBoundedNonNegative(a[0], "Number.Combinations", "number")
			if err != nil {
				return Value{}, err
			}
			k, err := numberBoundedNonNegative(a[1], "Number.Combinations", "k")
			if err != nil {
				return Value{}, err
			}
			if k.Cmp(n) > 0 {
				return Value{}, fmt.Errorf("Number.Combinations: k must not exceed number")
			}
			return NumberValue(new(big.Rat).SetInt(numberCombination(n, k))), nil
		}),
		stdlibFunction("Number.Permutations", []string{"number", "k"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
			if a[0].Kind() == KindNull || a[1].Kind() == KindNull {
				return NullValue(), nil
			}
			n, err := numberBoundedNonNegative(a[0], "Number.Permutations", "number")
			if err != nil {
				return Value{}, err
			}
			k, err := numberBoundedNonNegative(a[1], "Number.Permutations", "k")
			if err != nil {
				return Value{}, err
			}
			if k.Cmp(n) > 0 {
				return Value{}, fmt.Errorf("Number.Permutations: k must not exceed number")
			}
			return NumberValue(new(big.Rat).SetInt(numberPermutation(n, k))), nil
		}),
	}
}
