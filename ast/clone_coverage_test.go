package ast

import (
	"testing"

)

// TestCloneExprCoversEveryConcreteNode is the executable coverage matrix for
// the sealed Expr hierarchy. Add a case whenever ast.go gains an Expr node.
func TestCloneExprCoversEveryConcreteNode(t *testing.T) {
	nodes := []struct {
		name string
		node Expr
	}{
		{"Identifier", &Identifier{}},
		{"Literal", &Literal{}},
		{"ParenthesizedExpr", &ParenthesizedExpr{}},
		{"LetExpr", &LetExpr{}},
		{"IfExpr", &IfExpr{}},
		{"UnaryExpr", &UnaryExpr{}},
		{"BinaryExpr", &BinaryExpr{}},
		{"AsExpr", &AsExpr{}},
		{"IsExpr", &IsExpr{}},
		{"TypeValueExpr", &TypeValueExpr{}},
		{"MetadataExpr", &MetadataExpr{}},
		{"EachExpr", &EachExpr{}},
		{"FunctionExpr", &FunctionExpr{}},
		{"InvokeExpr", &InvokeExpr{}},
		{"FieldAccessExpr", &FieldAccessExpr{}},
		{"ProjectionExpr", &ProjectionExpr{}},
		{"ItemAccessExpr", &ItemAccessExpr{}},
		{"ListExpr", &ListExpr{}},
		{"ListRangeExpr", &ListRangeExpr{}},
		{"NotImplementedExpr", &NotImplementedExpr{}},
		{"SectionAccessExpr", &SectionAccessExpr{}},
		{"RecordExpr", &RecordExpr{}},
		{"ErrorExpr", &ErrorExpr{}},
		{"TryExpr", &TryExpr{}},
	}
	for _, test := range nodes {
		t.Run(test.name, func(t *testing.T) {
			clone := CloneExpr(test.node)
			if clone == nil || clone == test.node {
				t.Fatalf("CloneExpr(%T) did not return a distinct node: %#v", test.node, clone)
			}
		})
	}
}

// TestCloneTypeExprCoversEveryConcreteNode is the corresponding TypeExpr
// coverage matrix. Keep it synchronized with ast.go.
func TestCloneTypeExprCoversEveryConcreteNode(t *testing.T) {
	nodes := []struct {
		name string
		node TypeExpr
	}{
		{"PrimitiveType", &PrimitiveType{}},
		{"TypeFromExpression", &TypeFromExpression{}},
		{"NullableType", &NullableType{}},
		{"ListType", &ListType{}},
		{"RecordType", &RecordType{}},
		{"FunctionType", &FunctionType{}},
		{"TableType", &TableType{}},
	}
	for _, test := range nodes {
		t.Run(test.name, func(t *testing.T) {
			clone := CloneTypeExpr(test.node)
			if clone == nil || clone == test.node {
				t.Fatalf("CloneTypeExpr(%T) did not return a distinct node: %#v", test.node, clone)
			}
		})
	}
}

func TestClonePreservesNilAndEmptySlices(t *testing.T) {
	emptyExprs := []Expr{}
	emptyIdentifiers := []*Identifier{}
	emptyParameters := []*Parameter{}
	emptyArguments := []*Argument{}
	emptyFields := []*RecordField{}
	emptyTypeFields := []*RecordTypeField{}
	emptyFunctionParameters := []*FunctionTypeParameter{}
	emptyBindings := []*LetBinding{}

	tests := []struct {
		name string
		node Expr
		check func(Expr) bool
	}{
		{"nil list items", &ListExpr{}, func(e Expr) bool { return e.(*ListExpr).Items == nil }},
		{"empty list items", &ListExpr{Items: emptyExprs}, func(e Expr) bool { return e.(*ListExpr).Items != nil }},
		{"nil let bindings", &LetExpr{}, func(e Expr) bool { return e.(*LetExpr).Bindings == nil }},
		{"empty let bindings", &LetExpr{Bindings: emptyBindings}, func(e Expr) bool { return e.(*LetExpr).Bindings != nil }},
		{"nil invoke arguments", &InvokeExpr{}, func(e Expr) bool { return e.(*InvokeExpr).Arguments == nil }},
		{"empty invoke arguments", &InvokeExpr{Arguments: emptyArguments}, func(e Expr) bool { return e.(*InvokeExpr).Arguments != nil }},
		{"nil projection fields", &ProjectionExpr{}, func(e Expr) bool { return e.(*ProjectionExpr).Fields == nil }},
		{"empty projection fields", &ProjectionExpr{Fields: emptyIdentifiers}, func(e Expr) bool { return e.(*ProjectionExpr).Fields != nil }},
		{"nil record fields", &RecordExpr{}, func(e Expr) bool { return e.(*RecordExpr).Fields == nil }},
		{"empty record fields", &RecordExpr{Fields: emptyFields}, func(e Expr) bool { return e.(*RecordExpr).Fields != nil }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if !test.check(CloneExpr(test.node)) { t.Fatal("nil/empty slice shape changed") }
		})
	}

	function := CloneFunctionExpr(&FunctionExpr{Parameters: emptyParameters})
	if function.Parameters == nil { t.Fatal("empty function parameter slice became nil") }
	function = CloneFunctionExpr(&FunctionExpr{})
	if function.Parameters == nil { t.Fatal("nil function parameter slice did not retain nil") }

	typeClone := CloneTypeExpr(&RecordType{Fields: emptyTypeFields}).(*RecordType)
	if typeClone.Fields == nil { t.Fatal("empty record type fields became nil") }
	typeClone = CloneTypeExpr(&RecordType{}).(*RecordType)
	if typeClone.Fields != nil { t.Fatal("nil record type fields became non-nil") }

	functionType := CloneTypeExpr(&FunctionType{Parameters: emptyFunctionParameters}).(*FunctionType)
	if functionType.Parameters == nil { t.Fatal("empty function type parameters became nil") }
	functionType = CloneTypeExpr(&FunctionType{}).(*FunctionType)
	if functionType.Parameters != nil { t.Fatal("nil function type parameters became non-nil") }

}

func TestCloneProgramAndSectionPreserveNilAndEmptySlices(t *testing.T) {
	program := CloneProgram(&Program{Sections: []*Section{}})
	if program.Sections == nil { t.Fatal("empty Program.Sections became nil") }
	program = CloneProgram(&Program{})
	if program.Sections != nil { t.Fatal("nil Program.Sections became non-nil") }

	section := CloneSection(&Section{Members: []*SectionMember{}})
	if section.Members == nil { t.Fatal("empty Section.Members became nil") }
	section = CloneSection(&Section{})
	if section.Members != nil { t.Fatal("nil Section.Members became non-nil") }
}
