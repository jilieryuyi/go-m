package runtime

import (
	"errors"
	"fmt"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/semantic"
)

var (
	ErrInvalidClosure       = errors.New("invalid closure")
	ErrInvalidArity         = errors.New("invalid function arity")
	ErrDuplicateParameter   = errors.New("duplicate function parameter")
	ErrMissingBodyEvaluator = errors.New("function body evaluator is not configured")
	ErrFunctionTypeMismatch = errors.New("M function type annotation mismatch")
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

// FunctionType returns the closure's declared M function signature.
// Missing annotations are represented as unknown rather than any: the runtime
// cannot promise a narrower contract than the source actually declares.
func (c *Closure) FunctionType() semantic.Type {
	if c == nil || c.function == nil {
		return semantic.UnknownType()
	}
	typeInfo := semantic.Type{Kind: semantic.TypeFunction}
	for _, parameter := range c.function.Parameters {
		if parameter == nil { continue }
		name := ""
		if parameter.Name != nil { name = parameter.Name.Name }
		parameterType := semantic.TypeFromAST(parameter.Type)
		typeInfo.Parameters = append(typeInfo.Parameters, semantic.FunctionTypeParameter{
			Name: name, Type: parameterType, Optional: parameter.Optional,
		})
	}
	result := semantic.TypeFromAST(c.function.ReturnType)
	typeInfo.Return = &result
	return typeInfo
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

// InvokeWithContext binds already evaluated values and preserves the caller's
// thunk dependency chain while evaluating the function body.
func (c *Closure) InvokeWithContext(arguments []Value, context *EvaluationContext) (Value, error) {
	thunks := make([]*Thunk, len(arguments))
	for i, argument := range arguments {
		value := argument
		thunks[i] = NewThunk(func(*EvaluationContext) (Value, error) { return value, nil })
	}
	return c.InvokeWithThunks(thunks, context)
}

// InvokeWithThunks binds delayed argument expressions. An argument is evaluated
// at most once, and only if the function body reads its parameter.
func (c *Closure) InvokeWithThunks(arguments []*Thunk, context *EvaluationContext) (Value, error) {
	if c == nil || c.function == nil || c.captured == nil { return Value{}, ErrInvalidClosure }
	if c.evaluator == nil { return Value{}, ErrMissingBodyEvaluator }
	if context == nil { context = NewEvaluationContext() }
	parameters := c.function.Parameters
	required := 0
	for _, parameter := range parameters { if !parameter.Optional { required++ } }
	if len(arguments) < required || len(arguments) > len(parameters) {
		return Value{}, fmt.Errorf("%w: got %d argument(s), want %d..%d", ErrInvalidArity, len(arguments), required, len(parameters))
	}
	callEnvironment := c.captured.Child()
	names := make([]string, len(parameters))
	thunks := make([]*Thunk, len(parameters))
	for index, parameter := range parameters {
		names[index] = parameter.Name.Name
		thunks[index] = NewThunk(func(*EvaluationContext) (Value, error) { return NullValue(), nil })
		if index < len(arguments) {
			if arguments[index] == nil {
				return Value{}, fmt.Errorf("%w: nil argument thunk", ErrInvalidClosure)
			}
			thunks[index] = arguments[index]
		}
	}
	for index, parameter := range parameters {
		if parameter.Type == nil {
			continue
		}
		expected := semantic.TypeFromAST(parameter.Type)
		// An omitted optional parameter is represented by M null. Its
		// annotation therefore accepts null in addition to the declared type.
		if parameter.Optional {
			expected = semantic.NullableType(expected)
		}
		argument := thunks[index]
		name := names[index]
		thunks[index] = NewThunk(func(ctx *EvaluationContext) (Value, error) {
			value, err := argument.Force(ctx)
			if err != nil {
				return Value{}, err
			}
			matches, err := valueMatchesType(value, expected, ctx)
			if err != nil {
				return Value{}, err
			}
			if !matches {
				return Value{}, fmt.Errorf("%w: parameter %q expects %s, got %v", ErrFunctionTypeMismatch, name, expected.String(), value.Kind())
			}
			return value, nil
		})
	}
	if err := callEnvironment.DefineThunks(names, thunks); err != nil {
		return Value{}, err
	}
	var result Value
	var err error
	if contextual, ok := c.evaluator.(ContextualExpressionEvaluator); ok {
		result, err = contextual.EvaluateWithContext(c.function.Body, callEnvironment, context)
	} else {
		result, err = c.evaluator.Evaluate(c.function.Body, callEnvironment)
	}
	if err != nil {
		return Value{}, err
	}
	if c.function.ReturnType != nil {
		expected := semantic.TypeFromAST(c.function.ReturnType)
		matches, matchErr := valueMatchesType(result, expected, context)
		if matchErr != nil {
			return Value{}, matchErr
		}
		if !matches {
			return Value{}, fmt.Errorf("%w: function return expects %s, got %v", ErrFunctionTypeMismatch, expected.String(), result.Kind())
		}
	}
	return result, nil
}
