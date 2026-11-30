package ast

import (
	"testing"

	"github.com/jilieryuyi/go-m/token"
)

func TestNodeSourceSpanIsPreserved(t *testing.T) {
	span := Span{
		Start: token.Position{Offset: 3, Line: 2, Column: 4},
		End:   token.Position{Offset: 8, Line: 2, Column: 9},
	}
	node := &BinaryExpr{
		Base:     Base{Range: span},
		Left:     &Literal{Base: Base{Range: span}, Kind: token.Number, Value: "1"},
		Operator: token.Plus,
		Right:    &Literal{Base: Base{Range: span}, Kind: token.Number, Value: "2"},
	}
	if got := node.GetSpan(); got != span {
		t.Fatalf("span = %#v, want %#v", got, span)
	}
	if got := node.Left.GetSpan(); got != span {
		t.Fatalf("left span = %#v, want %#v", got, span)
	}
}

func TestExpressionAndTypeNodesSatisfyInterfaces(t *testing.T) {
	var _ Expr = (*Identifier)(nil)
	var _ Expr = (*Literal)(nil)
	var _ Expr = (*LetExpr)(nil)
	var _ Expr = (*IfExpr)(nil)
	var _ Expr = (*FunctionExpr)(nil)
	var _ Expr = (*RecordExpr)(nil)
	var _ Expr = (*TryExpr)(nil)
	var _ Expr = (*ListRangeExpr)(nil)
	var _ Expr = (*NotImplementedExpr)(nil)
	var _ Expr = (*SectionAccessExpr)(nil)
	var _ Expr = (*ProjectionExpr)(nil)
	var _ Expr = (*FieldAccessExpr)(nil)
	var _ TypeExpr = (*PrimitiveType)(nil)
	var _ TypeExpr = (*NullableType)(nil)
	var _ TypeExpr = (*TypeFromExpression)(nil)
	var _ Expr = (*TypeValueExpr)(nil)
	var _ TypeExpr = (*FunctionType)(nil)
	var _ Node = (*Program)(nil)
	var _ Node = (*Section)(nil)
}
