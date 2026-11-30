// Package parser implements a recursive-descent and Pratt parser for M expressions.
package parser

import (
	"fmt"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/lexer"
	"github.com/jilieryuyi/go-m/token"
)

// Diagnostic describes a syntax error at a source position.
type Diagnostic struct {
	Message string
	Span    ast.Span
}

func (d Diagnostic) Error() string {
	return fmt.Sprintf("%s at %s", d.Message, d.Span.Start)
}

// Parser parses M source into an AST.
type Parser struct {
	tokens []token.Token
	index  int
	errors []Diagnostic
	source string
}

// New creates a parser for source. Lexical errors are surfaced as parser diagnostics.
func New(source string) *Parser {
	return &Parser{tokens: lexer.New(source).Scan(), source: source}
}

// Parse parses one complete M expression or section document.
func Parse(source string) (*ast.Program, []Diagnostic) {
	p := New(source)
	program := p.ParseProgram()
	return program, p.Errors()
}

// Errors returns a copy of diagnostics accumulated during parsing.
func (p *Parser) Errors() []Diagnostic {
	result := make([]Diagnostic, len(p.errors))
	copy(result, p.errors)
	return result
}

// ParseProgram parses a single expression and reports trailing tokens.
func (p *Parser) ParseProgram() *ast.Program {
	start := p.current().Start
	expr := p.parseExpression(0)
	program := &ast.Program{Base: ast.Base{Range: ast.Span{Start: start, End: expr.GetSpan().End}}, Expression: expr}
	if p.current().Kind != token.EOF {
		p.report(p.current(), "unexpected token after expression: "+p.current().String())
	}
	return program
}

func (p *Parser) parseExpression(minPrecedence int) ast.Expr {
	left := p.parsePrefix()
	left = p.parsePostfix(left)
	for {
		op := p.current()
		precedence, ok := binaryPrecedence(op.Kind)
		if !ok || precedence < minPrecedence {
			break
		}
		p.advance()
		if op.Kind == token.As || op.Kind == token.Is {
			typ := p.parseType()
			span := ast.Span{Start: left.GetSpan().Start, End: typ.GetSpan().End}
			if op.Kind == token.As {
				left = &ast.AsExpr{Base: ast.Base{Range: span}, Expression: left, Type: typ}
			} else {
				left = &ast.IsExpr{Base: ast.Base{Range: span}, Expression: left, Type: typ}
			}
			continue
		}
		nextMin := precedence + 1
		if isRightAssociative(op.Kind) {
			nextMin = precedence
		}
		right := p.parseExpression(nextMin)
		left = &ast.BinaryExpr{
			Base: ast.Base{Range: ast.Span{Start: left.GetSpan().Start, End: right.GetSpan().End}},
			Left: left, Operator: op.Kind, Right: right,
		}
	}
	if minPrecedence == 0 && p.match(token.Meta) {
		metadata := p.parseExpression(0)
		left = &ast.MetadataExpr{
			Base: ast.Base{Range: ast.Span{Start: left.GetSpan().Start, End: metadata.GetSpan().End}},
			Expression: left, Metadata: metadata,
		}
	}
	return left
}

func (p *Parser) parsePrefix() ast.Expr {
	t := p.current()
	switch t.Kind {
	case token.Illegal:
		p.report(t, t.Literal)
		p.advance()
		return p.badExpr(t)
	case token.Number, token.Text, token.Verbatim, token.IntrinsicKeyword,
		token.True, token.False, token.Null:
		p.advance()
		return &ast.Literal{Base: ast.Base{Range: spanOf(t)}, Kind: t.Kind, Value: t.Literal}
	case token.Identifier, token.QuotedIdentifier:
		p.advance()
		return &ast.Identifier{Base: ast.Base{Range: spanOf(t)}, Name: t.Literal, Quoted: t.Kind == token.QuotedIdentifier}
	case token.LeftParen:
		if p.looksLikeFunction() {
			return p.parseFunction()
		}
		p.advance()
		expr := p.parseExpression(0)
		end := p.expect(token.RightParen, "expected ')' after expression")
		return &ast.ParenthesizedExpr{Base: ast.Base{Range: ast.Span{Start: t.Start, End: end.End}}, Expression: expr}
	case token.Let:
		return p.parseLet()
	case token.If:
		return p.parseIf()
	case token.Each:
		p.advance()
		body := p.parseExpression(0)
		return &ast.EachExpr{Base: ast.Base{Range: ast.Span{Start: t.Start, End: body.GetSpan().End}}, Expression: body}
	case token.Try:
		p.advance()
		body := p.parseExpression(0)
		return &ast.TryExpr{Base: ast.Base{Range: ast.Span{Start: t.Start, End: body.GetSpan().End}}, Expression: body}
	case token.Error:
		p.advance()
		var reason ast.Expr
		if p.current().Kind != token.EOF && p.current().Kind != token.Comma && p.current().Kind != token.RightParen {
			reason = p.parseExpression(8)
		}
		end := t.End
		if reason != nil { end = reason.GetSpan().End }
		return &ast.ErrorExpr{Base: ast.Base{Range: ast.Span{Start: t.Start, End: end}}, Reason: reason}
	case token.Not:
		p.advance()
		operand := p.parseExpression(4)
		return &ast.UnaryExpr{Base: ast.Base{Range: ast.Span{Start: t.Start, End: operand.GetSpan().End}}, Operator: t.Kind, Operand: operand}
	case token.Plus, token.Minus, token.At:
		p.advance()
		operand := p.parseExpression(9)
		return &ast.UnaryExpr{Base: ast.Base{Range: ast.Span{Start: t.Start, End: operand.GetSpan().End}}, Operator: t.Kind, Operand: operand}
	case token.LeftBrace:
		return p.parseList()
	case token.LeftBracket:
		return p.parseRecord()
	case token.FatArrow:
		p.report(t, "unexpected '=>'")
		p.advance()
		return p.badExpr(t)
	default:
		p.report(t, "expected expression, found "+t.String())
		if t.Kind != token.EOF { p.advance() }
		return p.badExpr(t)
	}
}

func (p *Parser) parsePostfix(left ast.Expr) ast.Expr {
	for {
		switch p.current().Kind {
		case token.LeftParen:
			open := p.advance()
			var args []*ast.Argument
			if p.current().Kind != token.RightParen {
				for {
					start := p.current().Start
					var name *ast.Identifier
					if (p.current().Kind == token.Identifier || p.current().Kind == token.QuotedIdentifier) && p.peekToken(1).Kind == token.Assign {
						name = p.parseIdentifier("expected argument name")
						p.advance()
					}
					value := p.parseExpression(0)
					args = append(args, &ast.Argument{Base: ast.Base{Range: ast.Span{Start: start, End: value.GetSpan().End}}, Name: name, Value: value})
					if !p.match(token.Comma) { break }
				}
			}
			end := p.expect(token.RightParen, "expected ')' after arguments")
			left = &ast.InvokeExpr{Base: ast.Base{Range: ast.Span{Start: left.GetSpan().Start, End: end.End}}, Function: left, Arguments: args}
			_ = open
		case token.LeftBrace:
			p.advance()
			item := p.parseExpression(0)
			end := p.expect(token.RightBrace, "expected '}' after item selector")
			left = &ast.ItemAccessExpr{Base: ast.Base{Range: ast.Span{Start: left.GetSpan().Start, End: end.End}}, Target: left, Item: item}
		case token.Dot:
			p.advance()
			field := p.parseIdentifier("expected field name after '.'")
			left = &ast.FieldAccessExpr{Base: ast.Base{Range: ast.Span{Start: left.GetSpan().Start, End: field.GetSpan().End}}, Target: left, Field: field}
		case token.LeftBracket, token.Question:
			optional := p.match(token.Question)
			if !p.match(token.LeftBracket) { return left }
			field := p.parseIdentifier("expected field name in selector")
			end := p.expect(token.RightBracket, "expected ']' after field selector")
			left = &ast.FieldAccessExpr{Base: ast.Base{Range: ast.Span{Start: left.GetSpan().Start, End: end.End}}, Target: left, Field: field, Optional: optional}
		default:
			return left
		}
	}
}


func (p *Parser) looksLikeFunction() bool {
	if p.current().Kind != token.LeftParen { return false }
	depth := 0
	for i := p.index; i < len(p.tokens); i++ {
		switch p.tokens[i].Kind {
		case token.LeftParen:
			depth++
		case token.RightParen:
			depth--
			if depth == 0 {
				j := i + 1
				if j < len(p.tokens) && p.tokens[j].Kind == token.As {
					j++
					if j < len(p.tokens) { j++ }
				}
				return j < len(p.tokens) && p.tokens[j].Kind == token.FatArrow
			}
		case token.EOF:
			return false
		}
	}
	return false
}

func (p *Parser) parseFunction() ast.Expr {
	start := p.expect(token.LeftParen, "expected '(' before function parameters")
	var params []*ast.Parameter
	if p.current().Kind != token.RightParen {
		for {
			paramStart := p.current().Start
			optional := false
			if p.current().Kind == token.Identifier && p.current().Literal == "optional" {
				optional = true
				p.advance()
			}
			name := p.parseIdentifier("expected function parameter name")
			var typ ast.TypeExpr
			if p.match(token.As) { typ = p.parseType() }
			end := name.GetSpan().End
			if typ != nil { end = typ.GetSpan().End }
			params = append(params, &ast.Parameter{Base: ast.Base{Range: ast.Span{Start: paramStart, End: end}}, Name: name, Type: typ, Optional: optional})
			if !p.match(token.Comma) { break }
		}
	}
	p.expect(token.RightParen, "expected ')' after function parameters")
	var returnType ast.TypeExpr
	if p.match(token.As) { returnType = p.parseType() }
	p.expect(token.FatArrow, "expected '=>' after function signature")
	body := p.parseExpression(0)
	return &ast.FunctionExpr{Base: ast.Base{Range: ast.Span{Start: start.Start, End: body.GetSpan().End}}, Parameters: params, ReturnType: returnType, Body: body}
}

func (p *Parser) parseLet() ast.Expr {
	start := p.advance()
	var bindings []*ast.LetBinding
	for {
		name := p.parseIdentifier("expected binding name after let")
		p.expect(token.Assign, "expected '=' after binding name")
		value := p.parseExpression(0)
		bindings = append(bindings, &ast.LetBinding{Base: ast.Base{Range: ast.Span{Start: name.GetSpan().Start, End: value.GetSpan().End}}, Name: name, Value: value})
		if !p.match(token.Comma) { break }
	}
	p.expect(token.In, "expected 'in' after let bindings")
	body := p.parseExpression(0)
	return &ast.LetExpr{Base: ast.Base{Range: ast.Span{Start: start.Start, End: body.GetSpan().End}}, Bindings: bindings, In: body}
}

func (p *Parser) parseIf() ast.Expr {
	start := p.advance()
	condition := p.parseExpression(0)
	p.expect(token.Then, "expected 'then' after if condition")
	thenExpr := p.parseExpression(0)
	p.expect(token.Else, "expected 'else' after then expression")
	elseExpr := p.parseExpression(0)
	return &ast.IfExpr{Base: ast.Base{Range: ast.Span{Start: start.Start, End: elseExpr.GetSpan().End}}, Condition: condition, Then: thenExpr, Else: elseExpr}
}

func (p *Parser) parseList() ast.Expr {
	start := p.advance()
	var items []ast.Expr
	if p.current().Kind != token.RightBrace {
		for {
			items = append(items, p.parseExpression(0))
			if !p.match(token.Comma) { break }
		}
	}
	end := p.expect(token.RightBrace, "expected '}' after list")
	return &ast.ListExpr{Base: ast.Base{Range: ast.Span{Start: start.Start, End: end.End}}, Items: items}
}

func (p *Parser) parseRecord() ast.Expr {
	start := p.advance()
	var fields []*ast.RecordField
	if p.current().Kind != token.RightBracket {
		for {
			name := p.parseIdentifier("expected record field name")
			p.expect(token.Assign, "expected '=' after record field name")
			value := p.parseExpression(0)
			fields = append(fields, &ast.RecordField{Base: ast.Base{Range: ast.Span{Start: name.GetSpan().Start, End: value.GetSpan().End}}, Name: name, Value: value})
			if !p.match(token.Comma) { break }
		}
	}
	end := p.expect(token.RightBracket, "expected ']' after record")
	return &ast.RecordExpr{Base: ast.Base{Range: ast.Span{Start: start.Start, End: end.End}}, Fields: fields}
}

func (p *Parser) parseIdentifier(message string) *ast.Identifier {
	t := p.current()
	if t.Kind != token.Identifier && t.Kind != token.QuotedIdentifier {
		p.report(t, message)
		if t.Kind != token.EOF { p.advance() }
		return &ast.Identifier{Base: ast.Base{Range: spanOf(t)}, Name: t.Literal}
	}
	p.advance()
	return &ast.Identifier{Base: ast.Base{Range: spanOf(t)}, Name: t.Literal, Quoted: t.Kind == token.QuotedIdentifier}
}

func (p *Parser) parseType() ast.TypeExpr {
	t := p.current()
	if t.Kind == token.Identifier || t.Kind == token.IntrinsicKeyword || t.Kind == token.Type {
		p.advance()
		return &ast.PrimitiveType{Base: ast.Base{Range: spanOf(t)}, Name: t.Literal}
	}
	p.report(t, "expected type expression")
	if t.Kind != token.EOF { p.advance() }
	return &ast.PrimitiveType{Base: ast.Base{Range: spanOf(t)}, Name: "any"}
}

func (p *Parser) badExpr(t token.Token) ast.Expr {
	return &ast.Literal{Base: ast.Base{Range: spanOf(t)}, Kind: token.Illegal, Value: t.Literal}
}

func (p *Parser) expect(kind token.Kind, message string) token.Token {
	if p.current().Kind == kind { return p.advance() }
	t := p.current()
	p.report(t, message)
	return token.Token{Kind: kind, Start: t.Start, End: t.Start}
}

func (p *Parser) match(kind token.Kind) bool {
	if p.current().Kind != kind { return false }
	p.advance()
	return true
}

func (p *Parser) peekToken(distance int) token.Token {
	index := p.index + distance
	if index >= len(p.tokens) { return token.Token{Kind: token.EOF} }
	return p.tokens[index]
}

func (p *Parser) current() token.Token {
	if p.index >= len(p.tokens) { return token.Token{Kind: token.EOF} }
	return p.tokens[p.index]
}

func (p *Parser) advance() token.Token {
	t := p.current()
	if p.index < len(p.tokens)-1 { p.index++ }
	return t
}

func (p *Parser) report(t token.Token, message string) {
	p.errors = append(p.errors, Diagnostic{Message: message, Span: spanOf(t)})
}

func spanOf(t token.Token) ast.Span { return ast.Span{Start: t.Start, End: t.End} }

func binaryPrecedence(kind token.Kind) (int, bool) {
	switch kind {
	case token.Coalesce: return 1, true
	case token.Or: return 2, true
	case token.And: return 3, true
	case token.Assign, token.NotEqual: return 4, true
	case token.Less, token.LessEq, token.Greater, token.GreaterEq, token.Is, token.As: return 5, true
	case token.Ampersand: return 6, true
	case token.Plus, token.Minus: return 7, true
	case token.Star, token.Slash: return 8, true
	default: return 0, false
	}
}

func isRightAssociative(kind token.Kind) bool { return kind == token.Coalesce }
