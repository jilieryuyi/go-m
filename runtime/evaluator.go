package runtime

import (
	stdcontext "context"
	"errors"
	"fmt"
	"math/big"
	"reflect"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/semantic"
	"github.com/jilieryuyi/go-m/token"
)

var (
	ErrNilEnvironment            = errors.New("expression evaluation requires an environment")
	ErrUnsupportedExpression     = errors.New("unsupported M expression")
	ErrInvalidSyntaxExpression   = errors.New("cannot evaluate an expression produced by parser error recovery")
	ErrProgramHasSyntaxErrors    = errors.New("cannot evaluate a program with parser diagnostics")
	ErrProgramHasNoExpression    = errors.New("program does not contain an expression")
	ErrInvalidProgramShape       = errors.New("invalid M program shape")
	ErrInvalidSectionDeclaration = errors.New("invalid section declaration")
	ErrAmbiguousSharedMember     = errors.New("ambiguous shared member")
	ErrAmbiguousGlobalBinding    = errors.New("ambiguous global binding")
	ErrInvalidLinkedDocument     = errors.New("invalid linked M document")
	ErrInvalidEmbeddedDocument   = errors.New("invalid embedded M document")
	ErrInvalidLiteral            = errors.New("invalid M literal")
	ErrTypeMismatch              = errors.New("M value type mismatch")
	ErrDivisionByZero            = errors.New("division by zero")
	ErrListIndexOutOfRange       = errors.New("list index out of range")
	ErrInvalidListRange          = errors.New("invalid list range")
	ErrListTooLarge              = errors.New("list is too large to materialize")
)

// Evaluator evaluates the expression forms supported by the runtime. Unsupported
// AST nodes return an explicit error rather than silently producing a value.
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
	if e == nil {
		return Value{}, fmt.Errorf("nil M evaluator")
	}
	if expression == nil || (reflect.ValueOf(expression).Kind() == reflect.Ptr && reflect.ValueOf(expression).IsNil()) {
		return Value{}, fmt.Errorf("%w: nil expression", ErrUnsupportedExpression)
	}
	if environment == nil {
		return Value{}, ErrNilEnvironment
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	leaveDepth, err := context.enterEvaluationDepth()
	if err != nil {
		return Value{}, err
	}
	defer leaveDepth()

	switch node := expression.(type) {
	case *ast.Literal:
		if node.Kind == token.IntrinsicKeyword {
			value, err := environment.GetWithContext(node.Value, context)
			if err == nil || !errors.Is(err, ErrUnknownBinding) {
				return value, err
			}
			if intrinsic, ok := intrinsicLiteralValue(node.Value); ok {
				return intrinsic, nil
			}
			return Value{}, err
		}
		return evaluateLiteral(node)
	case *ast.MetadataExpr:
		return e.evaluateMetadata(node, environment, context)
	case *ast.TypeValueExpr:
		if node.Type == nil {
			return Value{}, fmt.Errorf("invalid type value expression")
		}
		return TypeValue(semantic.TypeFromAST(node.Type)), nil
	case *ast.AsExpr:
		return e.evaluateTypeAssertion(node.Expression, node.Type, environment, context, true)
	case *ast.IsExpr:
		return e.evaluateTypeAssertion(node.Expression, node.Type, environment, context, false)
	case *ast.Identifier:
		return environment.GetWithContext(node.Name, context)
	case *ast.ParenthesizedExpr:
		return e.EvaluateWithContext(node.Expression, environment, context)
	case *ast.LetExpr:
		return e.evaluateLet(node, environment, context)
	case *ast.IfExpr:
		return e.evaluateIf(node, environment, context)
	case *ast.UnaryExpr:
		return e.evaluateUnary(node, environment, context)
	case *ast.BinaryExpr:
		return e.evaluateBinary(node, environment, context)
	case *ast.FunctionExpr:
		closure, err := NewClosure(node, environment, e)
		if err != nil {
			return Value{}, err
		}
		return FunctionValue(closure), nil
	case *ast.InvokeExpr:
		return e.evaluateInvocation(node, environment, context)
	case *ast.ListExpr:
		return e.evaluateList(node, environment, context)
	case *ast.ListRangeExpr:
		return e.evaluateListRange(node, environment, context)
	case *ast.ItemAccessExpr:
		return e.evaluateItemAccess(node, environment, context)
	case *ast.RecordExpr:
		return e.evaluateRecord(node, environment)
	case *ast.FieldAccessExpr:
		return e.evaluateFieldAccess(node, environment, context)
	case *ast.SectionAccessExpr:
		if node.Member == nil {
			return Value{}, fmt.Errorf("invalid section member selector")
		}
		var section Value
		var err error
		if identifier, ok := node.Section.(*ast.Identifier); ok && identifier != nil {
			section, err = environment.GetWithContext(sectionBindingKey(identifier.Name), context)
		} else {
			section, err = e.EvaluateWithContext(node.Section, environment, context)
		}
		if err != nil {
			return Value{}, err
		}
		value, found, err := section.FieldWithContext(node.Member.Name, context)
		if err != nil {
			return Value{}, err
		}
		if !found {
			return Value{}, fmt.Errorf("%w: section member %q", ErrUnknownBinding, node.Member.Name)
		}
		return value, nil
	case *ast.ProjectionExpr:
		return e.evaluateProjection(node, environment, context)
	case *ast.EachExpr:
		return e.evaluateEach(node, environment)
	case *ast.InvalidExpr:
		return Value{}, ErrInvalidSyntaxExpression
	case *ast.ErrorExpr:
		return e.evaluateError(node, environment, context)
	case *ast.TryExpr:
		return e.evaluateTry(node, environment, context)
	default:
		return Value{}, fmt.Errorf("%w: %T", ErrUnsupportedExpression, expression)
	}
}

// evaluateMetadata implements the M metadata operator. The value expression
// is evaluated before the metadata expression, and metadata must evaluate to
// a record. The resulting value retains its original kind and payload.
func (e *Evaluator) evaluateMetadata(expression *ast.MetadataExpr, environment *Environment, context *EvaluationContext) (Value, error) {
	if expression == nil || expression.Expression == nil || expression.Metadata == nil {
		return Value{}, fmt.Errorf("invalid metadata expression")
	}
	value, err := e.EvaluateWithContext(expression.Expression, environment, context)
	if err != nil {
		return Value{}, err
	}
	metadata, err := e.EvaluateWithContext(expression.Metadata, environment, context)
	if err != nil {
		return Value{}, err
	}
	return value.WithMergedMetadataContext(metadata, context)
}

// evaluateTypeAssertion implements M's postfix `as` and `is` operators.
// Both operators evaluate the value exactly once and use the same structural
// runtime conformance rules as Value.As and Value.Is. The `is` operator
// returns false for a non-conforming value; `as` preserves the original
// value (including metadata and declared type) or reports a type mismatch.
func (e *Evaluator) evaluateTypeAssertion(
	expression ast.Expr,
	typeExpression ast.TypeExpr,
	environment *Environment,
	context *EvaluationContext,
	assert bool,
) (Value, error) {
	if expression == nil || typeExpression == nil {
		return Value{}, fmt.Errorf("invalid M type assertion expression")
	}
	value, err := e.EvaluateWithContext(expression, environment, context)
	if err != nil {
		return Value{}, err
	}
	expected := semantic.TypeFromAST(typeExpression)
	matches, err := valueMatchesType(value, expected, context)
	if err != nil {
		return Value{}, err
	}
	if !assert {
		return LogicalValue(matches), nil
	}
	if !matches {
		return Value{}, fmt.Errorf("%w: value does not conform to %s", ErrTypeMismatch, expected.String())
	}
	return value, nil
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

func (e *Evaluator) evaluateIf(expression *ast.IfExpr, environment *Environment, context *EvaluationContext) (Value, error) {
	condition, err := e.EvaluateWithContext(expression.Condition, environment, context)
	if err != nil {
		return Value{}, err
	}
	logical, ok := condition.Logical()
	if !ok {
		return Value{}, fmt.Errorf("%w: if condition must be logical, got %v", ErrTypeMismatch, condition.Kind())
	}
	if logical {
		return e.EvaluateWithContext(expression.Then, environment, context)
	}
	return e.EvaluateWithContext(expression.Else, environment, context)
}

func (e *Evaluator) evaluateUnary(expression *ast.UnaryExpr, environment *Environment, context *EvaluationContext) (Value, error) {
	value, err := e.EvaluateWithContext(expression.Operand, environment, context)
	if err != nil {
		return Value{}, err
	}
	switch expression.Operator {
	case token.At:
		return value, nil
	case token.Not:
		logical, ok := value.Logical()
		if !ok {
			return Value{}, fmt.Errorf("%w: 'not' requires logical", ErrTypeMismatch)
		}
		return LogicalValue(!logical), nil
	case token.Plus:
		if _, ok := value.Number(); ok {
			return value, nil
		}
		if _, ok := value.Duration(); ok {
			return value, nil
		}
		return Value{}, fmt.Errorf("%w: unary '+' requires number or duration", ErrTypeMismatch)
	case token.Minus:
		if number, ok := value.Number(); ok {
			return NumberValue(new(big.Rat).Neg(number)), nil
		}
		if duration, ok := value.Duration(); ok {
			seconds, _ := duration.Seconds()
			negated, err := DurationFromSeconds(new(big.Rat).Neg(seconds))
			if err != nil {
				return Value{}, err
			}
			return DurationValue(negated)
		}
		return Value{}, fmt.Errorf("%w: unary '-' requires number or duration", ErrTypeMismatch)
	default:
		return Value{}, fmt.Errorf("%w: unary operator %q", ErrUnsupportedExpression, expression.Operator)
	}
}

func (e *Evaluator) evaluateBinary(expression *ast.BinaryExpr, environment *Environment, context *EvaluationContext) (Value, error) {
	left, err := e.EvaluateWithContext(expression.Left, environment, context)
	if err != nil {
		return Value{}, err
	}

	// These operators are intentionally lazy on their right-hand side.
	switch expression.Operator {
	case token.And:
		logical, ok := left.Logical()
		if !ok {
			return Value{}, fmt.Errorf("%w: 'and' requires logical operands", ErrTypeMismatch)
		}
		if !logical {
			return LogicalValue(false), nil
		}
	case token.Or:
		logical, ok := left.Logical()
		if !ok {
			return Value{}, fmt.Errorf("%w: 'or' requires logical operands", ErrTypeMismatch)
		}
		if logical {
			return LogicalValue(true), nil
		}
	case token.Coalesce:
		if left.Kind() != KindNull {
			return left, nil
		}
	}

	right, err := e.EvaluateWithContext(expression.Right, environment, context)
	if err != nil {
		return Value{}, err
	}
	switch expression.Operator {
	case token.And, token.Or:
		l, lok := left.Logical()
		r, rok := right.Logical()
		if !lok || !rok {
			return Value{}, fmt.Errorf("%w: logical operators require logical operands", ErrTypeMismatch)
		}
		if expression.Operator == token.And {
			return LogicalValue(l && r), nil
		}
		return LogicalValue(l || r), nil
	case token.Coalesce:
		return right, nil
	case token.Plus, token.Minus, token.Star, token.Slash:
		return evaluateArithmetic(expression.Operator, left, right)
	case token.Ampersand:
		if left.Kind() == KindList && right.Kind() == KindList {
			return concatListValues(left, right, context)
		}
		if left.IsRecordLike() && right.IsRecordLike() {
			return combineRecordValues([]Value{left, right}, context)
		}
		l, lok := left.Text()
		r, rok := right.Text()
		if !lok || !rok {
			return Value{}, fmt.Errorf("%w: '&' requires operands of the same supported concatenation type", ErrTypeMismatch)
		}
		return TextValue(l + r), nil
	case token.Assign, token.NotEqual:
		equal, err := valuesEqualWithContext(left, right, context)
		if err != nil {
			return Value{}, err
		}
		if expression.Operator == token.NotEqual {
			equal = !equal
		}
		return LogicalValue(equal), nil
	case token.Less, token.LessEq, token.Greater, token.GreaterEq:
		comparison, err := compareValues(left, right)
		if err != nil {
			return Value{}, err
		}
		switch expression.Operator {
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
		return Value{}, fmt.Errorf("%w: binary operator %q", ErrUnsupportedExpression, expression.Operator)
	}
}

func evaluateArithmetic(operator token.Kind, left, right Value) (Value, error) {
	if left.Kind() == KindTemporal || right.Kind() == KindTemporal || left.Kind() == KindDuration || right.Kind() == KindDuration {
		return evaluateTemporalArithmetic(operator, left, right)
	}
	l, lok := left.Number()
	r, rok := right.Number()
	if !lok || !rok {
		return Value{}, fmt.Errorf("%w: arithmetic operators require number operands", ErrTypeMismatch)
	}
	result := new(big.Rat)
	switch operator {
	case token.Plus:
		result.Add(l, r)
	case token.Minus:
		result.Sub(l, r)
	case token.Star:
		result.Mul(l, r)
	case token.Slash:
		if r.Sign() == 0 {
			return Value{}, ErrDivisionByZero
		}
		result.Quo(l, r)
	}
	return NumberValue(result), nil
}

// compareSortableValues is the common scalar ordering used by List and Table
// sorting. It is intentionally separate from compareValues: relational
// operators retain their stricter M expression semantics for null/logical.
func compareValues(left, right Value) (int, error) {
	if left.Kind() == KindDuration {
		l, lok := left.Duration()
		r, rok := right.Duration()
		if !lok || !rok {
			return 0, fmt.Errorf("%w: duration comparison requires duration operands", ErrTypeMismatch)
		}
		ls, _ := l.Seconds()
		rs, _ := r.Seconds()
		return ls.Cmp(rs), nil
	}
	if left.Kind() == KindTemporal {
		return compareTemporalValues(left, right)
	}
	if l, ok := left.Number(); ok {
		r, rok := right.Number()
		if !rok {
			return 0, fmt.Errorf("%w: cannot compare number with kind %d", ErrTypeMismatch, right.Kind())
		}
		return l.Cmp(r), nil
	}
	if l, ok := left.Text(); ok {
		r, rok := right.Text()
		if !rok {
			return 0, fmt.Errorf("%w: cannot compare text with kind %d", ErrTypeMismatch, right.Kind())
		}
		switch {
		case l < r:
			return -1, nil
		case l > r:
			return 1, nil
		default:
			return 0, nil
		}
	}
	return 0, fmt.Errorf("%w: relational comparison is not defined for kind %d", ErrTypeMismatch, left.Kind())
}

// valueEqualityState evaluates structural equality with an explicit work stack.
// Completed child comparisons are removed from the stack, so a transient
// cancellation resumes at the exact unfinished child rather than restarting
// the entire recursive comparison.
const maxValueEqualityDepth = 1024

var ErrValueEqualityDepthLimit = errors.New("M structural equality depth limit exceeded")

type valueEqualityPair struct {
	left  Value
	right Value
	depth int
	// Container cursors are advanced one child at a time. This keeps wide
	// structures from being materialized into a second full slice.
	initialized        bool
	rowCharged         bool
	childFrameReserved bool
	index              int64
	length             int64
	dynamic            bool
	leftReady          bool
	rightReady         bool
	leftDone           bool
	rightDone          bool
	leftValue          Value
	rightValue         Value

	leftTableIterator  TableRowIterator
	rightTableIterator TableRowIterator
	tableSchemaChecked bool
	leftTableReady     bool
	rightTableReady    bool
	leftTableDone      bool
	rightTableDone     bool
	tableLengthMismatch bool
	leftTableRow       Value
	rightTableRow      Value
}

// valueEqualityPairRetainedBytes conservatively accounts for two Value headers,
// cursor/buffer metadata, and pending-stack overhead per equality frame.
const valueEqualityPairRetainedBytes int64 = 768

func (state *valueEqualityState) reservePendingFrame(context *EvaluationContext) error {
	if state.pendingReservation == nil {
		state.pendingReservation = newRetainedByteReservation(context)
	}
	return state.pendingReservation.Reserve(valueEqualityPairRetainedBytes)
}

func (state *valueEqualityState) popPending() error {
	last := len(state.pending) - 1
	if last < 0 {
		return nil
	}
	// Refund the retained frame before mutating the stack. If accounting fails,
	// keep the frame attached so the caller can report the error and Close can
	// retry releasing the still-owned reservation.
	if last > 0 && state.pendingReservation != nil {
		if err := state.pendingReservation.ReleaseBytes(valueEqualityPairRetainedBytes); err != nil {
			return fmt.Errorf("release value equality frame reservation: %w", err)
		}
	}
	state.pending[last] = valueEqualityPair{}
	state.pending = state.pending[:last]
	return nil
}

// closeValueEqualityPairTableIterators attempts both child cursors and
// preserves any iterator that explicitly reports pending cleanup. A completed
// cleanup is detached immediately so a later retry cannot replay it.
func invokeValueEqualityTableIteratorNext(iterator TableRowIterator, context *EvaluationContext) (Value, bool, error) {
	if deferred, ok := iterator.(interface {
		nextDeferredEOF(*EvaluationContext) (Value, bool, error)
	}); ok {
		return invokeTableIteratorNextObserved(iterator, context, false, func() (Value, bool, error) {
			return deferred.nextDeferredEOF(context)
		})
	}
	return invokeTableIteratorNext(iterator, context)
}

func closeValueEqualityPairTableIterators(pair *valueEqualityPair, completedErr *error) error {
	if pair == nil {
		return nil
	}
	var closeErr error
	for _, owner := range []*TableRowIterator{&pair.leftTableIterator, &pair.rightTableIterator} {
		if *owner == nil {
			continue
		}
		iterator := *owner
		err := invokeTableIteratorClose(iterator)
		if err == nil {
			*owner = nil
			// A successful retry is the important recovered-cleanup path: the
			// child may still expose its earlier refund failure so an enclosing
			// owner can remove that exact cause from cached Close history.
			if recovered, ok := iterator.(interface {
				tableIteratorRecoveredReservationCloseDiagnostic() error
			}); ok {
				if diagnostic := recovered.tableIteratorRecoveredReservationCloseDiagnostic(); diagnostic != nil {
					closeErr = removeTableIteratorCloseCause(closeErr, diagnostic)
					*completedErr = removeTableIteratorCloseCause(*completedErr, diagnostic)
				}
			}
			continue
		}
		closeErr = appendTableIteratorCloseError(closeErr, err)
		// Match the shared iterator ownership contract: a child remains owned
		// unless it explicitly proves cleanup is complete. Close panics are
		// one-shot diagnostics and are detached by the shared helper.
		pending, stateErr := retainTableIteratorAfterCloseFailure(iterator, err)
		closeErr = appendTableIteratorCloseError(closeErr, stateErr)
		// Only a child that has completed cleanup contributes a historical
		// diagnostic. A retryable child remains attached to its owner; its
		// current Close error is returned for this attempt but must not become
		// sticky after a later successful retry.
		if !pending {
			completed := joinTableIteratorCloseErrors(err, stateErr)
			*completedErr = appendTableIteratorCloseError(*completedErr, completed)
			*owner = nil
			// Match the shared iterator close helper: a child may return a
			// recovered cleanup diagnostic even though this Close attempt has
			// now completed all ownership release. Cache only diagnostics that
			// remain meaningful after detaching that child. In particular, a
			// LocalGroup refund failure that succeeded on retry must not become
			// permanent Equality cleanup history or poison an enclosing Group.
			if recovered, ok := iterator.(interface {
				tableIteratorRecoveredReservationCloseDiagnostic() error
			}); ok {
				if diagnostic := recovered.tableIteratorRecoveredReservationCloseDiagnostic(); diagnostic != nil {
					closeErr = removeTableIteratorCloseCause(closeErr, diagnostic)
					*completedErr = removeTableIteratorCloseCause(*completedErr, diagnostic)
				}
			}
		}
	}
	return closeErr
}

// hasPendingIteratorCleanup reports whether a nested table cursor still owns
// resources after a failed Close attempt. It intentionally excludes the frame
// reservation, which may remain after a successful comparison until its owner
// performs the normal final Close.
// clearValueEqualityStateCloseAttemptedFromNext advances every retained table
// cursor owned by an interrupted equality comparison to the caller's new
// explicit cleanup boundary.
func clearValueEqualityStateCloseAttemptedFromNext(state *valueEqualityState) {
	if state == nil {
		return
	}
	for i := range state.pending {
		pair := &state.pending[i]
		clearTableIteratorCloseAttemptedFromNext(pair.leftTableIterator)
		clearTableIteratorCloseAttemptedFromNext(pair.rightTableIterator)
	}
}

// pendingCloseAttemptDiagnostic exposes only retryable nested cursor
// cleanup owned by an interrupted equality comparison. Completed child errors
// stay in cleanupErr and must not be retired with a later successful retry.
func (state *valueEqualityState) pendingCloseAttemptDiagnostic() error {
	if state == nil {
		return nil
	}
	var diagnostic error
	for i := range state.pending {
		pair := &state.pending[i]
		diagnostic = appendTableIteratorCloseError(
			diagnostic,
			tableIteratorPendingCloseAttemptDiagnostic(pair.leftTableIterator),
		)
		diagnostic = appendTableIteratorCloseError(
			diagnostic,
			tableIteratorPendingCloseAttemptDiagnostic(pair.rightTableIterator),
		)
	}
	return diagnostic
}

func (state *valueEqualityState) hasPendingIteratorCleanup() bool {
	if state == nil {
		return false
	}
	for i := range state.pending {
		pair := &state.pending[i]
		if pair.leftTableIterator != nil || pair.rightTableIterator != nil {
			return true
		}
	}
	return false
}

// hasPendingCleanup reports whether a nested table cursor or its frame
// reservation still owns resources after a failed Close attempt.
func (state *valueEqualityState) hasPendingCleanup() bool {
	if state == nil {
		return false
	}
	if state.pendingReservation != nil {
		return true
	}
	for i := range state.pending {
		pair := &state.pending[i]
		if pair.leftTableIterator != nil || pair.rightTableIterator != nil {
			return true
		}
	}
	return false
}

// Close releases nested table cursors retained by an interrupted comparison.
// Iterators that advertise pending cleanup remain attached so their owner can
// retry Close; completed-but-diagnostic failures are reported without retaining
// an already-clean resource.
func (state *valueEqualityState) Close() error {
	if state == nil {
		return nil
	}
	var closeErr error
	for i := range state.pending {
		closeErr = errors.Join(closeErr, closeValueEqualityPairTableIterators(&state.pending[i], &state.cleanupErr))
	}
	hasPendingIterator := false
	for i := range state.pending {
		if state.pending[i].leftTableIterator != nil || state.pending[i].rightTableIterator != nil {
			hasPendingIterator = true
			break
		}
	}
	if !hasPendingIterator {
		clear(state.pending)
		state.pending = nil
		if state.pendingReservation != nil {
			if err := state.pendingReservation.Release(); err != nil {
				closeErr = errors.Join(closeErr, err)
			} else {
				state.pendingReservation = nil
			}
		}
	}
	// Return only diagnostics produced by this Close attempt. Completed
	// child failures are retained in cleanupErr for the eventual comparison
	// result, but replaying them here makes a successful cleanup retry appear
	// to fail again after ownership has already been released.
	return closeErr
}

func (state *valueEqualityState) finish(equal bool) {
	closeErr := state.Close()
	state.terminalErr = appendTableIteratorCloseError(state.terminalErr, state.cleanupErr)
	state.terminalErr = appendTableIteratorCloseError(state.terminalErr, closeErr)
	state.cleanupErr = nil
	state.done = true
	// Keep the computed comparison result independently of a transient
	// cleanup interruption. Next publishes it only after cleanup has either
	// completed or its non-transient diagnostic has been reported.
	// Cleanup diagnostics invalidate structural equality even when every
	// resource was eventually released successfully. A comparison whose
	// cursor Close reported a completed diagnostic is not a clean equality.
	state.equal = equal && state.terminalErr == nil
}

type valueEqualityState struct {
	pending                  []valueEqualityPair
	cleanupErr               error
	// pendingEOFCleanupErr retains a non-transient diagnostic from an EOF
	// Close attempt until the same cursor ownership boundary completes.
	pendingEOFCleanupErr     error
	pendingReservation       *retainedByteReservation
	commitListCallbackResult bool
	// Join fallback treats one candidate comparison as a retry boundary. A
	// validating table iterator may already have attempted child Close while
	// returning EOF; defer a retryable EOF cleanup to the next candidate call
	// instead of immediately retrying it during terminalization.
	deferTableEOFCleanupRetry bool
	done                     bool
	equal                    bool
	terminalErr              error
	// terminalErrSticky prevents a retryable cleanup error from being erased
	// after the underlying cleanup succeeds when the comparison itself was
	// already terminal (for example, a peer iterator factory failure).
	terminalErrSticky bool
}

func newValueEqualityState(left, right Value) *valueEqualityState {
	return newValueEqualityStateWithListCallbackCommit(left, right, true)
}

// newValueEqualityStateWithListCallbackCommit lets an owning operator choose
// whether a list producer that cancels its consumer may publish its callback
// result. Join fallback retries the same candidate and must re-enter that
// producer after cancellation; other equality consumers retain the default
// commit-on-cancellation behavior.
func newValueEqualityStateWithListCallbackCommit(left, right Value, commit bool) *valueEqualityState {
	return &valueEqualityState{
		pending:                  []valueEqualityPair{{left: left, right: right}},
		commitListCallbackResult: commit,
	}
}

// newJoinFallbackValueEqualityState gives Join fallback its own candidate
// retry boundary: callback results are not committed on cancellation, and a
// validating table cursor's retryable EOF Close is resumed on the next call.
func newJoinFallbackValueEqualityState(left, right Value) *valueEqualityState {
	state := newValueEqualityStateWithListCallbackCommit(left, right, false)
	state.deferTableEOFCleanupRetry = true
	return state
}

// tableReadError keeps transient table cursor failures resumable while making
// permanent read or EOF cleanup failures terminal and releasing sibling cursors.
func (state *valueEqualityState) tableReadError(err error) (bool, error) {
	if isTransientEvaluationError(err) {
		return false, err
	}
	state.terminalErr = appendTableIteratorCloseError(state.terminalErr, err)
	state.finish(false)
	return false, state.terminalErr
}

// Next advances structural equality without materializing whole Lists or
// Records. Each container frame retains only its current child index.
func (state *valueEqualityState) Next(context *EvaluationContext) (bool, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	if state == nil {
		return false, fmt.Errorf("nil value equality state")
	}
	if state.terminalErr != nil {
		// A comparison may have reached its result before a nested iterator's
		// Close was interrupted by cancellation. In that case the comparison
		// result is durable, while cleanup remains retryable. Do not turn the
		// transient cleanup error into a permanent comparison failure: retry
		// the retained cursors and publish the cached result once ownership is
		// fully released.
		clearValueEqualityStateCloseAttemptedFromNext(state)
		closeErr := state.Close()
		if closeErr != nil {
			state.terminalErr = appendTableIteratorCloseError(state.terminalErr, closeErr)
			return false, state.terminalErr
		}
		if state.done && !state.terminalErrSticky && isTransientEvaluationError(state.terminalErr) && !state.hasPendingCleanup() {
			state.terminalErr = nil
			return state.equal, nil
		}
		return false, state.terminalErr
	}
	if state.done {
		return state.equal, nil
	}
	// Cancellation takes precedence over budget transfer: a canceled
	// evaluation must not move retained ownership or report a destination
	// budget error before honoring its canceled host context.
	if err := context.HostContext().Err(); err != nil {
		return false, err
	}
	// A nested table iterator may have attempted Close while returning EOF
	// from its previous Next call. This invocation is the equality owner's
	// retry boundary: clear the one-shot Next-to-Close handoff before trying
	// to advance or close that retained cursor again.
	clearValueEqualityStateCloseAttemptedFromNext(state)
	if state.pendingReservation != nil {
		if err := state.pendingReservation.Transfer(context); err != nil {
			return false, err
		}
	}
	for len(state.pending) > 0 {
		if err := context.HostContext().Err(); err != nil {
			return false, err
		}
		last := len(state.pending) - 1
		pair := &state.pending[last]
		if pair.depth > maxValueEqualityDepth {
			state.terminalErr = fmt.Errorf("%w: maximum depth %d", ErrValueEqualityDepthLimit, maxValueEqualityDepth)
			state.finish(false)
			return false, state.terminalErr
		}
		if !pair.initialized {
			if !pair.rowCharged {
				if err := context.consumeRows(1); err != nil {
					return false, err
				}
				pair.rowCharged = true
			}
			if pair.left.Kind() != pair.right.Kind() && !(pair.left.IsRecordLike() && pair.right.IsRecordLike()) {
				state.finish(false)
				if state.terminalErr != nil {
					return false, state.terminalErr
				}
				return false, nil
			}
			switch pair.left.Kind() {
			case KindInvalid, KindNull:
				if err := state.popPending(); err != nil {
					state.terminalErr = errors.Join(state.terminalErr, err)
					state.finish(false)
					return false, state.terminalErr
				}
				continue
			case KindLogical:
				left, _ := pair.left.Logical()
				right, _ := pair.right.Logical()
				if err := state.popPending(); err != nil {
					state.terminalErr = errors.Join(state.terminalErr, err)
					state.finish(false)
					return false, state.terminalErr
				}
				if left != right {
					state.finish(false)
					if state.terminalErr != nil {
						return false, state.terminalErr
					}
					return false, nil
				}
				continue
			case KindNumber:
				left, _ := pair.left.Number()
				right, _ := pair.right.Number()
				if err := state.popPending(); err != nil {
					state.terminalErr = errors.Join(state.terminalErr, err)
					state.finish(false)
					return false, state.terminalErr
				}
				if left.Cmp(right) != 0 {
					state.finish(false)
					if state.terminalErr != nil {
						return false, state.terminalErr
					}
					return false, nil
				}
				continue
			case KindTemporal:
				left, leftOK := pair.left.Temporal()
				right, rightOK := pair.right.Temporal()
				equal := false
				if leftOK && rightOK {
					comparison, compareErr := compareTemporalScalars(left, right)
					equal = compareErr == nil && comparison == 0
				}
				if err := state.popPending(); err != nil {
					state.terminalErr = errors.Join(state.terminalErr, err)
					state.finish(false)
					return false, state.terminalErr
				}
				if !equal {
					state.finish(false)
					if state.terminalErr != nil {
						return false, state.terminalErr
					}
					return false, nil
				}
				continue
			case KindDuration:
				left, leftOK := pair.left.Duration()
				right, rightOK := pair.right.Duration()
				equal := leftOK && rightOK
				if equal {
					l, _ := left.Seconds()
					r, _ := right.Seconds()
					equal = l.Cmp(r) == 0
				}
				if err := state.popPending(); err != nil {
					state.terminalErr = errors.Join(state.terminalErr, err)
					state.finish(false)
					return false, state.terminalErr
				}
				if !equal {
					state.finish(false)
					if state.terminalErr != nil {
						return false, state.terminalErr
					}
					return false, nil
				}
				continue
			case KindText:
				left, _ := pair.left.Text()
				right, _ := pair.right.Text()
				if err := state.popPending(); err != nil {
					state.terminalErr = errors.Join(state.terminalErr, err)
					state.finish(false)
					return false, state.terminalErr
				}
				if left != right {
					state.finish(false)
					if state.terminalErr != nil {
						return false, state.terminalErr
					}
					return false, nil
				}
				continue
			case KindType:
				left, leftOK := pair.left.TypeInfo()
				right, rightOK := pair.right.TypeInfo()
				if err := state.popPending(); err != nil {
					state.terminalErr = errors.Join(state.terminalErr, err)
					state.finish(false)
					return false, state.terminalErr
				}
				if !leftOK || !rightOK || !semantic.EqualTypes(left, right) {
					state.finish(false)
					if state.terminalErr != nil {
						return false, state.terminalErr
					}
					return false, nil
				}
				continue
			case KindFunction:
				left, leftOK := pair.left.Function()
				right, rightOK := pair.right.Function()
				equal := leftOK && rightOK && sameCallableIdentity(left, right)
				if err := state.popPending(); err != nil {
					state.terminalErr = errors.Join(state.terminalErr, err)
					state.finish(false)
					return false, state.terminalErr
				}
				if !equal {
					state.finish(false)
					if state.terminalErr != nil {
						return false, state.terminalErr
					}
					return false, nil
				}
				continue
			case KindError:
				left, leftOK := pair.left.Error()
				right, rightOK := pair.right.Error()
				if !leftOK || !rightOK || left.Message != right.Message {
					state.finish(false)
					if state.terminalErr != nil {
						return false, state.terminalErr
					}
					return false, nil
				}
				if err := state.reservePendingFrame(context); err != nil {
					return false, err
				}
				childDepth := pair.depth + 1
				if err := state.popPending(); err != nil {
					state.terminalErr = errors.Join(state.terminalErr, err)
					state.finish(false)
					return false, state.terminalErr
				}
				state.pending = append(state.pending, valueEqualityPair{
					left: left.Reason, right: right.Reason,
					depth: childDepth,
				})
				continue
			case KindList:
				leftLength, leftOK := pair.left.ListLength()
				rightLength, rightOK := pair.right.ListLength()
				if leftOK && rightOK && leftLength != rightLength {
					state.finish(false)
					if state.terminalErr != nil {
						return false, state.terminalErr
					}
					return false, nil
				}
				pair.dynamic = !leftOK || !rightOK
				if !pair.dynamic {
					pair.length = leftLength
				} else {
					// Unknown-length generators are compared with independent
					// indexed cursors and one-item buffers. This avoids materializing
					// either side and preserves a successful read if the other side
					// is interrupted.
					pair.length = -1
				}
				pair.initialized = true
				continue
			case KindTable:
				leftTable, rightTable := pair.left.table, pair.right.table
				if leftTable == nil || rightTable == nil {
					state.finish(false)
					if state.terminalErr != nil {
						return false, state.terminalErr
					}
					return false, nil
				}
				leftColumns, rightColumns := leftTable.columns, rightTable.columns
				if len(leftColumns) != len(rightColumns) {
					state.finish(false)
					if state.terminalErr != nil {
						return false, state.terminalErr
					}
					return false, nil
				}
				if !pair.tableSchemaChecked {
					equalSchema, err := tableSchemasEqualWithContext(leftColumns, rightColumns, context)
					if err != nil {
						return false, err
					}
					if !equalSchema {
						state.finish(false)
						if state.terminalErr != nil {
							return false, state.terminalErr
						}
						return false, nil
					}
					pair.tableSchemaChecked = true
				}
				// A previous right-side factory failure may have left the
				// first cursor with retryable cleanup. Retry that cleanup before
				// opening another left cursor; otherwise a later attempt would
				// overwrite the only reference to the still-owned iterator.
				if pair.leftTableIterator != nil {
					closeErr := closeValueEqualityPairTableIterators(pair, &state.cleanupErr)
					if pair.leftTableIterator != nil {
						return false, closeErr
					}
					// A completed Close diagnostic is historical comparison state,
					// not a reason to abandon a transient iterator-factory failure.
					// Reopen both cursors to finish the comparison; finish(false)
					// still publishes the retained diagnostic and rejects equality.
				}
				leftIterator, err := leftTable.Iterate()
				if err != nil {
					return false, err
				}
				rightIterator, err := rightTable.Iterate()
				if err != nil {
					pair.leftTableIterator = leftIterator
					closeErr := closeValueEqualityPairTableIterators(pair, &state.cleanupErr)
					if pair.leftTableIterator != nil {
						// The right factory failed after the left cursor was opened,
						// and that cursor still owns retryable cleanup. This comparison
						// cannot safely restart: retain a terminal diagnostic and let
						// subsequent Next calls do cleanup only, without reopening
						// either factory or advancing the comparison.
						state.terminalErr = errors.Join(err, closeErr)
						state.terminalErrSticky = true
						state.done = true
						state.equal = false
						return false, state.terminalErr
					}
					// If cleanup completed in this attempt, preserve the existing
					// resumable factory-error behavior. Any completed Close
					// diagnostic remains in cleanupErr and rejects equality if the
					// comparison later reaches its terminal result.
					return false, errors.Join(err, closeErr)
				}
				pair.leftTableIterator, pair.rightTableIterator = leftIterator, rightIterator
				pair.initialized = true
				continue
			case KindRecord, KindEmbeddedDocument:
				leftLength, leftOK := pair.left.RecordFieldCount()
				rightLength, rightOK := pair.right.RecordFieldCount()
				if !leftOK || !rightOK || leftLength != rightLength {
					state.finish(false)
					if state.terminalErr != nil {
						return false, state.terminalErr
					}
					return false, nil
				}
				pair.length = leftLength
				pair.initialized = true
				continue
			default:
				if err := state.popPending(); err != nil {
					state.terminalErr = errors.Join(state.terminalErr, err)
					state.finish(false)
					return false, state.terminalErr
				}
				state.finish(false)
				if state.terminalErr != nil {
					return false, state.terminalErr
				}
				return false, nil
			}
		}

		if pair.left.Kind() == KindList && !pair.dynamic && pair.index >= pair.length {
			if err := state.popPending(); err != nil {
				state.terminalErr = errors.Join(state.terminalErr, err)
				state.finish(false)
				return false, state.terminalErr
			}
			continue
		}
		if pair.left.Kind() == KindList {
			if !pair.leftReady && !pair.leftDone {
				if err := context.consumeRows(1); err != nil {
					return false, err
				}
				var value Value
				var err error
				if state.commitListCallbackResult {
					value, err = pair.left.listItemWithContextCommitCallbackResult(context, pair.index)
				} else {
					value, err = pair.left.listItemWithContextMode(context, pair.index, true)
				}
				if errors.Is(err, ErrListIndexOutOfRange) && pair.dynamic {
					pair.leftDone = true
				} else if err != nil {
					return false, err
				} else {
					pair.leftValue, pair.leftReady = value, true
				}
			}
			if !pair.rightReady && !pair.rightDone {
				if err := context.consumeRows(1); err != nil {
					return false, err
				}
				var value Value
				var err error
				if state.commitListCallbackResult {
					value, err = pair.right.listItemWithContextCommitCallbackResult(context, pair.index)
				} else {
					value, err = pair.right.listItemWithContextMode(context, pair.index, true)
				}
				if errors.Is(err, ErrListIndexOutOfRange) && pair.dynamic {
					pair.rightDone = true
				} else if err != nil {
					return false, err
				} else {
					pair.rightValue, pair.rightReady = value, true
				}
			}
			if pair.dynamic && (pair.leftDone || pair.rightDone) {
				if pair.leftDone && pair.rightDone {
					if err := state.popPending(); err != nil {
						state.terminalErr = errors.Join(state.terminalErr, err)
						state.finish(false)
						return false, state.terminalErr
					}
					continue
				}
				state.finish(false)
				if state.terminalErr != nil {
					return false, state.terminalErr
				}
				return false, nil
			}
		}
		if (pair.left.Kind() == KindRecord || pair.left.Kind() == KindEmbeddedDocument) && pair.index >= pair.length {
			if err := state.popPending(); err != nil {
				state.terminalErr = errors.Join(state.terminalErr, err)
				state.finish(false)
				return false, state.terminalErr
			}
			continue
		}
		if pair.left.Kind() == KindTable {
			if !pair.leftTableReady && !pair.leftTableDone {
				row, ok, err := invokeValueEqualityTableIteratorNext(pair.leftTableIterator, context)
				if err != nil {
					if state.deferTableEOFCleanupRetry &&
						hasTableIteratorCloseAttempted(pair.leftTableIterator) &&
						tableIteratorStableTerminalError(pair.leftTableIterator) == nil {
						if pending, _ := tableIteratorCleanupPendingSafely(pair.leftTableIterator); pending {
							pair.leftTableDone = true
							return false, err
						}
					}
					return state.tableReadError(err)
				}
				if ok {
					pair.leftTableRow, pair.leftTableReady = row, true
				} else {
					pair.leftTableDone = true
				}
			}
			if !pair.rightTableReady && !pair.rightTableDone {
				row, ok, err := invokeValueEqualityTableIteratorNext(pair.rightTableIterator, context)
				if err != nil {
					if state.deferTableEOFCleanupRetry &&
						hasTableIteratorCloseAttempted(pair.rightTableIterator) &&
						tableIteratorStableTerminalError(pair.rightTableIterator) == nil {
						if pending, _ := tableIteratorCleanupPendingSafely(pair.rightTableIterator); pending {
							pair.rightTableDone = true
							return false, err
						}
					}
					return state.tableReadError(err)
				}
				if ok {
					pair.rightTableRow, pair.rightTableReady = row, true
				} else {
					pair.rightTableDone = true
				}
			}
			if pair.leftTableDone != pair.rightTableDone {
				// A table-length mismatch is known as soon as one side reaches
				// EOF, but the sibling cursor must still be drained to EOF before
				// either cursor can be released. Discard any unmatched buffered
				// row and preserve both cursor checkpoints across cleanup retries.
				pair.tableLengthMismatch = true
				pair.leftTableReady = false
				pair.rightTableReady = false
				pair.leftTableRow = Value{}
				pair.rightTableRow = Value{}
				continue
			}
			if pair.leftTableDone && pair.rightTableDone {
				closeErr := closeValueEqualityPairTableIterators(pair, &state.cleanupErr)
				if closeErr != nil {
					pendingCursor := pair.leftTableIterator != nil || pair.rightTableIterator != nil
					// Keep a non-transient EOF Close diagnostic while its owner
					// remains attached. Completed-but-diagnostic cursors have
					// already transferred their history to cleanupErr.
					if pendingCursor && !isTransientEvaluationError(closeErr) {
						state.pendingEOFCleanupErr = appendTableIteratorCloseError(
							state.pendingEOFCleanupErr, closeErr,
						)
					}
					if pendingCursor {
						// Ordinary equality owns this EOF boundary and makes one
						// immediate cleanup retry. Join fallback deliberately defers
						// the retry to its next candidate call.
						if state.deferTableEOFCleanupRetry || isTransientEvaluationError(closeErr) {
							return false, closeErr
						}
						closeErr = closeValueEqualityPairTableIterators(pair, &state.cleanupErr)
						if closeErr != nil {
							return false, closeErr
						}
					}
				}
				if state.pendingEOFCleanupErr != nil {
					// Join fallback deliberately publishes a retryable EOF Close
					// failure as an attempt-local boundary. Once the next candidate
					// call successfully closes the retained cursor, retire that
					// failed attempt instead of poisoning the completed equality
					// result. Other equality consumers retain the historical
					// diagnostic behavior for their immediate cleanup retry.
					if !state.deferTableEOFCleanupRetry {
						state.cleanupErr = appendTableIteratorCloseError(
							state.cleanupErr, state.pendingEOFCleanupErr,
						)
					}
					state.pendingEOFCleanupErr = nil
				}
				mismatch := pair.tableLengthMismatch
				if err := state.popPending(); err != nil {
					state.terminalErr = errors.Join(state.terminalErr, err)
					state.finish(false)
					return false, state.terminalErr
				}
				if mismatch {
					state.finish(false)
					if state.terminalErr != nil {
						return false, state.terminalErr
					}
					return false, nil
				}
				continue
			}
		}
		// Reserve one child frame before advancing the parent cursor. If the
		// reservation fails, the current child and any one-sided dynamic read
		// remain buffered in the parent frame for retry.
		if !pair.childFrameReserved {
			if err := state.reservePendingFrame(context); err != nil {
				return false, err
			}
			pair.childFrameReserved = true
		}
		var childLeft, childRight Value
		if pair.left.Kind() == KindList {
			childLeft, childRight = pair.leftValue, pair.rightValue
			pair.leftReady, pair.rightReady = false, false
			pair.leftValue, pair.rightValue = Value{}, Value{}
		} else if pair.left.Kind() == KindTable {
			childLeft, childRight = pair.leftTableRow, pair.rightTableRow
			pair.leftTableRow, pair.rightTableRow = Value{}, Value{}
			pair.leftTableReady, pair.rightTableReady = false, false
		} else {
			if err := context.consumeRows(1); err != nil {
				return false, err
			}
			leftField, err := pair.left.RecordFieldAtWithContext(pair.index, context)
			if err != nil {
				return false, err
			}
			// M records are unordered collections of uniquely named fields.
			// Compare by name rather than declaration position so equivalent
			// records remain equal after Record.ReorderFields.
			rightValue, found, err := pair.right.FieldWithContext(leftField.Name, context)
			if err != nil {
				return false, err
			}
			if !found {
				state.finish(false)
				if state.terminalErr != nil {
					return false, state.terminalErr
				}
				return false, nil
			}
			childLeft, childRight = leftField.Value, rightValue
		}
		pair.index++
		pair.childFrameReserved = false
		state.pending = append(state.pending, valueEqualityPair{
			left: childLeft, right: childRight, depth: pair.depth + 1,
		})
	}
	state.finish(true)
	if state.terminalErr != nil {
		return false, state.terminalErr
	}
	return true, nil
}

func valuesEqualWithContext(left, right Value, context *EvaluationContext) (bool, error) {
	state := newValueEqualityState(left, right)
	equal, err := state.Next(context)
	if err != nil {
		// This convenience API does not expose the resumable state to its
		// caller. Once it returns an error, no later call can resume these
		// iterators, so close them and release every retained frame reservation.
		state.finish(false)
		err = errors.Join(err, state.terminalErr)
	}
	return equal, err
}

func tableSchemasEqualWithContext(left, right []TableColumn, context *EvaluationContext) (bool, error) {
	const columnIndexEntryBytes int64 = 64
	if int64(len(right)) > int64(^uint64(0)>>1)/columnIndexEntryBytes {
		return false, ErrEvaluationByteLimit
	}
	reservation := newRetainedByteReservation(context)
	if err := reservation.Reserve(int64(len(right)) * columnIndexEntryBytes); err != nil {
		return false, err
	}
	defer reservation.Release()

	rightNames := make(map[string]struct{}, len(right))
	for _, column := range right {
		rightNames[column.Name] = struct{}{}
	}
	for _, column := range left {
		if _, found := rightNames[column.Name]; !found {
			return false, nil
		}
	}
	return true, nil
}

// sameCallableIdentity compares pointer-backed callable objects by identity.
// Value-backed callable implementations have no stable object identity and
// therefore are not considered equal merely because their contents match.
func sameCallableIdentity(left, right Callable) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	leftValue, rightValue := reflect.ValueOf(left), reflect.ValueOf(right)
	if leftValue.Type() != rightValue.Type() || leftValue.Kind() != reflect.Ptr || rightValue.Kind() != reflect.Ptr {
		return false
	}
	// A typed-nil pointer still inhabits a non-nil interface, but it does not
	// identify a callable object and must never compare equal by address zero.
	if leftValue.IsNil() || rightValue.IsNil() {
		return false
	}
	return leftValue.Pointer() == rightValue.Pointer()
}


// knownKindForListItem reports only value kinds that follow directly from an
// expression's syntax. Unknown expressions remain lazy and are never forced
// merely to validate a list-set operation's outer argument shape.
func knownKindForListItem(expression ast.Expr) (Kind, bool) {
	switch node := expression.(type) {
	case *ast.ParenthesizedExpr:
		return knownKindForListItem(node.Expression)
	case *ast.ListExpr, *ast.ListRangeExpr:
		return KindList, true
	case *ast.RecordExpr:
		return KindRecord, true
	case *ast.FunctionExpr:
		return KindFunction, true
	case *ast.TypeValueExpr:
		return KindType, true
	case *ast.Literal:
		switch node.Kind {
		case token.Number:
			return KindNumber, true
		case token.Text, token.Verbatim:
			return KindText, true
		case token.True, token.False:
			return KindLogical, true
		case token.Null:
			return KindNull, true
		}
	}
	return KindInvalid, false
}

func (e *Evaluator) evaluateList(expression *ast.ListExpr, environment *Environment, context *EvaluationContext) (Value, error) {
	// A brace-delimited range is the list itself, not a one-element list
	// containing another list. Keep its compact arithmetic representation.
	if len(expression.Items) == 1 {
		if rangeExpr, ok := expression.Items[0].(*ast.ListRangeExpr); ok {
			return e.evaluateListRange(rangeExpr, environment, context)
		}
	}
	items := make([]*Thunk, len(expression.Items))
	for i, item := range expression.Items {
		if item == nil {
			return Value{}, fmt.Errorf("invalid list item")
		}
		expr := item
		thunk := NewThunk(func(ctx *EvaluationContext) (Value, error) {
			return e.EvaluateWithContext(expr, environment, ctx)
		})
		if kind, known := knownKindForListItem(expr); known {
			thunk.setKnownKind(kind)
		}
		items[i] = thunk
	}
	return lazyListValue(items), nil
}

func (e *Evaluator) evaluateListRange(expression *ast.ListRangeExpr, environment *Environment, context *EvaluationContext) (Value, error) {
	startValue, err := e.EvaluateWithContext(expression.Start, environment, context)
	if err != nil {
		return Value{}, err
	}
	endValue, err := e.EvaluateWithContext(expression.End, environment, context)
	if err != nil {
		return Value{}, err
	}
	return evaluateListRangeBounds(startValue, endValue)
}

// evaluateListRangeBounds is shared by interpreter and compiled execution.
func evaluateListRangeBounds(startValue, endValue Value) (Value, error) {
	startRat, okStart := startValue.Number()
	endRat, okEnd := endValue.Number()
	if !okStart || !okEnd || !startRat.IsInt() || !endRat.IsInt() {
		return Value{}, fmt.Errorf("%w: list range bounds must be integers", ErrInvalidListRange)
	}
	start, end := startRat.Num(), endRat.Num()
	if !start.IsInt64() || !end.IsInt64() || end.Cmp(start) < 0 {
		return Value{}, ErrInvalidListRange
	}
	distance := new(big.Int).Sub(end, start)
	distance.Add(distance, big.NewInt(1))
	if !distance.IsInt64() {
		return Value{}, ErrListTooLarge
	}
	return numericRangeValue(start, distance.Int64()), nil
}
func (e *Evaluator) evaluateItemAccess(expression *ast.ItemAccessExpr, environment *Environment, context *EvaluationContext) (Value, error) {
	target, err := e.EvaluateWithContext(expression.Target, environment, context)
	if err != nil {
		return Value{}, err
	}
	if target.Kind() == KindNull && expression.Optional {
		return NullValue(), nil
	}
	indexValue, err := e.EvaluateWithContext(expression.Item, environment, context)
	if err != nil {
		return Value{}, err
	}
	indexRat, ok := indexValue.Number()
	if !ok || !indexRat.IsInt() || !indexRat.Num().IsInt64() {
		return Value{}, fmt.Errorf("%w: list index must be an integer", ErrTypeMismatch)
	}
	position := indexRat.Num().Int64()
	// A table is indexed by row position and yields that row's record, matching
	// the inferred row type for table item access.
	if table, ok := target.Table(); ok && table != nil {
		item, err := table.rowAt(context, position)
		if err != nil && expression.Optional && errors.Is(err, ErrListIndexOutOfRange) {
			return NullValue(), nil
		}
		return item, err
	}
	item, err := target.ListItem(context, position)
	if err != nil && expression.Optional && errors.Is(err, ErrListIndexOutOfRange) {
		return NullValue(), nil
	}
	return item, err
}

func (e *Evaluator) evaluateInvocation(expression *ast.InvokeExpr, environment *Environment, context *EvaluationContext) (Value, error) {
	functionValue, err := e.EvaluateWithContext(expression.Function, environment, context)
	if err != nil {
		return Value{}, err
	}
	return e.evaluateInvocationWithFunction(expression, environment, context, functionValue, nil)
}

// evaluateInvocationWithFunction is the shared callable dispatch boundary for
// interpreted and compiled call sites. Callers may supply prebuilt argument
// thunks; the binder remains the single authority for named/optional arguments.
func (e *Evaluator) evaluateInvocationWithFunction(expression *ast.InvokeExpr, environment *Environment, context *EvaluationContext, functionValue Value, argumentThunks []*Thunk) (Value, error) {
	callable, ok := functionValue.Function()
	if !ok {
		return Value{}, fmt.Errorf("cannot invoke value of kind %d", functionValue.Kind())
	}
	var err error
	if argumentThunks == nil {
		argumentThunks, err = e.invocationArgumentThunks(expression.Arguments, environment)
		if err != nil {
			return Value{}, err
		}
	}

	if native, ok := callable.(*NativeFunction); ok {
		if native.Lazy != nil {
			ordered, err := bindNativeArgumentThunks(native.Parameters, expression.Arguments, argumentThunks)
			if err != nil {
				return Value{}, err
			}
			return native.InvokeWithThunks(ordered, context)
		}
		// Validate the complete call shape before evaluating any eager
		// argument. A malformed call must not trigger host-visible effects.
		if _, err := bindNativeArgumentThunks(native.Parameters, expression.Arguments, argumentThunks); err != nil {
			return Value{}, err
		}
		arguments := make([]Value, len(argumentThunks))
		for index, thunk := range argumentThunks {
			// Eager native arguments are part of the invocation that owns their
			// evaluation. Inside a callback-completion scope, let that argument
			// thunk publish a result if the native call it evaluates cancels the
			// host context after the argument's work has already begun.
			if context.postCancellationDeferred() {
				arguments[index], err = thunk.ForceWithCallbackCompletion(context)
			} else {
				arguments[index], err = thunk.Force(context)
			}
			if err != nil {
				return Value{}, err
			}
		}
		ordered, supplied, err := bindNativeArgumentsWithPresence(native.Parameters, expression.Arguments, arguments)
		if err != nil {
			return Value{}, err
		}
		instantiated, err := native.InstantiateForArguments(ordered, supplied, context)
		if err != nil {
			return Value{}, err
		}
		return instantiated.invokeWithPresence(ordered, supplied, context)
	}

	if closure, ok := callable.(*Closure); ok {
		ordered, err := bindClosureArgumentThunks(closure.Function().Parameters, expression.Arguments, argumentThunks)
		if err != nil {
			return Value{}, err
		}
		return closure.InvokeWithThunks(ordered, context)
	}

	for _, argument := range expression.Arguments {
		if argument == nil || argument.Value == nil {
			return Value{}, fmt.Errorf("invalid invocation argument")
		}
		if argument.Name != nil {
			return Value{}, fmt.Errorf("named arguments are not supported by this callable")
		}
	}
	arguments := make([]Value, len(argumentThunks))
	for index, thunk := range argumentThunks {
		arguments[index], err = thunk.Force(context)
		if err != nil {
			return Value{}, err
		}
	}
	// Legacy extension callables cannot receive EvaluationContext through
	// Callable.Call. Still account for their activation so a callable that
	// re-enters the evaluator through a captured context cannot bypass the
	// caller's shared depth budget.
	result, invokeErr := invokeLegacyCallableWithContext(callable, arguments, context)
	if invokeErr != nil {
		return Value{}, invokeErr
	}
	if result.Kind() == KindError {
		return Value{}, mErrorFromValue(result)
	}
	return result, nil
}

// inferInvocationArgumentType uses the conservative semantic pass over the
// argument AST. It does not resolve runtime bindings or execute user code;
// unsupported expressions remain Unknown.
func inferInvocationArgumentType(expression ast.Expr) semantic.Type {
	if expression == nil {
		return semantic.UnknownType()
	}
	inference := semantic.InferTypes(&ast.Program{Expression: expression}, nil)
	if inferred, ok := inference.TypeFor(expression); ok {
		return inferred
	}
	return semantic.UnknownType()
}

// invocationArgumentThunks captures argument expressions in source order.
// Each thunk evaluates in the caller's lexical environment and receives the
// active evaluation context when it is forced.
func (e *Evaluator) invocationArgumentThunks(arguments []*ast.Argument, environment *Environment) ([]*Thunk, error) {
	thunks := make([]*Thunk, len(arguments))
	for index, argument := range arguments {
		if argument == nil || argument.Value == nil {
			return nil, fmt.Errorf("invalid invocation argument")
		}
		expression := argument.Value
		staticType := inferInvocationArgumentType(expression)
		thunks[index] = NewTypedThunk(func(context *EvaluationContext) (Value, error) {
			return e.EvaluateWithContext(expression, environment, context)
		}, staticType)
	}
	return thunks, nil
}

// evaluateRecord constructs a record with independently memoized lazy fields.
// Duplicate names are rejected before any field expression is evaluated.
func (e *Evaluator) evaluateRecord(expression *ast.RecordExpr, environment *Environment) (Value, error) {
	fields := make([]LazyRecordField, len(expression.Fields))
	seen := make(map[string]struct{}, len(expression.Fields))
	for i, field := range expression.Fields {
		if field == nil || field.Name == nil || field.Value == nil || field.Name.Name == "" {
			return Value{}, fmt.Errorf("invalid record field")
		}
		name := field.Name.Name
		if _, exists := seen[name]; exists {
			return Value{}, fmt.Errorf("duplicate record field %q", name)
		}
		seen[name] = struct{}{}
		expr := field.Value
		fields[i] = LazyRecordField{Name: name, Thunk: newDepthTransparentThunk(func(ctx *EvaluationContext) (Value, error) {
			return e.EvaluateWithContext(expr, environment, ctx)
		})}
	}
	return lazyRecordValue(fields), nil
}

// evaluateFieldAccess forces only the selected record field.
func (e *Evaluator) evaluateFieldAccess(expression *ast.FieldAccessExpr, environment *Environment, context *EvaluationContext) (Value, error) {
	if expression.Field == nil {
		return Value{}, fmt.Errorf("invalid field selector")
	}
	var target Value
	var err error
	if expression.Implicit {
		target, err = environment.GetWithContext("_", context)
	} else {
		if expression.Target == nil {
			return Value{}, fmt.Errorf("field selector has no target")
		}
		target, err = e.EvaluateWithContext(expression.Target, environment, context)
	}
	if err != nil {
		return Value{}, err
	}
	if target.Kind() == KindNull && expression.Optional {
		return NullValue(), nil
	}
	if target.Kind() == KindTable {
		table, ok := target.Table()
		if !ok {
			return Value{}, ErrTypeMismatch
		}
		if tableColumnIndex(table.columns, expression.Field.Name) >= 0 {
			return table.ColumnValues(expression.Field.Name)
		}
		if expression.Optional {
			return NullValue(), nil
		}
		return Value{}, fmt.Errorf("record field %q not found", expression.Field.Name)
	}
	value, found, err := target.FieldWithContext(expression.Field.Name, context)
	if err != nil {
		return Value{}, err
	}
	if !found {
		if expression.Optional {
			return NullValue(), nil
		}
		return Value{}, fmt.Errorf("record field %q not found", expression.Field.Name)
	}
	return value, nil
}

// evaluateProjection creates a lazy record containing only the requested fields.
func (e *Evaluator) evaluateProjection(expression *ast.ProjectionExpr, environment *Environment, context *EvaluationContext) (Value, error) {
	var target Value
	var err error
	if expression.Implicit {
		target, err = environment.GetWithContext("_", context)
	} else {
		if expression.Target == nil {
			return Value{}, fmt.Errorf("projection has no target")
		}
		target, err = e.EvaluateWithContext(expression.Target, environment, context)
	}
	if err != nil {
		return Value{}, err
	}
	return evaluateProjectionTarget(target, expression.Fields, expression.Optional)
}

// evaluateProjectionTarget constructs a lazy projection from an already
// evaluated record. Both interpreter and compiled plans share this semantic
// boundary so field validation and thunk reuse cannot drift.
func evaluateProjectionTarget(target Value, identifiers []*ast.Identifier, optional bool) (Value, error) {
	if target.Kind() == KindNull && optional {
		return NullValue(), nil
	}
	if target.Kind() != KindRecord && target.Kind() != KindEmbeddedDocument {
		return Value{}, fmt.Errorf("%w: record projection requires a record", ErrTypeMismatch)
	}
	fields := make([]LazyRecordField, 0, len(identifiers))
	seen := make(map[string]struct{}, len(identifiers))
	for _, identifier := range identifiers {
		if identifier == nil || identifier.Name == "" {
			return Value{}, fmt.Errorf("invalid projected field")
		}
		if _, exists := seen[identifier.Name]; exists {
			return Value{}, fmt.Errorf("duplicate projected field %q", identifier.Name)
		}
		seen[identifier.Name] = struct{}{}
		var thunk *Thunk
		if target.lazyFields != nil {
			for _, field := range target.lazyFields {
				if field.Name == identifier.Name {
					thunk = field.Thunk
					break
				}
			}
		} else {
			for _, field := range target.record {
				if field.Name == identifier.Name {
					value := field.Value
					thunk = NewThunk(func(*EvaluationContext) (Value, error) { return value, nil })
					break
				}
			}
		}
		if thunk == nil {
			if optional {
				thunk = NewThunk(func(*EvaluationContext) (Value, error) { return NullValue(), nil })
			} else {
				return Value{}, fmt.Errorf("record field %q not found", identifier.Name)
			}
		}
		fields = append(fields, LazyRecordField{Name: identifier.Name, Thunk: thunk})
	}
	return lazyRecordValue(fields), nil
}

// evaluateEach lowers the M each shorthand to a one-argument closure whose
// parameter is the implicit identifier "_". Implicit field selectors and
// projections resolve that binding at evaluation time, so nested each scopes
// naturally shadow the outer row value.
func (e *Evaluator) evaluateEach(expression *ast.EachExpr, environment *Environment) (Value, error) {
	if expression == nil || expression.Expression == nil {
		return Value{}, fmt.Errorf("invalid each expression")
	}
	span := expression.GetSpan()
	identifier := &ast.Identifier{Base: ast.Base{Range: span}, Name: "_"}
	parameter := &ast.Parameter{Base: ast.Base{Range: span}, Name: identifier}
	function := &ast.FunctionExpr{
		Base:       ast.Base{Range: span},
		Parameters: []*ast.Parameter{parameter},
		Body:       expression.Expression,
	}
	closure, err := NewClosure(function, environment, e)
	if err != nil {
		return Value{}, err
	}
	return FunctionValue(closure), nil
}

// evaluateError creates a typed M error. The reason record is retained intact;
// it is not flattened into a Go error string.
func (e *Evaluator) evaluateError(expression *ast.ErrorExpr, environment *Environment, context *EvaluationContext) (Value, error) {
	var reason Value
	var err error
	if expression.Reason != nil {
		reason, err = e.EvaluateWithContext(expression.Reason, environment, context)
		if err != nil {
			return Value{}, err
		}
	} else {
		reason = NullValue()
	}
	record := reason
	if !record.IsRecordLike() {
		record, err = RecordValue(RecordField{Name: "Reason", Value: reason})
		if err != nil {
			return Value{}, err
		}
	}
	return Value{}, &MError{Record: record}
}

// evaluateTry implements M's try result record and its otherwise/catch forms.
// A failure is converted to an error record only at this boundary; ordinary
// evaluation continues to propagate errors unchanged.
func (e *Evaluator) evaluateTry(expression *ast.TryExpr, environment *Environment, context *EvaluationContext) (Value, error) {
	if expression == nil || expression.Expression == nil {
		return Value{}, fmt.Errorf("invalid try expression")
	}
	value, err := e.EvaluateWithContext(expression.Expression, environment, context)
	if err == nil {
		if expression.Otherwise != nil || expression.Catch != nil {
			return value, nil
		}
		return RecordValue(
			RecordField{Name: "HasError", Value: LogicalValue(false)},
			RecordField{Name: "Value", Value: value},
		)
	}

	// Host cancellation is an execution-control signal, not an M error. It must
	// cross try unchanged so callers can stop work and release resources.
	if errors.Is(err, stdcontext.Canceled) || errors.Is(err, stdcontext.DeadlineExceeded) {
		return Value{}, err
	}

	errorRecord := errorRecordFor(err)
	if expression.Otherwise != nil {
		return e.EvaluateWithContext(expression.Otherwise, environment, context)
	}
	if expression.Catch != nil {
		closure, closureErr := NewClosure(expression.Catch, environment, e)
		if closureErr != nil {
			return Value{}, closureErr
		}
		return closure.InvokeWithContext([]Value{errorRecord}, context)
	}
	return RecordValue(
		RecordField{Name: "HasError", Value: LogicalValue(true)},
		RecordField{Name: "Error", Value: errorRecord},
	)
}

// errorRecordFor preserves explicit M error records and adapts host/runtime
// failures to the standard Reason/Message record shape.
func errorRecordFor(err error) Value {
	var mError *MError
	if errors.As(err, &mError) && mError != nil && mError.Record.IsRecordLike() {
		return mError.Record
	}
	message := TextValue(err.Error())
	record, _ := RecordValue(
		RecordField{Name: "Reason", Value: message},
		RecordField{Name: "Message", Value: message},
	)
	return record
}

// mErrorFromValue promotes a first-class runtime error value returned by a
// native callable into the evaluator's error channel. This keeps the public
// Callable interface source-compatible while ensuring M callers can catch it.
func mErrorFromValue(value Value) *MError {
	if value.Kind() != KindError || value.err == nil {
		return &MError{Record: errorRecordFor(fmt.Errorf("invalid error value"))}
	}
	fields := []RecordField{
		{Name: "Reason", Value: value.err.Reason},
	}
	if value.err.Message != "" {
		fields = append(fields, RecordField{Name: "Message", Value: TextValue(value.err.Message)})
	}
	record, err := RecordValue(fields...)
	if err != nil {
		return &MError{Record: errorRecordFor(err)}
	}
	return &MError{Record: record}
}
