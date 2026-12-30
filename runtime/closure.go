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
	function     *ast.FunctionExpr
	captured     *Environment
	evaluator    ExpressionEvaluator
	compiledBody compiledExpression
}

// NewClosure creates a closure for a function expression.
func NewClosure(function *ast.FunctionExpr, captured *Environment, evaluator ExpressionEvaluator) (*Closure, error) {
	if function == nil || function.Body == nil || captured == nil {
		return nil, ErrInvalidClosure
	}
	snapshot := ast.CloneFunctionExpr(function)
	if _, err := closureCallParameters(snapshot.Parameters); err != nil {
		return nil, err
	}
	return &Closure{function: snapshot, captured: captured, evaluator: evaluator}, nil
}

// newCompiledClosure creates a normal closure whose body is executed by an
// immutable compiled expression node. Argument-frame construction and all
// signature checks remain shared with the interpreter-backed Closure.
func newCompiledClosure(function *ast.FunctionExpr, captured *Environment, evaluator ExpressionEvaluator, body compiledExpression) (*Closure, error) {
	closure, err := NewClosure(function, captured, evaluator)
	if err != nil {
		return nil, err
	}
	if body == nil {
		return nil, ErrInvalidClosure
	}
	closure.compiledBody = body
	return closure, nil
}

func (c *Closure) Function() *ast.FunctionExpr {
	if c == nil {
		return nil
	}
	return ast.CloneFunctionExpr(c.function)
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
		if parameter == nil {
			continue
		}
		name := ""
		if parameter.Name != nil {
			name = parameter.Name.Name
		}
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
	if c == nil {
		return nil
	}
	return c.captured
}

func (c *Closure) Call(arguments []Value) Value {
	value, err := c.Invoke(arguments)
	if err != nil {
		return ErrorValue(err.Error(), TextValue(err.Error()))
	}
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
	return c.invokeWithThunksAndCompletionCheck(arguments, context, true)
}

// invokeWithContextForCompletionBoundary allows a lifecycle owner to retain
// a successful callback result before observing consumer cancellation.
func (c *Closure) invokeWithContextForCompletionBoundary(arguments []Value, context *EvaluationContext) (Value, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	// Match the native completion-boundary path: once a closure body starts,
	// cancellation that arrives during the callback must not interrupt return
	// type validation. The caller publishes the completed value first, then
	// reports the cancellation to its consumer. A pre-canceled context is not
	// exempted because deferPostCancellationForCallback refuses to open a new
	// deferral after cancellation has already happened.
	finishCompletion := context.deferPostCancellationForCallback()
	defer finishCompletion()

	thunks := make([]*Thunk, len(arguments))
	for i, argument := range arguments {
		value := argument
		thunks[i] = NewThunk(func(*EvaluationContext) (Value, error) { return value, nil })
	}
	return c.invokeWithThunksAndCompletionCheck(thunks, context, false)
}

func (c *Closure) invokeWithThunksAndCompletionCheck(arguments []*Thunk, context *EvaluationContext, checkCompletion bool) (Value, error) {
	if c == nil || c.function == nil || c.captured == nil {
		return Value{}, ErrInvalidClosure
	}
	if c.evaluator == nil {
		return Value{}, ErrMissingBodyEvaluator
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	if err := checkInvocationContext(context); err != nil {
		return Value{}, err
	}
	// Built-in and compiled bodies charge their own root evaluation frame.
	// Adding another frame for the closure invocation would consume the
	// callback depth budget before the body can resolve its callable. Custom
	// contextual evaluators keep the closure frame because they do not
	// necessarily account for invocation depth themselves.
	_, builtInEvaluator := c.evaluator.(*Evaluator)
	if c.compiledBody == nil && !builtInEvaluator {
		leaveDepth, depthErr := context.enterEvaluationDepth()
		if depthErr != nil {
			return Value{}, depthErr
		}
		defer leaveDepth()
	}
	parameters := c.function.Parameters
	signature, signatureErr := closureCallParameters(parameters)
	if signatureErr != nil {
		return Value{}, signatureErr
	}
	frame, frameErr := prepareCallableArgumentFrame(signature, arguments, "")
	if frameErr != nil {
		return Value{}, frameErr
	}
	patterns := make([]semantic.Type, len(parameters))
	for index, parameter := range parameters {
		if parameter == nil {
			patterns[index] = semantic.UnknownType()
			continue
		}
		patterns[index] = semantic.TypeFromAST(parameter.Type)
	}
	specializedTypes, substitution, specializeErr := specializeCallableTypes(patterns, frame.Thunks, frame.Supplied)
	if specializeErr != nil {
		return Value{}, specializeErr
	}
	callEnvironment := c.captured.Child()
	names := make([]string, len(parameters))
	thunks := frame.Thunks
	for index, parameter := range parameters {
		names[index] = parameter.Name.Name
		if parameter.Type == nil || !frame.Supplied[index] {
			continue
		}
		expected := specializedTypes[index]
		name := names[index]
		thunks[index] = validatedArgumentThunk(thunks[index], &expected, nil,
			func(value Value, _ error) error {
				return fmt.Errorf("%w: parameter %q expects %s, got %v", ErrFunctionTypeMismatch, name, expected.String(), value.Kind())
			})
	}
	if err := callEnvironment.DefineThunks(names, thunks); err != nil {
		return Value{}, err
	}
	var result Value
	var err error
	if c.compiledBody != nil {
		result, err = c.compiledBody(callEnvironment, context)
	} else if contextual, ok := c.evaluator.(ContextualExpressionEvaluator); ok {
		result, err = contextual.EvaluateWithContext(c.function.Body, callEnvironment, context)
	} else {
		result, err = c.evaluator.Evaluate(c.function.Body, callEnvironment)
	}
	if err != nil {
		return Value{}, err
	}
	if checkCompletion && !context.postCancellationDeferred() {
		if err := checkInvocationCompletionContext(context); err != nil {
			return Value{}, err
		}
	}
	if c.function.ReturnType != nil {
		expected := semantic.SubstituteType(semantic.TypeFromAST(c.function.ReturnType), substitution)
		var matches bool
		var matchErr error
		if checkCompletion && !context.postCancellationDeferred() {
			matches, matchErr = valueMatchesType(result, expected, context)
		} else {
			matches, matchErr = valueMatchesTypeForCompletionBoundary(result, expected, context)
		}
		if matchErr != nil {
			return Value{}, matchErr
		}
		if !matches {
			return Value{}, fmt.Errorf("%w: function return expects %s, got %v", ErrFunctionTypeMismatch, expected.String(), result.Kind())
		}
	}
	return result, nil
}
