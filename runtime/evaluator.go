package runtime

import (
	"errors"
	"fmt"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/token"
)

var (
	ErrNilEnvironment       = errors.New("expression evaluation requires an environment")
	ErrUnsupportedExpression = errors.New("unsupported M expression")
	ErrInvalidLiteral       = errors.New("invalid M literal")
)

// Evaluator evaluates the expression forms supported by the runtime. It is
// deliberately incremental: unsupported AST nodes return an explicit error
// rather than silently producing an incorrect value.
type Evaluator struct{}

// NewEvaluator creates an expression evaluator.
func NewEvaluator() *Evaluator { return &Evaluator{} }

// Evaluate evaluates expression with a fresh lazy-evaluation context.
func (e *Evaluator) Evaluate(expression ast.Expr, environment *Environment) (Value, error) {
	return e.EvaluateWithContext(expression, environment, NewEvaluationContext())
}

// EvaluateWithContext evaluates expression while preserving the caller's
// thunk dependency chain. Lazy bindings must use this method for nested work.
func (e *Evaluator) EvaluateWithContext(expression ast.Expr, environment *Environment, context *EvaluationContext) (Value, error) {
	if expression == nil {
		return Value{}, fmt.Errorf("%w: nil expression", ErrUnsupportedExpression)
	}
	if environment == nil {
		return Value{}, ErrNilEnvironment
	}
	if context == nil {
		context = NewEvaluationContext()
	}

	switch node := expression.(type) {
	case *ast.Literal:
		return evaluateLiteral(node)
	case *ast.Identifier:
		return environment.GetWithContext(node.Name, context)
	case *ast.ParenthesizedExpr:
		return e.EvaluateWithContext(node.Expression, environment, context)
	case *ast.LetExpr:
		return e.evaluateLet(node, environment, context)
	case *ast.FunctionExpr:
		closure, err := NewClosure(node, environment, e)
		if err != nil {
			return Value{}, err
		}
		return FunctionValue(closure), nil
	case *ast.InvokeExpr:
		return e.evaluateInvocation(node, environment, context)
	default:
		return Value{}, fmt.Errorf("%w: %T", ErrUnsupportedExpression, expression)
	}
}

func evaluateLiteral(literal *ast.Literal) (Value, error) {
	switch literal.Kind {
	case token.Null:
		return NullValue(), nil
	case token.True:
		return LogicalValue(true), nil
	case token.False:
		return LogicalValue(false), nil
	case token.Text, token.Verbatim:
		return TextValue(literal.Value), nil
	case token.Number:
		value, err := NumberFromString(literal.Value)
		if err != nil {
			return Value{}, fmt.Errorf("%w: %q: %v", ErrInvalidLiteral, literal.Value, err)
		}
		return value, nil
	default:
		return Value{}, fmt.Errorf("%w: token %q", ErrInvalidLiteral, literal.Kind)
	}
}

func (e *Evaluator) evaluateLet(expression *ast.LetExpr, parent *Environment, context *EvaluationContext) (Value, error) {
	scope := parent.Child()
	// M let bindings are mutually visible. Reserve every name before installing
	// any thunk so forward references and recursive functions resolve correctly.
	for _, binding := range expression.Bindings {
		if binding == nil || binding.Name == nil || binding.Name.Name == "" || binding.Value == nil {
			return Value{}, fmt.Errorf("invalid let binding")
		}
		if err := scope.Declare(binding.Name.Name); err != nil {
			return Value{}, err
		}
	}
	for _, binding := range expression.Bindings {
		expr := binding.Value
		if err := scope.InitializeThunk(binding.Name.Name, NewThunk(func(ctx *EvaluationContext) (Value, error) {
			return e.EvaluateWithContext(expr, scope, ctx)
		})); err != nil {
			return Value{}, err
		}
	}
	return e.EvaluateWithContext(expression.In, scope, context)
}

func (e *Evaluator) evaluateInvocation(expression *ast.InvokeExpr, environment *Environment, context *EvaluationContext) (Value, error) {
	functionValue, err := e.EvaluateWithContext(expression.Function, environment, context)
	if err != nil {
		return Value{}, err
	}
	callable, ok := functionValue.Function()
	if !ok {
		return Value{}, fmt.Errorf("cannot invoke value of kind %d", functionValue.Kind())
	}

	arguments := make([]Value, len(expression.Arguments))
	for index, argument := range expression.Arguments {
		if argument == nil || argument.Value == nil {
			return Value{}, fmt.Errorf("invalid invocation argument")
		}
		arguments[index], err = e.EvaluateWithContext(argument.Value, environment, context)
		if err != nil {
			return Value{}, err
		}
	}

	// Native callables expose positional invocation only. For closures, map
	// named arguments to formal parameter positions before invoking.
	if closure, ok := callable.(*Closure); ok {
		parameters := closure.Function().Parameters
		ordered := make([]Value, len(parameters))
		supplied := make([]bool, len(parameters))
		next := 0
		for index, argument := range expression.Arguments {
			position := -1
			if argument.Name != nil {
				for candidate, parameter := range parameters {
					if parameter.Name.Name == argument.Name.Name {
						position = candidate
						break
					}
				}
				if position < 0 {
					return Value{}, fmt.Errorf("unknown named argument %q", argument.Name.Name)
				}
			} else {
				for next < len(parameters) && supplied[next] {
					next++
				}
				position = next
				next++
			}
			if position >= len(parameters) {
				return Value{}, ErrInvalidArity
			}
			if supplied[position] {
				return Value{}, fmt.Errorf("argument for parameter %q supplied more than once", parameters[position].Name.Name)
			}
			ordered[position] = arguments[index]
			supplied[position] = true
		}
		last := len(parameters)
		for last > 0 && !supplied[last-1] && parameters[last-1].Optional {
			last--
		}
		for i := 0; i < last; i++ {
			if !supplied[i] {
				if parameters[i].Optional {
					ordered[i] = NullValue()
					continue
				}
				return Value{}, fmt.Errorf("%w: missing parameter %q", ErrInvalidArity, parameters[i].Name.Name)
			}
		}
		return closure.Invoke(ordered[:last])
	}
	for _, argument := range expression.Arguments {
		if argument.Name != nil {
			return Value{}, fmt.Errorf("named arguments are not supported by this callable")
		}
	}
	return callable.Call(arguments), nil
}
