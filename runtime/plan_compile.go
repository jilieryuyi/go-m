package runtime

import (
	"errors"
	"fmt"
	"math/big"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/semantic"
	"github.com/jilieryuyi/go-m/token"
)

type compiledExpression func(*Environment, *EvaluationContext) (Value, error)

// compileExpressionNode lowers a deliberately small, semantics-sensitive
// subset into immutable evaluator closures. Unsupported forms retain the
// interpreter as the single semantic implementation.
func (e *Evaluator) compileExpressionNode(expression ast.Expr) compiledExpression {
	if expression == nil {
		return func(*Environment, *EvaluationContext) (Value, error) {
			return Value{}, fmt.Errorf("%w: nil expression", ErrUnsupportedExpression)
		}
	}
	if isTypedNilExpression(expression) {
		return func(*Environment, *EvaluationContext) (Value, error) {
			return Value{}, fmt.Errorf("%w: typed nil expression", ErrUnsupportedExpression)
		}
	}
	withDepth := func(run compiledExpression) compiledExpression {
		return func(environment *Environment, context *EvaluationContext) (Value, error) {
			if context == nil {
				context = NewEvaluationContext()
			}
			leave, err := context.enterEvaluationDepth()
			if err != nil {
				return Value{}, err
			}
			defer leave()
			return run(environment, context)
		}
	}

	switch node := expression.(type) {
	case *ast.LetExpr:
		type compiledBinding struct {
			name string
			run  compiledExpression
		}
		bindings := make([]compiledBinding, len(node.Bindings))
		for index, binding := range node.Bindings {
			if binding == nil || binding.Name == nil || binding.Name.Name == "" || binding.Value == nil {
				return withDepth(func(*Environment, *EvaluationContext) (Value, error) {
					return Value{}, fmt.Errorf("invalid let binding")
				})
			}
			bindings[index] = compiledBinding{
				name: binding.Name.Name,
				run:  e.compileExpressionNode(binding.Value),
			}
		}
		body := e.compileExpressionNode(node.In)
		return withDepth(func(environment *Environment, context *EvaluationContext) (Value, error) {
			if environment == nil {
				return Value{}, ErrNilEnvironment
			}
			scope := environment.Child()
			// Reserve all names first so forward references and recursive
			// function definitions retain M's mutually visible let semantics.
			for _, binding := range bindings {
				if err := scope.Declare(binding.name); err != nil {
					return Value{}, err
				}
			}
			for _, binding := range bindings {
				compiled := binding.run
				if err := scope.InitializeThunk(binding.name, NewThunk(func(ctx *EvaluationContext) (Value, error) {
					return compiled(scope, ctx)
				})); err != nil {
					return Value{}, err
				}
			}
			return body(scope, context)
		})
	case *ast.FunctionExpr:
		if node.Body == nil {
			return withDepth(func(*Environment, *EvaluationContext) (Value, error) {
				return Value{}, ErrInvalidClosure
			})
		}
		body := e.compileExpressionNode(node.Body)
		function := node
		return withDepth(func(environment *Environment, _ *EvaluationContext) (Value, error) {
			if environment == nil {
				return Value{}, ErrNilEnvironment
			}
			closure, err := newCompiledClosure(function, environment, e, body)
			if err != nil {
				return Value{}, err
			}
			return FunctionValue(closure), nil
		})
	case *ast.InvokeExpr:
		if node.Function == nil {
			return withDepth(func(*Environment, *EvaluationContext) (Value, error) {
				return Value{}, fmt.Errorf("invalid invocation function")
			})
		}
		function := e.compileExpressionNode(node.Function)
		arguments := make([]compiledExpression, len(node.Arguments))
		for index, argument := range node.Arguments {
			if argument == nil || argument.Value == nil {
				return withDepth(func(*Environment, *EvaluationContext) (Value, error) {
					return Value{}, fmt.Errorf("invalid invocation argument")
				})
			}
			arguments[index] = e.compileExpressionNode(argument.Value)
		}
		invocation := node
		return withDepth(func(environment *Environment, context *EvaluationContext) (Value, error) {
			if environment == nil {
				return Value{}, ErrNilEnvironment
			}
			functionValue, err := function(environment, context)
			if err != nil {
				return Value{}, err
			}
			// Compile argument thunks in source order. Binding and dispatch are
			// delegated to the same implementation used by the interpreter.
			thunks := make([]*Thunk, len(arguments))
			for index, argument := range arguments {
				compiled := argument
				thunks[index] = NewThunk(func(ctx *EvaluationContext) (Value, error) {
					return compiled(environment, ctx)
				})
			}
			return e.evaluateInvocationWithFunction(invocation, environment, context, functionValue, thunks)
		})
	case *ast.RecordExpr:
		type compiledField struct {
			name string
			run  compiledExpression
		}
		fields := make([]compiledField, len(node.Fields))
		seen := make(map[string]struct{}, len(node.Fields))
		for index, field := range node.Fields {
			if field == nil || field.Name == nil || field.Name.Name == "" || field.Value == nil {
				return withDepth(func(*Environment, *EvaluationContext) (Value, error) {
					return Value{}, fmt.Errorf("invalid record field")
				})
			}
			name := field.Name.Name
			if _, exists := seen[name]; exists {
				return withDepth(func(*Environment, *EvaluationContext) (Value, error) {
					return Value{}, fmt.Errorf("duplicate record field %q", name)
				})
			}
			seen[name] = struct{}{}
			fields[index] = compiledField{name: name, run: e.compileExpressionNode(field.Value)}
		}
		return withDepth(func(environment *Environment, _ *EvaluationContext) (Value, error) {
			if environment == nil {
				return Value{}, ErrNilEnvironment
			}
			lazyFields := make([]LazyRecordField, len(fields))
			for index, field := range fields {
				compiled := field.run
				lazyFields[index] = LazyRecordField{Name: field.name, Thunk: newDepthTransparentThunk(func(context *EvaluationContext) (Value, error) {
					return compiled(environment, context)
				})}
			}
			return lazyRecordValue(lazyFields), nil
		})
	case *ast.ListExpr:
		if len(node.Items) == 1 {
			if rangeNode, ok := node.Items[0].(*ast.ListRangeExpr); ok {
				return e.compileExpressionNode(rangeNode)
			}
		}
		items := make([]compiledExpression, len(node.Items))
		for index, item := range node.Items {
			if item == nil {
				return withDepth(func(*Environment, *EvaluationContext) (Value, error) {
					return Value{}, fmt.Errorf("invalid list item")
				})
			}
			items[index] = e.compileExpressionNode(item)
		}
		return withDepth(func(environment *Environment, _ *EvaluationContext) (Value, error) {
			if environment == nil {
				return Value{}, ErrNilEnvironment
			}
			thunks := make([]*Thunk, len(items))
			for index, item := range items {
				compiled := item
				thunks[index] = NewThunk(func(context *EvaluationContext) (Value, error) {
					return compiled(environment, context)
				})
			}
			return lazyListValue(thunks), nil
		})
	case *ast.ListRangeExpr:
		if node.Start == nil || node.End == nil {
			return withDepth(func(*Environment, *EvaluationContext) (Value, error) {
				return Value{}, fmt.Errorf("invalid list range")
			})
		}
		start := e.compileExpressionNode(node.Start)
		end := e.compileExpressionNode(node.End)
		return withDepth(func(environment *Environment, context *EvaluationContext) (Value, error) {
			if environment == nil {
				return Value{}, ErrNilEnvironment
			}
			startValue, err := start(environment, context)
			if err != nil {
				return Value{}, err
			}
			endValue, err := end(environment, context)
			if err != nil {
				return Value{}, err
			}
			return evaluateListRangeBounds(startValue, endValue)
		})
	case *ast.FieldAccessExpr:
		if node.Field == nil || node.Field.Name == "" {
			return withDepth(func(*Environment, *EvaluationContext) (Value, error) {
				return Value{}, fmt.Errorf("invalid field selector")
			})
		}
		var target compiledExpression
		if !node.Implicit {
			if node.Target == nil {
				return withDepth(func(*Environment, *EvaluationContext) (Value, error) {
					return Value{}, fmt.Errorf("field selector has no target")
				})
			}
			target = e.compileExpressionNode(node.Target)
		}
		fieldName, optional, implicit := node.Field.Name, node.Optional, node.Implicit
		return withDepth(func(environment *Environment, context *EvaluationContext) (Value, error) {
			if environment == nil {
				return Value{}, ErrNilEnvironment
			}
			var value Value
			var err error
			if implicit {
				value, err = environment.GetWithContext("_", context)
			} else {
				value, err = target(environment, context)
			}
			if err != nil {
				return Value{}, err
			}
			if value.Kind() == KindNull && optional {
				return NullValue(), nil
			}
			field, found, err := value.FieldWithContext(fieldName, context)
			if err != nil {
				return Value{}, err
			}
			if !found {
				if optional {
					return NullValue(), nil
				}
				return Value{}, fmt.Errorf("record field %q not found", fieldName)
			}
			return field, nil
		})
	case *ast.ItemAccessExpr:
		if node.Target == nil || node.Item == nil {
			return withDepth(func(*Environment, *EvaluationContext) (Value, error) {
				return Value{}, fmt.Errorf("invalid item access")
			})
		}
		target := e.compileExpressionNode(node.Target)
		item := e.compileExpressionNode(node.Item)
		optional := node.Optional
		return withDepth(func(environment *Environment, context *EvaluationContext) (Value, error) {
			if environment == nil {
				return Value{}, ErrNilEnvironment
			}
			value, err := target(environment, context)
			if err != nil {
				return Value{}, err
			}
			if value.Kind() == KindNull && optional {
				return NullValue(), nil
			}
			indexValue, err := item(environment, context)
			if err != nil {
				return Value{}, err
			}
			index, ok := indexValue.Number()
			if !ok || !index.IsInt() || !index.Num().IsInt64() {
				return Value{}, fmt.Errorf("%w: list index must be an integer", ErrTypeMismatch)
			}
			position := index.Num().Int64()
			if table, ok := value.Table(); ok && table != nil {
				row, err := table.rowAt(context, position)
				if err != nil && optional && errors.Is(err, ErrListIndexOutOfRange) {
					return NullValue(), nil
				}
				return row, err
			}
			result, err := value.ListItem(context, position)
			if err != nil && optional && errors.Is(err, ErrListIndexOutOfRange) {
				return NullValue(), nil
			}
			return result, err
		})
	case *ast.ProjectionExpr:
		var target compiledExpression
		if !node.Implicit {
			if node.Target == nil {
				return withDepth(func(*Environment, *EvaluationContext) (Value, error) {
					return Value{}, fmt.Errorf("projection has no target")
				})
			}
			target = e.compileExpressionNode(node.Target)
		}
		fields := append([]*ast.Identifier(nil), node.Fields...)
		optional, implicit := node.Optional, node.Implicit
		return withDepth(func(environment *Environment, context *EvaluationContext) (Value, error) {
			if environment == nil {
				return Value{}, ErrNilEnvironment
			}
			var value Value
			var err error
			if implicit {
				value, err = environment.GetWithContext("_", context)
			} else {
				value, err = target(environment, context)
			}
			if err != nil {
				return Value{}, err
			}
			return evaluateProjectionTarget(value, fields, optional)
		})
	case *ast.SectionAccessExpr:
		if node.Section == nil || node.Member == nil || node.Member.Name == "" {
			return withDepth(func(*Environment, *EvaluationContext) (Value, error) {
				return Value{}, fmt.Errorf("invalid section member selector")
			})
		}
		section := e.compileExpressionNode(node.Section)
		member := node.Member.Name
		return withDepth(func(environment *Environment, context *EvaluationContext) (Value, error) {
			if environment == nil {
				return Value{}, ErrNilEnvironment
			}
			value, err := section(environment, context)
			if err != nil {
				return Value{}, err
			}
			field, found, err := value.FieldWithContext(member, context)
			if err != nil {
				return Value{}, err
			}
			if !found {
				return Value{}, fmt.Errorf("%w: section member %q", ErrUnknownBinding, member)
			}
			return field, nil
		})
	case *ast.MetadataExpr:
		if node.Expression == nil || node.Metadata == nil {
			return withDepth(func(*Environment, *EvaluationContext) (Value, error) {
				return Value{}, fmt.Errorf("invalid metadata expression")
			})
		}
		valueExpression := e.compileExpressionNode(node.Expression)
		metadataExpression := e.compileExpressionNode(node.Metadata)
		return withDepth(func(environment *Environment, context *EvaluationContext) (Value, error) {
			if environment == nil {
				return Value{}, ErrNilEnvironment
			}
			value, err := valueExpression(environment, context)
			if err != nil {
				return Value{}, err
			}
			metadata, err := metadataExpression(environment, context)
			if err != nil {
				return Value{}, err
			}
			return value.WithMetadata(metadata)
		})
	case *ast.TypeValueExpr:
		if node.Type == nil {
			return withDepth(func(*Environment, *EvaluationContext) (Value, error) {
				return Value{}, fmt.Errorf("invalid type value expression")
			})
		}
		valueType := semantic.TypeFromAST(node.Type)
		return withDepth(func(environment *Environment, _ *EvaluationContext) (Value, error) {
			if environment == nil {
				return Value{}, ErrNilEnvironment
			}
			return TypeValue(valueType), nil
		})
	case *ast.EachExpr:
		if node.Expression == nil {
			return withDepth(func(*Environment, *EvaluationContext) (Value, error) {
				return Value{}, fmt.Errorf("invalid each expression")
			})
		}
		body := e.compileExpressionNode(node.Expression)
		span := node.GetSpan()
		identifier := &ast.Identifier{Base: ast.Base{Range: span}, Name: "_"}
		parameter := &ast.Parameter{Base: ast.Base{Range: span}, Name: identifier}
		function := &ast.FunctionExpr{
			Base:       ast.Base{Range: span},
			Parameters: []*ast.Parameter{parameter},
			Body:       node.Expression,
		}
		return withDepth(func(environment *Environment, _ *EvaluationContext) (Value, error) {
			if environment == nil {
				return Value{}, ErrNilEnvironment
			}
			closure, err := newCompiledClosure(function, environment, e, body)
			if err != nil {
				return Value{}, err
			}
			return FunctionValue(closure), nil
		})
	case *ast.ErrorExpr:
		var reason compiledExpression
		if node.Reason != nil {
			reason = e.compileExpressionNode(node.Reason)
		}
		return withDepth(func(environment *Environment, context *EvaluationContext) (Value, error) {
			if environment == nil {
				return Value{}, ErrNilEnvironment
			}
			value := NullValue()
			if reason != nil {
				var err error
				value, err = reason(environment, context)
				if err != nil {
					return Value{}, err
				}
			}
			record := value
			if record.Kind() != KindRecord {
				var err error
				record, err = RecordValue(RecordField{Name: "Reason", Value: value})
				if err != nil {
					return Value{}, err
				}
			}
			return Value{}, &MError{Record: record}
		})
	case *ast.TryExpr:
		if node.Expression == nil {
			return withDepth(func(*Environment, *EvaluationContext) (Value, error) {
				return Value{}, fmt.Errorf("invalid try expression")
			})
		}
		attempt := e.compileExpressionNode(node.Expression)
		var otherwise compiledExpression
		if node.Otherwise != nil {
			otherwise = e.compileExpressionNode(node.Otherwise)
		}
		var catchBody compiledExpression
		if node.Catch != nil && node.Catch.Body != nil {
			catchBody = e.compileExpressionNode(node.Catch.Body)
		}
		catchFunction := node.Catch
		return withDepth(func(environment *Environment, context *EvaluationContext) (Value, error) {
			if environment == nil {
				return Value{}, ErrNilEnvironment
			}
			value, err := attempt(environment, context)
			if err == nil {
				if otherwise != nil || catchFunction != nil {
					return value, nil
				}
				return RecordValue(
					RecordField{Name: "HasError", Value: LogicalValue(false)},
					RecordField{Name: "Value", Value: value},
				)
			}
			errorRecord := errorRecordFor(err)
			if otherwise != nil {
				return otherwise(environment, context)
			}
			if catchFunction != nil {
				closure, closureErr := newCompiledClosure(catchFunction, environment, e, catchBody)
				if closureErr != nil {
					return Value{}, closureErr
				}
				return closure.InvokeWithContext([]Value{errorRecord}, context)
			}
			return RecordValue(
				RecordField{Name: "HasError", Value: LogicalValue(true)},
				RecordField{Name: "Error", Value: errorRecord},
			)
		})
	case *ast.Literal:
		snapshot := *node
		return withDepth(func(_ *Environment, _ *EvaluationContext) (Value, error) {
			return evaluateLiteral(&snapshot)
		})
	case *ast.Identifier:
		name := node.Name
		return withDepth(func(environment *Environment, context *EvaluationContext) (Value, error) {
			if environment == nil {
				return Value{}, ErrNilEnvironment
			}
			return environment.GetWithContext(name, context)
		})
	case *ast.ParenthesizedExpr:
		inner := e.compileExpressionNode(node.Expression)
		return withDepth(inner)
	case *ast.IfExpr:
		condition := e.compileExpressionNode(node.Condition)
		thenBranch := e.compileExpressionNode(node.Then)
		elseBranch := e.compileExpressionNode(node.Else)
		return withDepth(func(environment *Environment, context *EvaluationContext) (Value, error) {
			value, err := condition(environment, context)
			if err != nil {
				return Value{}, err
			}
			logical, ok := value.Logical()
			if !ok {
				return Value{}, fmt.Errorf("%w: if condition must be logical, got %v", ErrTypeMismatch, value.Kind())
			}
			if logical {
				return thenBranch(environment, context)
			}
			return elseBranch(environment, context)
		})
	case *ast.UnaryExpr:
		operand := e.compileExpressionNode(node.Operand)
		operator := node.Operator
		return withDepth(func(environment *Environment, context *EvaluationContext) (Value, error) {
			value, err := operand(environment, context)
			if err != nil {
				return Value{}, err
			}
			switch operator {
			case token.At:
				return value, nil
			case token.Not:
				logical, ok := value.Logical()
				if !ok {
					return Value{}, fmt.Errorf("%w: 'not' requires logical", ErrTypeMismatch)
				}
				return LogicalValue(!logical), nil
			case token.Plus:
				if _, ok := value.Number(); !ok {
					return Value{}, fmt.Errorf("%w: unary '+' requires number", ErrTypeMismatch)
				}
				return value, nil
			case token.Minus:
				number, ok := value.Number()
				if !ok {
					return Value{}, fmt.Errorf("%w: unary '-' requires number", ErrTypeMismatch)
				}
				return NumberValue(new(big.Rat).Neg(number)), nil
			default:
				return Value{}, fmt.Errorf("%w: unary operator %q", ErrUnsupportedExpression, operator)
			}
		})
	case *ast.BinaryExpr:
		left := e.compileExpressionNode(node.Left)
		right := e.compileExpressionNode(node.Right)
		operator := node.Operator
		return withDepth(func(environment *Environment, context *EvaluationContext) (Value, error) {
			lvalue, err := left(environment, context)
			if err != nil {
				return Value{}, err
			}
			switch operator {
			case token.And:
				logical, ok := lvalue.Logical()
				if !ok {
					return Value{}, fmt.Errorf("%w: 'and' requires logical operands", ErrTypeMismatch)
				}
				if !logical {
					return LogicalValue(false), nil
				}
			case token.Or:
				logical, ok := lvalue.Logical()
				if !ok {
					return Value{}, fmt.Errorf("%w: 'or' requires logical operands", ErrTypeMismatch)
				}
				if logical {
					return LogicalValue(true), nil
				}
			case token.Coalesce:
				if lvalue.Kind() != KindNull {
					return lvalue, nil
				}
			}
			rvalue, err := right(environment, context)
			if err != nil {
				return Value{}, err
			}
			switch operator {
			case token.And, token.Or:
				l, lok := lvalue.Logical()
				r, rok := rvalue.Logical()
				if !lok || !rok {
					return Value{}, fmt.Errorf("%w: logical operators require logical operands", ErrTypeMismatch)
				}
				if operator == token.And {
					return LogicalValue(l && r), nil
				}
				return LogicalValue(l || r), nil
			case token.Coalesce:
				return rvalue, nil
			case token.Plus, token.Minus, token.Star, token.Slash:
				return evaluateArithmetic(operator, lvalue, rvalue)
			case token.Ampersand:
				if lvalue.Kind() == KindList && rvalue.Kind() == KindList {
					return concatListValues(lvalue, rvalue, context)
				}
				l, lok := lvalue.Text()
				r, rok := rvalue.Text()
				if !lok || !rok {
					return Value{}, fmt.Errorf("%w: '&' requires text operands", ErrTypeMismatch)
				}
				return TextValue(l + r), nil
			case token.Assign, token.NotEqual:
				equal, err := valuesEqualWithContext(lvalue, rvalue, context)
				if err != nil {
					return Value{}, err
				}
				if operator == token.NotEqual {
					equal = !equal
				}
				return LogicalValue(equal), nil
			case token.Less, token.LessEq, token.Greater, token.GreaterEq:
				comparison, err := compareValues(lvalue, rvalue)
				if err != nil {
					return Value{}, err
				}
				switch operator {
				case token.Less:
					return LogicalValue(comparison < 0), nil
				case token.LessEq:
					return LogicalValue(comparison <= 0), nil
				case token.Greater:
					return LogicalValue(comparison > 0), nil
				default:
					return LogicalValue(comparison >= 0), nil
				}
			default:
				return Value{}, fmt.Errorf("%w: binary operator %q", ErrUnsupportedExpression, operator)
			}
		})
	default:
		// Keep one authoritative implementation for constructs whose behavior
		// involves lexical scopes, closures, deferred collections, or section state.
		snapshot := expression
		return func(environment *Environment, context *EvaluationContext) (Value, error) {
			return e.EvaluateWithContext(snapshot, environment, context)
		}
	}
}
