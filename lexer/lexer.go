// Package lexer implements the lexical scanner for the Power Query M language.
package lexer

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jilieryuyi/go-m/token"
)

var keywords = map[string]token.Kind{
	"and": token.And, "as": token.As, "each": token.Each, "else": token.Else,
	"error": token.Error, "false": token.False, "if": token.If, "in": token.In,
	"catch": token.Catch,
	"is": token.Is, "let": token.Let, "meta": token.Meta, "not": token.Not,
	"null": token.Null, "or": token.Or, "otherwise": token.Otherwise,
	"section": token.Section, "shared": token.Shared, "then": token.Then,
	"true": token.True, "try": token.Try, "type": token.Type,
}

var intrinsicKeywords = map[string]struct{}{
	"#binary": {}, "#date": {}, "#datetime": {}, "#datetimezone": {},
	"#duration": {}, "#infinity": {}, "#nan": {}, "#sections": {},
	"#shared": {}, "#table": {}, "#time": {},
}

// Lexer scans M source and reports byte offsets with 1-based line/column positions.
type Lexer struct {
	source string
	offset int
	line int
	column int
	pending *token.Token
	lastIntrinsic token.Token
}

// New creates a lexer. Positions begin at line 1, column 1.
func New(source string) *Lexer {
	// Apply the two source-document normalization rules from the M lexical spec.
	if len(source) > 0 && source[len(source)-1] == 0x1a {
		source = source[:len(source)-1]
	}
	if len(source) > 0 {
		last, _ := utf8.DecodeLastRuneInString(source)
		if last != '\r' && last != '\n' && last != '\u2028' && last != '\u2029' {
			source += "\r"
		}
	}
	return &Lexer{source: source, line: 1, column: 1}
}

// NextToken returns the next token. Malformed source is represented by Illegal.
func (l *Lexer) NextToken() token.Token {
	l.skipTrivia()
	if l.pending != nil {
		t := *l.pending
		l.pending = nil
		return t
	}
	start := l.position()
	if l.offset >= len(l.source) {
		return token.Token{Kind: token.EOF, Start: start, End: start}
	}
	r := l.peek()
	if r == utf8.RuneError && l.invalidUTF8() {
		return l.illegalOne(start, "invalid UTF-8 encoding")
	}
	if isIdentifierStart(r) { return l.scanIdentifier(start) }
	if isASCIIDigit(r) { return l.scanNumber(start) }

	switch r {
	case '"':
		return l.scanTextLike(start, token.Text)
	case '#':
		if strings.HasPrefix(l.source[l.offset:], "#!\"") {
			l.advance(); l.advance(); l.advance()
			return l.scanTextBody(start, token.Verbatim)
		}
		if strings.HasPrefix(l.source[l.offset:], "#\"") {
			l.advance()
			return l.scanTextLike(start, token.QuotedIdentifier)
		}
		if l.scanIntrinsic(start) { return l.lastIntrinsic }
		return l.illegalOne(start, "unexpected character #")
	case '+': return l.single(start, token.Plus)
	case '-': return l.single(start, token.Minus)
	case '*': return l.single(start, token.Star)
	case '/': return l.single(start, token.Slash)
	case '&': return l.single(start, token.Ampersand)
	case '@': return l.single(start, token.At)
	case '!': return l.single(start, token.Bang)
	case '?':
		l.advance()
		if l.peek() == '?' { l.advance(); return l.make(token.Coalesce, "??", start) }
		return l.make(token.Question, "?", start)
	case '(': return l.single(start, token.LeftParen)
	case ')': return l.single(start, token.RightParen)
	case '{': return l.single(start, token.LeftBrace)
	case '}': return l.single(start, token.RightBrace)
	case '[': return l.single(start, token.LeftBracket)
	case ']': return l.single(start, token.RightBracket)
	case ',': return l.single(start, token.Comma)
	case ';': return l.single(start, token.Semicolon)
	case '=':
		l.advance()
		if l.peek() == '>' { l.advance(); return l.make(token.FatArrow, "=>", start) }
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
		if isASCIIDigit(l.peekNext()) { return l.scanLeadingDotNumber(start) }
		l.advance()
		if l.peek() == '.' {
			l.advance()
			if l.peek() == '.' { l.advance(); return l.make(token.Ellipsis, "...", start) }
			return l.make(token.DotDot, "..", start)
		}
		return l.make(token.Dot, ".", start)
	default:
		return l.illegalOne(start, fmt.Sprintf("unexpected character %q", r))
	}
}

func (l *Lexer) scanIntrinsic(start token.Position) bool {
	for spelling := range intrinsicKeywords {
		if strings.HasPrefix(l.source[l.offset:], spelling) {
			end := l.offset + len(spelling)
			if end == len(l.source) || !isIdentifierContinue(runeAt(l.source, end)) {
				for l.offset < end { l.advance() }
				l.lastIntrinsic = l.make(token.IntrinsicKeyword, spelling, start)
				return true
			}
		}
	}
	return false
}

func runeAt(s string, offset int) rune {
	r, _ := utf8.DecodeRuneInString(s[offset:])
	return r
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

func (l *Lexer) single(start token.Position, kind token.Kind) token.Token {
	l.advance()
	return l.make(kind, l.source[start.Offset:l.offset], start)
}

func (l *Lexer) scanIdentifier(start token.Position) token.Token {
	begin := l.offset
	for {
		segmentStart := l.offset
		l.advance() // first character of this identifier segment
		for isIdentifierContinue(l.peek()) { l.advance() }
		segment := l.source[segmentStart:l.offset]
		if _, reserved := keywords[segment]; reserved { break }
		// A dotted regular identifier is one lexical identifier in M, not
		// an identifier followed by a standalone dot punctuator. Each
		// segment must independently be an available (non-keyword) identifier.
		if l.peek() != '.' || !isIdentifierStart(l.peekNext()) { break }
		nextStart := l.offset + 1
		nextEnd := nextStart
		for nextEnd < len(l.source) {
			r, size := utf8.DecodeRuneInString(l.source[nextEnd:])
			if !isIdentifierContinue(r) { break }
			nextEnd += size
		}
		if _, reserved := keywords[l.source[nextStart:nextEnd]]; reserved { break }
		l.advance() // dot between identifier segments
	}
	literal := l.source[begin:l.offset]
	kind := token.Identifier
	if k, ok := keywords[literal]; ok { kind = k }
	return l.make(kind, literal, start)
}

func (l *Lexer) scanNumber(start token.Position) token.Token {
	begin := l.offset
	// A hexadecimal prefix is part of a number only when at least one
	// hexadecimal digit follows it. Otherwise tokenize the valid decimal
	// prefix and leave the following identifier characters untouched.
	if l.peek() == '0' && (l.peekNext() == 'x' || l.peekNext() == 'X') {
		hexStart := l.offset + 2
		if hexStart < len(l.source) && isHexDigit(runeAt(l.source, hexStart)) {
			l.advance()
			l.advance()
			for isHexDigit(l.peek()) {
				l.advance()
			}
			return l.make(token.Number, l.source[begin:l.offset], start)
		}
	}

	for isASCIIDigit(l.peek()) {
		l.advance()
	}
	// The decimal grammar requires at least one digit after a decimal point.
	// Do not absorb a trailing dot: it remains a separate punctuator.
	if l.peek() == '.' && isASCIIDigit(l.peekNext()) {
		l.advance()
		for isASCIIDigit(l.peek()) {
			l.advance()
		}
	}
	// An incomplete exponent is not part of the number token. Leave its
	// characters for ordinary identifier/operator tokenization.
	if l.hasCompleteExponent() {
		l.advance()
		if l.peek() == '+' || l.peek() == '-' {
			l.advance()
		}
		for isASCIIDigit(l.peek()) {
			l.advance()
		}
	}
	return l.make(token.Number, l.source[begin:l.offset], start)
}

func (l *Lexer) scanLeadingDotNumber(start token.Position) token.Token {
	begin := l.offset
	l.advance()
	for isASCIIDigit(l.peek()) {
		l.advance()
	}
	if l.hasCompleteExponent() {
		l.advance()
		if l.peek() == '+' || l.peek() == '-' {
			l.advance()
		}
		for isASCIIDigit(l.peek()) {
			l.advance()
		}
	}
	return l.make(token.Number, l.source[begin:l.offset], start)
}

func (l *Lexer) hasCompleteExponent() bool {
	if l.peek() != 'e' && l.peek() != 'E' {
		return false
	}
	next := l.offset + 1 // e/E are ASCII
	if next < len(l.source) && (l.source[next] == '+' || l.source[next] == '-') {
		next++
	}
	return next < len(l.source) && isASCIIDigit(runeAt(l.source, next))
}

func (l *Lexer) scanTextLike(start token.Position, kind token.Kind) token.Token {
	l.advance() // opening quote
	return l.scanTextBody(start, kind)
}

func (l *Lexer) scanTextBody(start token.Position, kind token.Kind) token.Token {
	var b strings.Builder
	for l.offset < len(l.source) {
		r := l.peek()
		if r == utf8.RuneError && l.invalidUTF8() { return l.failTextLiteral(start, "invalid UTF-8 in literal") }
		if r == '"' {
			l.advance()
			if l.peek() == '"' { b.WriteRune('"'); l.advance(); continue }
			return l.make(kind, b.String(), start)
		}
		if r == '#' && l.peekNext() == '(' {
			decoded, err := l.scanEscape()
			if err != "" { return l.failTextLiteral(start, err) }
			b.WriteString(decoded)
			continue
		}
		if !inRuneRanges(r, unicode30Graphic[:]) { return l.failTextLiteral(start, "non-graphic character in literal must use an escape sequence") }
		b.WriteRune(r)
		l.advance()
	}
	return l.make(token.Illegal, "unterminated literal", start)
}

// failTextLiteral consumes the remainder of a malformed quoted literal so
// its contents cannot leak back into the token stream as unrelated code.
func (l *Lexer) failTextLiteral(start token.Position, message string) token.Token {
	for l.offset < len(l.source) {
		if l.peek() != '"' {
			l.advance()
			continue
		}
		l.advance()
		if l.peek() == '"' {
			l.advance() // doubled quote is content, not the terminator
			continue
		}
		break
	}
	return l.make(token.Illegal, message, start)
}

func (l *Lexer) scanEscape() (string, string) {
	l.advance(); l.advance() // #(
	var out strings.Builder
	for {
		begin := l.offset
		for l.offset < len(l.source) && l.peek() != ',' && l.peek() != ')' && l.peek() != '"' { l.advance() }
		part := l.source[begin:l.offset]
		switch part {
		case "cr": out.WriteRune('\r')
		case "lf": out.WriteRune('\n')
		case "tab": out.WriteRune('\t')
		case "#": out.WriteRune('#')
		default:
			if len(part) != 4 && len(part) != 8 { return "", "invalid M character escape" }
			var value uint32
			for i := 0; i < len(part); i++ {
				if !isHexByte(part[i]) { return "", "invalid hexadecimal M character escape" }
				value = value*16 + uint32(hexValue(part[i]))
			}
			if value > utf8.MaxRune || value >= 0xD800 && value <= 0xDFFF {
				return "", "invalid Unicode code point in M escape"
			}
			out.WriteRune(rune(value))
		}
		if l.offset >= len(l.source) { return "", "unterminated M character escape" }
		if l.peek() == ')' { l.advance(); return out.String(), "" }
		if l.peek() != ',' { return "", "invalid M character escape separator" }
		l.advance()
	}
}

func (l *Lexer) skipTrivia() {
	for l.offset < len(l.source) {
		if l.invalidUTF8() {
			l.queueIllegalAtCurrent("invalid UTF-8 encoding")
			return
		}
		if isWhitespace(l.peek()) { l.advance(); continue }
		if strings.HasPrefix(l.source[l.offset:], "//") {
			l.advance(); l.advance()
			for l.offset < len(l.source) && !isNewline(l.peek()) {
				if l.invalidUTF8() {
					l.queueIllegalAtCurrent("invalid UTF-8 encoding in comment")
					continue
				}
				l.advance()
			}
			if l.pending != nil { return }
			continue
		}
		if strings.HasPrefix(l.source[l.offset:], "/*") {
			start := l.position()
			l.advance(); l.advance()
			for l.offset < len(l.source) && !(l.peek() == '*' && l.peekNext() == '/') {
				if l.invalidUTF8() {
					l.queueIllegalAtCurrent("invalid UTF-8 encoding in comment")
					continue
				}
				l.advance()
			}
			if l.offset >= len(l.source) {
				if l.pending == nil {
					t := l.make(token.Illegal, "unterminated delimited comment", start)
					l.pending = &t
				}
				return
			}
			l.advance(); l.advance()
			if l.pending != nil { return }
			continue
		}
		return
	}
}

// queueIllegalAtCurrent records the first malformed byte and consumes it. It
// lets comment scanning finish in its lexical context before reporting the
// error, so text following a malformed comment is not re-tokenized as code.
func (l *Lexer) queueIllegalAtCurrent(message string) {
	start := l.position()
	l.advance()
	if l.pending == nil {
		t := l.make(token.Illegal, message, start)
		l.pending = &t
	}
}

func (l *Lexer) make(kind token.Kind, literal string, start token.Position) token.Token {
	return token.Token{Kind: kind, Literal: literal, Start: start, End: l.position()}
}

func (l *Lexer) illegalOne(start token.Position, message string) token.Token {
	if l.offset < len(l.source) { l.advance() }
	return l.make(token.Illegal, message, start)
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

func (l *Lexer) invalidUTF8() bool {
	if l.offset >= len(l.source) { return false }
	r, size := utf8.DecodeRuneInString(l.source[l.offset:])
	return size == 1 && r == utf8.RuneError
}

func (l *Lexer) advance() rune {
	if l.offset >= len(l.source) { return 0 }
	r, size := utf8.DecodeRuneInString(l.source[l.offset:])
	l.offset += size
	switch r {
	case '\r':
		if l.offset < len(l.source) && l.source[l.offset] == '\n' { l.offset++ }
		l.line++; l.column = 1
	case '\n', '\u0085', '\u2028', '\u2029':
		l.line++; l.column = 1
	default:
		l.column++
	}
	return r
}

func isWhitespace(r rune) bool {
	return inRuneRanges(r, unicode30SpaceSeparator[:]) || r == '\t' || r == '\v' || r == '\f' || isNewline(r)
}
func isNewline(r rune) bool { return r == '\r' || r == '\n' || r == '\u0085' || r == '\u2028' || r == '\u2029' }
func isASCIIDigit(r rune) bool { return r >= '0' && r <= '9' }
func isHexDigit(r rune) bool { return isASCIIDigit(r) || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F' }
func isHexByte(b byte) bool { return b >= '0' && b <= '9' || b >= 'a' && b <= 'f' || b >= 'A' && b <= 'F' }
func hexValue(b byte) byte {
	if b >= '0' && b <= '9' { return b - '0' }
	if b >= 'a' && b <= 'f' { return b - 'a' + 10 }
	return b - 'A' + 10
}
// Unicode category predicates are fixed to Unicode 3.0.0; do not replace
// these lookups with unicode.Is* because Go's tables change between releases.
func isIdentifierStart(r rune) bool {
	return r == '_' || inRuneRanges(r, unicode30IdentifierStart[:])
}

func isIdentifierContinue(r rune) bool {
	return isIdentifierStart(r) || inRuneRanges(r, unicode30IdentifierContinue[:])
}
