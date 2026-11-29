// Package lexer implements the source scanner for the M language.
package lexer

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jilieryuyi/go-m/token"
)

var keywords = map[string]token.Kind{
	"let": token.Let, "in": token.In, "if": token.If,
	"then": token.Then, "else": token.Else, "each": token.Each,
	"error": token.Error, "try": token.Try, "otherwise": token.Otherwise,
	"meta": token.Meta, "not": token.Not, "and": token.And,
	"or": token.Or, "as": token.As, "is": token.Is,
	"type": token.Type, "nullable": token.Nullable,
	"true": token.True, "false": token.False, "null": token.Null,
	"section": token.Section, "shared": token.Shared,
}

// Lexer scans M source while preserving byte offsets and human-readable
// line/column positions. It has no external dependencies.
type Lexer struct {
	source string
	offset int
	line   int
	column int
}

// New creates a lexer for source. Positions begin at line 1, column 1.
func New(source string) *Lexer {
	return &Lexer{source: source, line: 1, column: 1}
}

// NextToken returns the next token. Illegal tokens carry a descriptive literal.
func (l *Lexer) NextToken() token.Token {
	l.skipTrivia()
	start := l.position()
	r := l.peek()
	if r == 0 {
		return token.Token{Kind: token.EOF, Start: start, End: start}
	}

	if isIdentifierStart(r) {
		return l.scanIdentifier(start)
	}
	if unicode.IsDigit(r) {
		return l.scanNumber(start)
	}

	switch r {
	case '"':
		return l.scanText(start)
	case '#':
		l.advance()
		if l.peek() == '"' {
			return l.scanQuotedIdentifier(start)
		}
		return l.make(token.Hash, "#", start)
	case '+':
		l.advance(); return l.make(token.Plus, "+", start)
	case '-':
		l.advance(); return l.make(token.Minus, "-", start)
	case '*':
		l.advance(); return l.make(token.Star, "*", start)
	case '/':
		l.advance(); return l.make(token.Slash, "/", start)
	case '&':
		l.advance(); return l.make(token.Ampersand, "&", start)
	case '@':
		l.advance(); return l.make(token.At, "@", start)
	case '(':
		l.advance(); return l.make(token.LeftParen, "(", start)
	case ')':
		l.advance(); return l.make(token.RightParen, ")", start)
	case '{':
		l.advance(); return l.make(token.LeftBrace, "{", start)
	case '}':
		l.advance(); return l.make(token.RightBrace, "}", start)
	case '[':
		l.advance(); return l.make(token.LeftBracket, "[", start)
	case ']':
		l.advance(); return l.make(token.RightBracket, "]", start)
	case ',':
		l.advance(); return l.make(token.Comma, ",", start)
	case ';':
		l.advance(); return l.make(token.Semicolon, ";", start)
	case ':':
		l.advance(); return l.make(token.Colon, ":", start)
	case '=':
		l.advance()
		if l.peek() == '>' { l.advance(); return l.make(token.FatArrow, "=>", start) }
		if l.peek() == '=' { l.advance(); return l.make(token.Equal, "==", start) }
		return l.make(token.Assign, "=", start)
	case '<':
		l.advance()
		if l.peek() == '=' { l.advance(); return l.make(token.LessEq, "<=", start) }
		if l.peek() == '>' { l.advance(); return l.make(token.NotEqual, "<>", start) }
		return l.make(token.Less, "<", start)
	case '>':
		l.advance()
		if l.peek() == '=' { l.advance(); return l.make(token.GreaterEq, ">=", start) }
		return l.make(token.Greater, ">", start)
	case '.':
		l.advance()
		if l.peek() == '.' {
			l.advance()
			if l.peek() == '.' { l.advance(); return l.make(token.Ellipsis, "...", start) }
			return l.make(token.DotDot, "..", start)
		}
		return l.make(token.Dot, ".", start)
	default:
		l.advance()
		return l.make(token.Illegal, string(r), start)
	}
}

// Scan returns all tokens through EOF.
func (l *Lexer) Scan() []token.Token {
	var result []token.Token
	for {
		t := l.NextToken()
		result = append(result, t)
		if t.Kind == token.EOF { return result }
	}
}

func (l *Lexer) scanIdentifier(start token.Position) token.Token {
	begin := l.offset
	l.advance()
	for isIdentifierContinue(l.peek()) { l.advance() }
	literal := l.source[begin:l.offset]
	kind := token.Identifier
	if k, ok := keywords[literal]; ok { kind = k }
	return l.make(kind, literal, start)
}

func (l *Lexer) scanNumber(start token.Position) token.Token {
	begin := l.offset
	for unicode.IsDigit(l.peek()) { l.advance() }
	if l.peek() == '.' && l.peekNext() != '.' {
		l.advance()
		for unicode.IsDigit(l.peek()) { l.advance() }
	}
	if r := l.peek(); r == 'e' || r == 'E' {
		mark := l.offset
		l.advance()
		if l.peek() == '+' || l.peek() == '-' { l.advance() }
		if !unicode.IsDigit(l.peek()) {
			return l.make(token.Illegal, "malformed exponent in number "+l.source[begin:l.offset], start)
		}
		for unicode.IsDigit(l.peek()) { l.advance() }
		_ = mark
	}
	return l.make(token.Number, l.source[begin:l.offset], start)
}

func (l *Lexer) scanText(start token.Position) token.Token {
	l.advance() // opening quote
	var b strings.Builder
	for {
		r := l.peek()
		if r == 0 {
			return l.make(token.Illegal, "unterminated text literal", start)
		}
		if r == '"' {
			l.advance()
			if l.peek() == '"' { b.WriteRune('"'); l.advance(); continue }
			return l.make(token.Text, b.String(), start)
		}
		b.WriteRune(r)
		l.advance()
	}
}

func (l *Lexer) scanQuotedIdentifier(start token.Position) token.Token {
	l.advance() // opening quote after #
	var b strings.Builder
	for {
		r := l.peek()
		if r == 0 { return l.make(token.Illegal, "unterminated quoted identifier", start) }
		if r == '"' {
			l.advance()
			if l.peek() == '"' { b.WriteRune('"'); l.advance(); continue }
			return l.make(token.QuotedIdentifier, b.String(), start)
		}
		b.WriteRune(r)
		l.advance()
	}
}

func (l *Lexer) skipTrivia() {
	for {
		for isWhitespace(l.peek()) { l.advance() }
		if l.peek() != '/' || l.peekNext() != '/' { return }
		for l.peek() != 0 && l.peek() != '\n' { l.advance() }
	}
}

func (l *Lexer) make(kind token.Kind, literal string, start token.Position) token.Token {
	return token.Token{Kind: kind, Literal: literal, Start: start, End: l.position()}
}

func (l *Lexer) position() token.Position {
	return token.Position{Offset: l.offset, Line: l.line, Column: l.column}
}

func (l *Lexer) peek() rune {
	if l.offset >= len(l.source) { return 0 }
	r, _ := utf8.DecodeRuneInString(l.source[l.offset:])
	return r
}

func (l *Lexer) peekNext() rune {
	if l.offset >= len(l.source) { return 0 }
	_, size := utf8.DecodeRuneInString(l.source[l.offset:])
	next := l.offset + size
	if next >= len(l.source) { return 0 }
	r, _ := utf8.DecodeRuneInString(l.source[next:])
	return r
}

func (l *Lexer) advance() rune {
	if l.offset >= len(l.source) { return 0 }
	r, size := utf8.DecodeRuneInString(l.source[l.offset:])
	l.offset += size
	if r == '\n' { l.line++; l.column = 1 } else { l.column++ }
	return r
}

func isWhitespace(r rune) bool { return r == ' ' || r == '\t' || r == '\r' || r == '\n' }
func isIdentifierStart(r rune) bool { return r == '_' || unicode.IsLetter(r) }
func isIdentifierContinue(r rune) bool { return isIdentifierStart(r) || unicode.IsDigit(r) }
