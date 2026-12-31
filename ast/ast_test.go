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

func TestCloneFunctionExprDetachesNestedMutableNodes(t *testing.T) {
	original := &FunctionExpr{
		Parameters: []*Parameter{{Name: &Identifier{Name: "value"}, Type: &PrimitiveType{Name: "number"}}},
		ReturnType: &PrimitiveType{Name: "number"},
		Body:       &BinaryExpr{Left: &Identifier{Name: "value"}, Right: &Literal{Kind: token.Number, Value: "1"}},
	}
	clone := CloneFunctionExpr(original)
	original.Parameters[0].Name.Name = "changed"
	original.Parameters[0].Type.(*PrimitiveType).Name = "text"
	original.ReturnType.(*PrimitiveType).Name = "text"
	original.Body.(*BinaryExpr).Right.(*Literal).Value = "99"
	if clone.Parameters[0].Name.Name != "value" || clone.Parameters[0].Type.(*PrimitiveType).Name != "number" ||
		clone.ReturnType.(*PrimitiveType).Name != "number" || clone.Body.(*BinaryExpr).Right.(*Literal).Value != "1" {
		t.Fatalf("function clone shares mutable descendants: %#v", clone)
	}
}

func TestCloneTypeExprPreservesNilTableRow(t *testing.T) {
	clone := CloneTypeExpr(&TableType{}).(*TableType)
	if clone.Row != nil {
		t.Fatalf("nil table row became %#v", clone.Row)
	}
}

type unsupportedExpr struct{ Base }

func (*unsupportedExpr) expr() {}

type unsupportedTypeExpr struct{ Base }

func (*unsupportedTypeExpr) typeExpr() {}

func TestCloneExprRejectsUnknownNodeInsteadOfAliasing(t *testing.T) {
	assertPanics(t, func() {
		CloneExpr(&unsupportedExpr{})
	})
}

func TestCloneTypeExprRejectsUnknownNodeInsteadOfAliasing(t *testing.T) {
	assertPanics(t, func() {
		CloneTypeExpr(&unsupportedTypeExpr{})
	})
}

func assertPanics(t *testing.T, fn func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic for unsupported AST node")
		}
	}()
	fn()
}


func TestCloneProgramDetachesExpressionAndSectionTree(t *testing.T) {
	original := &Program{
		Expression: &RecordExpr{Fields: []*RecordField{{
			Name: &Identifier{Name: "root"},
			Value: &Literal{Kind: token.Text, Value: "original"},
		}}},
		Sections: []*Section{{
			Name: &Identifier{Name: "Section"},
			Attributes: &RecordExpr{Fields: []*RecordField{{
				Name: &Identifier{Name: "Documentation"},
				Value: &Literal{Kind: token.Text, Value: "section"},
			}}},
			Members: []*SectionMember{{
				Name: &Identifier{Name: "Member"},
				Shared: true,
				Attributes: &RecordExpr{Fields: []*RecordField{{
					Name: &Identifier{Name: "Tag"},
					Value: &Literal{Kind: token.Text, Value: "member"},
				}}},
				Value: &FunctionExpr{Body: &Literal{Kind: token.Number, Value: "1"}},
			}},
		}},
	}
	clone := CloneProgram(original)

	original.Expression.(*RecordExpr).Fields[0].Name.Name = "changed-root"
	original.Expression.(*RecordExpr).Fields[0].Value.(*Literal).Value = "changed"
	original.Sections[0].Name.Name = "ChangedSection"
	original.Sections[0].Attributes.Fields[0].Value.(*Literal).Value = "changed-section"
	original.Sections[0].Members[0].Name.Name = "ChangedMember"
	original.Sections[0].Members[0].Attributes.Fields[0].Name.Name = "ChangedTag"
	original.Sections[0].Members[0].Value.(*FunctionExpr).Body.(*Literal).Value = "99"

	if got := clone.Expression.(*RecordExpr).Fields[0].Name.Name; got != "root" {
		t.Fatalf("cloned expression name = %q", got)
	}
	if got := clone.Expression.(*RecordExpr).Fields[0].Value.(*Literal).Value; got != "original" {
		t.Fatalf("cloned expression value = %q", got)
	}
	section := clone.Sections[0]
	if section.Name.Name != "Section" || section.Attributes.Fields[0].Value.(*Literal).Value != "section" {
		t.Fatalf("section clone shares mutable descendants: %#v", section)
	}
	member := section.Members[0]
	if member.Name.Name != "Member" || member.Attributes.Fields[0].Name.Name != "Tag" ||
		member.Value.(*FunctionExpr).Body.(*Literal).Value != "1" {
		t.Fatalf("section member clone shares mutable descendants: %#v", member)
	}
}

func TestCloneProgramPreservesNilOptionalNodes(t *testing.T) {
	clone := CloneProgram(&Program{
		Sections: []*Section{nil, {
			Name: &Identifier{Name: "S"},
			Members: []*SectionMember{nil, {
				Name: &Identifier{Name: "M"},
			}},
		}},
	})
	if clone.Sections[0] != nil || clone.Sections[1].Attributes != nil ||
		clone.Sections[1].Members[0] != nil || clone.Sections[1].Members[1].Attributes != nil {
		t.Fatalf("clone did not preserve nil optional nodes: %#v", clone)
	}
}

func TestCloneProgramNil(t *testing.T) {
	if CloneProgram(nil) != nil {
		t.Fatal("CloneProgram(nil) must return nil")
	}
}

func TestCloneExprPreservesTypedNilNodes(t *testing.T) {
	var expression Expr = (*BinaryExpr)(nil)
	clone, ok := CloneExpr(expression).(*BinaryExpr)
	if !ok || clone != nil {
		t.Fatalf("typed nil expression clone = %#v, want typed nil *BinaryExpr", clone)
	}
}

func TestCloneTypeExprPreservesTypedNilNodes(t *testing.T) {
	var expression TypeExpr = (*ListType)(nil)
	clone, ok := CloneTypeExpr(expression).(*ListType)
	if !ok || clone != nil {
		t.Fatalf("typed nil type clone = %#v, want typed nil *ListType", clone)
	}
}
