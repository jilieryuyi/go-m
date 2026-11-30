package runtime

import (
	"errors"
	"fmt"

	"github.com/jilieryuyi/go-m/ast"
)

var (
	ErrInvalidClosure       = errors.New("invalid closure")
	ErrInvalidArity         = errors.New("invalid function arity")
	ErrDuplicateParameter   = errors.New("duplicate function parameter")
	ErrMissingBodyEvaluator = errors.New("function body evaluator is not configured")
)

// ExpressionEvaluator evaluates an AST expression in the supplied lexical scope.
type ExpressionEvaluator interface {
	Evaluate(expression ast.Expr, environment *Environment) (Value, error)
}

// ContextualExpressionEvaluator additionally preserves a lazy evaluation chain.
type ContextualExpressionEvaluator interface {
	EvaluateWithContext(expression ast.Expr, environment *Environment, context *EvaluationContext) (Value, error)
}

// ExpressionEvaluatorFunc adapts a function to ExpressionEvaluator.
type ExpressionEvaluatorFunc func(expression ast.Expr, environment *Environment) (Value, error)

func (f ExpressionEvaluatorFunc) Evaluate(expression ast.Expr, environment *Environment) (Value, error) {
	return f(expression, environment)
}

// Closure is an M function paired with its lexical environment.
type Closure struct {
	function  *ast.FunctionExpr
	captured  *Environment
	evaluator ExpressionEvaluator
}

// NewClosure creates a closure for a function expression.
func NewClosure(function *ast.FunctionExpr, captured *Environment, evaluator ExpressionEvaluator) (*Closure, error) {
	if function == nil || function.Body == nil || captured == nil {
		return nil, ErrInvalidClosure
	}
	seen := make(map[string]struct{}, len(function.Parameters))
	for _, parameter := range function.Parameters {
		if parameter == nil || parameter.Name == nil || parameter.Name.Name == "" {
			return nil, fmt.Errorf("%w: parameter name is empty", ErrInvalidClosure)
		}
		name := parameter.Name.Name
		if _, exists := seen[name]; exists {
			return nil, fmt.Errorf("%w: %q", ErrDuplicateParameter, name)
		}
		seen[name] = struct{}{}
	}
	return &Closure{function: function, captured: captured, evaluator: evaluator}, nil
}

func (c *Closure) Function() *ast.FunctionExpr {
	if c == nil { return nil }
	return c.function
}

func (c *Closure) CapturedEnvironment() *Environment {
	if c == nil { return nil }
	return c.captured
}

func (c *Closure) Call(arguments []Value) Value {
	value, err := c.Invoke(arguments)
	if err != nil { return ErrorValue(err.Error(), TextValue(err.Error())) }
	return value
}

func (c *Closure) Invoke(arguments []Value) (Value, error) {
	return c.InvokeWithContext(arguments, NewEvaluationContext())
}

// InvokeWithContext binds arguments in a child scope and preserves the caller's
// thunk dependency chain while evaluating the function body.
func (c *Closure) InvokeWithContext(arguments []Value, context *EvaluationContext) (Value, error) {
	if c == nil || c.function == nil || c.captured == nil { return Value{}, ErrInvalidClosure }
	if c.evaluator == nil { return Value{}, ErrMissingBodyEvaluator }
	parameters := c.function.Parameters
	required := 0
	for _, parameter := range parameters { if !parameter.Optional { required++ } }
	if len(arguments) < required || len(arguments) > len(parameters) {
		return Value{}, fmt.Errorf("%w: got %d argument(s), want %d..%d", ErrInvalidArity, len(arguments), required, len(parameters))
	}
	callEnvironment := c.captured.Child()
	for index, parameter := range parameters {
		value := NullValue()
		if index < len(arguments) { value = arguments[index] }
		if err := callEnvironment.Define(parameter.Name.Name, value); err != nil { return Value{}, err }
	}
	if contextual, ok := c.evaluator.(ContextualExpressionEvaluator); ok {
		return contextual.EvaluateWithContext(c.function.Body, callEnvironment, context)
	}
	return c.evaluator.Evaluate(c.function.Body, callEnvironment)
}
