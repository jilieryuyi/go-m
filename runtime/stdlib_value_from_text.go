package runtime

import (
	"errors"
	"fmt"
	"strings"

	"github.com/jilieryuyi/go-m/parser"
)

const MaxValueFromTextSourceBytes = 64 << 10

var ErrValueFromTextSourceTooLarge = errors.New("Value.FromText source exceeds the maximum size")

// valueFromText parses and evaluates one M expression using the same
// evaluation context as its caller, so cancellation and resource budgets
// remain effective across nested Value.FromText calls.
func valueFromText(args []Value, context *EvaluationContext) (Value, error) {
	source, ok := args[0].Text()
	if !ok {
		return Value{}, fmt.Errorf("Value.FromText: text: %w", ErrTypeMismatch)
	}
	if len(source) > MaxValueFromTextSourceBytes {
		return Value{}, fmt.Errorf("Value.FromText: %w: maximum %d bytes, got %d", ErrValueFromTextSourceTooLarge, MaxValueFromTextSourceBytes, len(source))
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	if err := context.consumeBytes(int64(len(source))); err != nil {
		return Value{}, fmt.Errorf("Value.FromText: account source bytes: %w", err)
	}
	if len(args) > 1 && args[1].Kind() != KindNull {
		culture, ok := args[1].Text()
		if !ok {
			return Value{}, fmt.Errorf("Value.FromText: culture must be text or null")
		}
		if !strings.EqualFold(culture, "en-US") &&
			!strings.EqualFold(culture, "en") &&
			!strings.EqualFold(culture, "iv") &&
			!strings.EqualFold(culture, "invariant") {
			return Value{}, fmt.Errorf("Value.FromText: culture %q is not supported yet", culture)
		}
	}

	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		return Value{}, fmt.Errorf("Value.FromText: %w", diagnostics[0])
	}
	if program == nil || program.Expression == nil {
		return Value{}, fmt.Errorf("Value.FromText: section documents are not supported; expected one expression")
	}

	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		return Value{}, fmt.Errorf("Value.FromText: install standard library: %w", err)
	}
	value, err := NewEvaluator().EvaluateWithContext(program.Expression, environment, context)
	if err != nil {
		return Value{}, fmt.Errorf("Value.FromText: %w", err)
	}
	return value, nil
}
