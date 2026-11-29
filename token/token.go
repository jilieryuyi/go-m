// Package token defines lexical tokens and source positions for M source code.
package token

import "fmt"

// Kind identifies a lexical token.
type Kind string

const (
	Illegal Kind = "ILLEGAL"
	EOF     Kind = "EOF"

	Identifier       Kind = "IDENTIFIER"
	QuotedIdentifier Kind = "QUOTED_IDENTIFIER"
	Number           Kind = "NUMBER"
	Text             Kind = "TEXT"
	Verbatim         Kind = "VERBATIM"
	IntrinsicKeyword Kind = "INTRINSIC_KEYWORD"

	Let       Kind = "let"
	In        Kind = "in"
	If        Kind = "if"
	Then      Kind = "then"
	Else      Kind = "else"
	Each      Kind = "each"
	Error     Kind = "error"
	Try       Kind = "try"
	Otherwise Kind = "otherwise"
	Meta      Kind = "meta"
	Not       Kind = "not"
	And       Kind = "and"
	Or        Kind = "or"
	As        Kind = "as"
	Is        Kind = "is"
	Type      Kind = "type"
	Nullable  Kind = "nullable"
	True      Kind = "true"
	False     Kind = "false"
	Null      Kind = "null"
	Section   Kind = "section"
	Shared    Kind = "shared"

	Assign    Kind = "="
	NotEqual  Kind = "<>"
	Less      Kind = "<"
	LessEq    Kind = "<="
	Greater   Kind = ">"
	GreaterEq Kind = ">="
	Plus      Kind = "+"
	Minus     Kind = "-"
	Star      Kind = "*"
	Slash     Kind = "/"
	Ampersand Kind = "&"
	FatArrow  Kind = "=>"
	At        Kind = "@"
	Dot       Kind = "."
	DotDot    Kind = ".."
	Ellipsis  Kind = "..."
	Bang Kind = "!"
	Question Kind = "?"
	Coalesce Kind = "??"
	Intrinsic Kind = "INTRINSIC"

	LeftParen    Kind = "("
	RightParen   Kind = ")"
	LeftBrace    Kind = "{"
	RightBrace   Kind = "}"
	LeftBracket  Kind = "["
	RightBracket Kind = "]"
	Comma        Kind = ","
	Semicolon    Kind = ";"
	Colon        Kind = ":"
	Hash         Kind = "#"
)

// Position is a 1-based source location. Offset is a 0-based byte offset.
type Position struct {
	Offset int
	Line   int
	Column int
}

func (p Position) String() string {
	return fmt.Sprintf("%d:%d", p.Line, p.Column)
}

// Token is one lexical item. Literal contains the decoded token payload for
// text and quoted identifiers, and the original spelling for other tokens.
type Token struct {
	Kind    Kind
	Literal string
	Start   Position
	End     Position
}

func (t Token) String() string {
	if t.Literal == "" {
		return string(t.Kind)
	}
	return fmt.Sprintf("%s(%q)", t.Kind, t.Literal)
}
