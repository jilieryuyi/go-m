// Package ast defines the abstract syntax tree for Power Query M source.
package ast

import "github.com/jilieryuyi/go-m/token"

// Span identifies a half-open source range. Offsets are byte offsets and
// line/column coordinates follow token.Position's 1-based convention.
type Span struct {
	Start token.Position
	End   token.Position
}

// Node is implemented by every AST node.
type Node interface {
	GetSpan() Span
	node()
}

// Expr is an M expression node.
type Expr interface {
	Node
	expr()
}

// TypeExpr is an M type expression node.
type TypeExpr interface {
	Node
	typeExpr()
}

// Base carries the source range shared by concrete nodes.
type Base struct {
	Range Span
}

func (b Base) GetSpan() Span { return b.Range }
func (Base) node()           {}

// Program is a complete source document. A document may contain ordinary
// expressions or section documents; parsing policy is represented explicitly.
type Program struct {
	Base
	Expression       Expr
	Sections         []*Section
	HasSyntaxErrors  bool
}

func (*Program) node() {}

// Identifier stores the decoded name and its original lexical spelling.
// Quoted distinguishes #"name" from a regular identifier.
type Identifier struct {
	Base
	Name        string
	Quoted      bool
	Generalized bool
}

func (*Identifier) expr() {}

// Literal stores the token kind and decoded value. Number spellings are kept
// intact so numeric interpretation can be performed by semantic/runtime code.
type Literal struct {
	Base
	Kind  token.Kind
	Value string
}

func (*Literal) expr() {}

type ParenthesizedExpr struct {
	Base
	Expression Expr
}

func (*ParenthesizedExpr) expr() {}

type LetBinding struct {
	Base
	Name  *Identifier
	Value Expr
}

type LetExpr struct {
	Base
	Bindings []*LetBinding
	In       Expr
}

func (*LetExpr) expr() {}

type IfExpr struct {
	Base
	Condition Expr
	Then      Expr
	Else      Expr
}

func (*IfExpr) expr() {}

type UnaryExpr struct {
	Base
	Operator token.Kind
	Operand  Expr
}

func (*UnaryExpr) expr() {}

type BinaryExpr struct {
	Base
	Left     Expr
	Operator token.Kind
	Right    Expr
}

func (*BinaryExpr) expr() {}

type AsExpr struct {
	Base
	Expression Expr
	Type       TypeExpr
}

func (*AsExpr) expr() {}

type IsExpr struct {
	Base
	Expression Expr
	Type       TypeExpr
}

func (*IsExpr) expr() {}

// TypeValueExpr constructs a first-class M type value.
type TypeValueExpr struct {
	Base
	Type TypeExpr
}

func (*TypeValueExpr) expr() {}

type MetadataExpr struct {
	Base
	Expression Expr
	Metadata   Expr
}

func (*MetadataExpr) expr() {}

type EachExpr struct {
	Base
	Expression Expr
}

func (*EachExpr) expr() {}

type Parameter struct {
	Base
	Name     *Identifier
	Type     TypeExpr
	Optional bool
}

type FunctionExpr struct {
	Base
	Parameters []*Parameter
	ReturnType TypeExpr
	Body       Expr
}

func (*FunctionExpr) expr() {}

type Argument struct {
	Base
	Name  *Identifier
	Value Expr
}

type InvokeExpr struct {
	Base
	Function  Expr
	Arguments []*Argument
}

func (*InvokeExpr) expr() {}

type FieldAccessExpr struct {
	Base
	Target   Expr
	Field    *Identifier
	Optional bool
	Implicit bool
}

type ProjectionExpr struct {
	Base
	Target   Expr
	Fields   []*Identifier
	Optional bool
	Implicit bool
}

func (*ProjectionExpr) expr() {}

func (*FieldAccessExpr) expr() {}

type ItemAccessExpr struct {
	Base
	Target   Expr
	Item     Expr
	Optional bool
}

func (*ItemAccessExpr) expr() {}

type ListExpr struct {
	Base
	Items []Expr
}

type ListRangeExpr struct {
	Base
	Start Expr
	End   Expr
}

func (*ListRangeExpr) expr() {}

type NotImplementedExpr struct {
	Base
}

func (*NotImplementedExpr) expr() {}

type SectionAccessExpr struct {
	Base
	Section Expr
	Member  *Identifier
}

func (*SectionAccessExpr) expr() {}

func (*ListExpr) expr() {}

type RecordField struct {
	Base
	Name     *Identifier
	Value    Expr
	Optional bool
}

type RecordExpr struct {
	Base
	Fields []*RecordField
}

func (*RecordExpr) expr() {}

type ErrorExpr struct {
	Base
	Reason Expr
}

func (*ErrorExpr) expr() {}

// InvalidExpr marks a source expression that could not be parsed. It is not
// the M language's error expression and must never be evaluated as one.
type InvalidExpr struct {
	Base
}

func (*InvalidExpr) expr() {}

type TryExpr struct {
	Base
	Expression Expr
	Otherwise  Expr
	Catch      *FunctionExpr
}

func (*TryExpr) expr() {}

// PrimitiveType represents any primitive or intrinsic type name, such as
// number, text, logical, date, table, or function.
// TypeVariable is an explicit generic type-variable reference, written as
// `typevar T` in a type annotation. Its name is scoped by the enclosing
// generic function signature during semantic analysis.
type TypeVariable struct {
	Base
	Name string
}

func (*TypeVariable) typeExpr() {}

type PrimitiveType struct {
	Base
	Name string
}

func (*PrimitiveType) typeExpr() {}

type TypeFromExpression struct {
	Base
	Expression Expr
}

func (*TypeFromExpression) typeExpr() {}

type NullableType struct {
	Base
	Inner TypeExpr
}

func (*NullableType) typeExpr() {}

type ListType struct {
	Base
	Item TypeExpr
}

func (*ListType) typeExpr() {}

type RecordTypeField struct {
	Base
	Name     *Identifier
	Type     TypeExpr
	Optional bool
}

type RecordType struct {
	Base
	Fields []*RecordTypeField
	Open   bool
}

func (*RecordType) typeExpr() {}

type FunctionType struct {
	Base
	Parameters []*FunctionTypeParameter
	Return     TypeExpr
}

type FunctionTypeParameter struct {
	Base
	Name     *Identifier
	Type     TypeExpr
	Optional bool
}

func (*FunctionType) typeExpr() {}

type TableType struct {
	Base
	Row *RecordType
}

func (*TableType) typeExpr() {}

// Section is a top-level M section declaration.
type Section struct {
	Base
	Attributes *RecordExpr
	Name       *Identifier
	Members    []*SectionMember
}

func (*Section) node() {}

type SectionMember struct {
	Base
	Attributes *RecordExpr
	Name       *Identifier
	Shared     bool
	Value      Expr
}

func (*SectionMember) node() {}
