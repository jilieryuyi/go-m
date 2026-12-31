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
	depth  int
}

// MaxParseDepth bounds recursive grammar nesting so untrusted source cannot
// exhaust the Go stack. The limit applies to expressions and type expressions.
const MaxParseDepth = 256

// isParserRecoveryBoundary identifies tokens owned by an enclosing grammar
// production. Depth-limit recovery must not consume these synchronization points.
func isParserRecoveryBoundary(kind token.Kind) bool {
	switch kind {
	case token.Comma, token.Semicolon, token.RightParen,
		token.RightBracket, token.RightBrace, token.EOF,
		token.In, token.Then, token.Else, token.Otherwise, token.Catch:
		return true
	default:
		return false
	}
}

func (p *Parser) reportMaximumDepth(t token.Token) {
	p.report(t, fmt.Sprintf("maximum parser nesting depth (%d) exceeded", MaxParseDepth))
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

// ParseProgram parses either an expression document or a section document.
func (p *Parser) ParseProgram() *ast.Program {
	start := p.current().Start
	var program *ast.Program
	if p.current().Kind == token.Section || p.literalAttributesFollowedBy(token.Section) {
		program = p.parseSectionDocument(start)
	} else {
		expr := p.parseExpression(0)
		program = &ast.Program{Base: ast.Base{Range: ast.Span{Start: start, End: expr.GetSpan().End}}, Expression: expr}
		if p.current().Kind != token.EOF {
			p.report(p.current(), "unexpected token after expression: "+p.current().String())
		}
	}
	program.HasSyntaxErrors = len(p.errors) != 0
	return program
}

func (p *Parser) parseSectionDocument(start token.Position) *ast.Program {
	program := &ast.Program{}
	end := start
	for p.current().Kind != token.EOF {
		if p.current().Kind != token.Section && !p.literalAttributesFollowedBy(token.Section) {
			p.report(p.current(), "expected section declaration")
			p.synchronizeSection()
			continue
		}
		// Duplicate section names are a semantic diagnostic: the parser keeps
		// every declaration so the semantic model can report the collision and
		// still resolve references against the first declaration.
		section := p.parseSection()
		program.Sections = append(program.Sections, section)
		end = section.GetSpan().End
	}
	program.Base = ast.Base{Range: ast.Span{Start: start, End: end}}
	return program
}

func (p *Parser) parseSection() *ast.Section {
	start := p.current().Start
	var attributes *ast.RecordExpr
	if p.literalAttributesFollowedBy(token.Section) {
		attributes = p.parseLiteralAttributes()
	}
	p.expect(token.Section, "expected 'section'")
	name := p.parseIdentifier("expected section name")
	semicolon := p.expect(token.Semicolon, "expected ';' after section name")
	end := semicolon.End
	section := &ast.Section{Attributes: attributes, Name: name}

	for p.current().Kind != token.EOF && p.current().Kind != token.Section &&
		!p.literalAttributesFollowedBy(token.Section) {
		before := p.index
		member := p.parseSectionMember()
		if member != nil {
			// Duplicate member names inside one section are a semantic
			// diagnostic, matching duplicate section names.
			section.Members = append(section.Members, member)
			end = member.GetSpan().End
		}
		if p.index == before {
			p.synchronizeSection()
		}
	}
	section.Base = ast.Base{Range: ast.Span{Start: start, End: end}}
	return section
}

func (p *Parser) parseSectionMember() *ast.SectionMember {
	start := p.current().Start
	var attributes *ast.RecordExpr
	if p.literalAttributesFollowedBy(token.Shared, token.Identifier, token.QuotedIdentifier) {
		attributes = p.parseLiteralAttributes()
		start = attributes.GetSpan().Start
	}
	shared := p.match(token.Shared)
	name := p.parseIdentifier("expected section member name")
	p.expect(token.Assign, "expected '=' after section member name")
	value := p.parseExpression(0)
	end := p.expect(token.Semicolon, "expected ';' after section member expression")
	return &ast.SectionMember{
		Base:       ast.Base{Range: ast.Span{Start: start, End: end.End}},
		Attributes: attributes, Name: name, Shared: shared, Value: value,
	}
}

func (p *Parser) parseLiteralAttributes() *ast.RecordExpr {
	expression := p.parseRecord()
	attributes, ok := expression.(*ast.RecordExpr)
	if !ok {
		return &ast.RecordExpr{Base: ast.Base{Range: expression.GetSpan()}}
	}
	for _, field := range attributes.Fields {
		if !isLiteralAttributeValue(field.Value) {
			p.report(token.Token{Kind: token.Illegal, Start: field.Value.GetSpan().Start, End: field.Value.GetSpan().End},
				"literal attribute values must be literals, lists or records of literals")
		}
	}
	return attributes
}

func isLiteralAttributeValue(expr ast.Expr) bool {
	switch value := expr.(type) {
	case *ast.Literal:
		return true
	case *ast.RecordExpr:
		for _, field := range value.Fields {
			if !isLiteralAttributeValue(field.Value) {
				return false
			}
		}
		return true
	case *ast.ListExpr:
		for _, item := range value.Items {
			if !isLiteralAttributeValue(item) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func (p *Parser) literalAttributesFollowedBy(kinds ...token.Kind) bool {
	if p.current().Kind != token.LeftBracket {
		return false
	}
	depth := 0
	closeIndex := -1
	for i := p.index; i < len(p.tokens); i++ {
		switch p.tokens[i].Kind {
		case token.LeftBracket:
			depth++
		case token.RightBracket:
			depth--
			if depth == 0 {
				closeIndex = i
				i = len(p.tokens)
			}
		case token.EOF:
			return false
		}
	}
	if closeIndex < 0 || closeIndex+1 >= len(p.tokens) {
		return false
	}
	next := p.tokens[closeIndex+1].Kind
	for _, kind := range kinds {
		if next == kind {
			return true
		}
	}
	return false
}

func (p *Parser) synchronizeSection() {
	for p.current().Kind != token.EOF && p.current().Kind != token.Section {
		if p.match(token.Semicolon) {
			return
		}
		p.advance()
	}
}

func (p *Parser) parseExpression(minPrecedence int) ast.Expr {
	if p.depth >= MaxParseDepth {
		t := p.current()
		p.reportMaximumDepth(t)
		if !isParserRecoveryBoundary(t.Kind) {
			p.advance()
		}
		return p.badExpr(t)
	}
	p.depth++
	defer func() { p.depth-- }()
	left := p.parsePrefix()
	left = p.parsePostfix(left)
	for {
		op := p.current()
		precedence, ok := binaryPrecedence(op.Kind)
		if !ok || precedence < minPrecedence {
			break
		}
		p.advance()
		if op.Kind == token.Meta {
			metadata := p.parseExpression(precedence + 1)
			left = &ast.MetadataExpr{
				Base:       ast.Base{Range: ast.Span{Start: left.GetSpan().Start, End: metadata.GetSpan().End}},
				Expression: left, Metadata: metadata,
			}
			continue
		}
		if op.Kind == token.As || op.Kind == token.Is {
			typ := p.parseTypeOperatorOperand()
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
	case token.Identifier, token.QuotedIdentifier, token.Shared:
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
	case token.Type:
		start := t
		typ := p.parseType()
		return &ast.TypeValueExpr{Base: ast.Base{Range: ast.Span{Start: start.Start, End: typ.GetSpan().End}}, Type: typ}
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
		var otherwise ast.Expr
		var catchFn *ast.FunctionExpr
		end := body.GetSpan().End
		if p.match(token.Otherwise) {
			otherwise = p.parseExpression(0)
			end = otherwise.GetSpan().End
		} else if p.match(token.Catch) {
			if p.current().Kind != token.LeftParen {
				p.report(p.current(), "expected catch function after 'catch'")
			} else if fn, ok := p.parseFunction().(*ast.FunctionExpr); ok {
				catchFn = fn
				end = fn.GetSpan().End
			}
		}
		return &ast.TryExpr{Base: ast.Base{Range: ast.Span{Start: t.Start, End: end}}, Expression: body, Otherwise: otherwise, Catch: catchFn}
	case token.Error:
		p.advance()
		var reason ast.Expr
		if p.current().Kind != token.EOF && p.current().Kind != token.Comma && p.current().Kind != token.RightParen {
			reason = p.parseExpression(8)
		}
		end := t.End
		if reason != nil {
			end = reason.GetSpan().End
		}
		return &ast.ErrorExpr{Base: ast.Base{Range: ast.Span{Start: t.Start, End: end}}, Reason: reason}
	case token.Not, token.Plus, token.Minus:
		p.advance()
		operand := p.parseExpression(11)
		return &ast.UnaryExpr{Base: ast.Base{Range: ast.Span{Start: t.Start, End: operand.GetSpan().End}}, Operator: t.Kind, Operand: operand}
	case token.At:
		p.advance()
		identifier := p.parseIdentifier("expected identifier after '@'")
		return &ast.UnaryExpr{Base: ast.Base{Range: ast.Span{Start: t.Start, End: identifier.GetSpan().End}}, Operator: t.Kind, Operand: identifier}
	case token.LeftBrace:
		return p.parseList()
	case token.LeftBracket:
		if p.looksLikeImplicitFieldAccess() {
			return p.parseImplicitFieldAccess()
		}
		return p.parseRecord()
	case token.Ellipsis:
		p.advance()
		return &ast.NotImplementedExpr{Base: ast.Base{Range: spanOf(t)}}
	case token.FatArrow:
		p.report(t, "unexpected '=>'")
		p.advance()
		return p.badExpr(t)
	default:
		p.report(t, "expected expression, found "+t.String())
		// Leave delimiters and clause keywords to the enclosing production.
		// This is essential for trailing commas and missing operands.
		if !isParserRecoveryBoundary(t.Kind) {
			p.advance()
		}
		return p.badExpr(t)
	}
}

func (p *Parser) parsePostfix(left ast.Expr) ast.Expr {
	for {
		switch p.current().Kind {
		case token.LeftParen:
			p.advance()
			var args []*ast.Argument
			seenNamedArguments := make(map[string]struct{})
			if p.current().Kind != token.RightParen {
				for {
					start := p.current().Start
					var name *ast.Identifier
					if (p.current().Kind == token.Identifier || p.current().Kind == token.QuotedIdentifier) && p.peekToken(1).Kind == token.Assign {
						name = p.parseIdentifier("expected argument name")
						p.advance()
						p.reportDuplicateIdentifier(name, seenNamedArguments, "named argument")
					}
					value := p.parseExpression(0)
					args = append(args, &ast.Argument{Base: ast.Base{Range: ast.Span{Start: start, End: value.GetSpan().End}}, Name: name, Value: value})
					if !p.match(token.Comma) {
						break
					}
				}
			}
			end := p.expect(token.RightParen, "expected ')' after arguments")
			left = &ast.InvokeExpr{Base: ast.Base{Range: ast.Span{Start: left.GetSpan().Start, End: end.End}}, Function: left, Arguments: args}
		case token.LeftBrace:
			p.advance()
			item := p.parseExpression(0)
			end := p.expect(token.RightBrace, "expected '}' after item selector")
			optional := p.match(token.Question)
			endSpan := end.End
			if optional {
				endSpan = p.peekToken(-1).End
			}
			left = &ast.ItemAccessExpr{Base: ast.Base{Range: ast.Span{Start: left.GetSpan().Start, End: endSpan}}, Target: left, Item: item, Optional: optional}
		case token.Bang:
			if leftID, ok := left.(*ast.Identifier); ok {
				p.advance()
				member := p.parseIdentifier("expected section member after '!'")
				left = &ast.SectionAccessExpr{Base: ast.Base{Range: ast.Span{Start: leftID.GetSpan().Start, End: member.GetSpan().End}}, Section: left, Member: member}
			} else {
				return left
			}
		case token.Dot:
			// The lexer folds dotted regular identifiers into a single token,
			// so a surviving dot is the member selector of M source such as
			// `Table.First(table).id`.
			p.advance()
			field := p.parseGeneralizedIdentifier("expected field name after '.' in member selector")
			left = &ast.FieldAccessExpr{Base: ast.Base{Range: ast.Span{Start: left.GetSpan().Start, End: field.GetSpan().End}}, Target: left, Field: field}
		case token.LeftBracket:
			if p.peekToken(1).Kind == token.LeftBracket {
				outer := p.current()
				p.advance()
				left = p.parseProjection(left, outer)
				continue
			}
			if !p.looksLikeFieldSelector(1) {
				p.advance()
				item := p.parseExpression(0)
				end := p.expect(token.RightBracket, "expected ']' after item selector")
				optional := p.match(token.Question)
				endSpan := end.End
				if optional {
					endSpan = p.peekToken(-1).End
				}
				left = &ast.ItemAccessExpr{Base: ast.Base{Range: ast.Span{Start: left.GetSpan().Start, End: endSpan}}, Target: left, Item: item, Optional: optional}
				continue
			}
			p.advance()
			field := p.parseGeneralizedIdentifier("expected field name in selector")
			end := p.expect(token.RightBracket, "expected ']' after field selector")
			optional := p.match(token.Question)
			endSpan := end.End
			if optional {
				endSpan = p.peekToken(-1).End
			}
			left = &ast.FieldAccessExpr{Base: ast.Base{Range: ast.Span{Start: left.GetSpan().Start, End: endSpan}}, Target: left, Field: field, Optional: optional}
		default:
			return left
		}
	}
}

func (p *Parser) looksLikeFunction() bool {
	if p.current().Kind != token.LeftParen {
		return false
	}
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
					depth := 0
					for j < len(p.tokens) {
						switch p.tokens[j].Kind {
						case token.LeftParen, token.LeftBracket, token.LeftBrace:
							depth++
						case token.RightParen, token.RightBracket, token.RightBrace:
							if depth == 0 {
								return false
							}
							depth--
						case token.FatArrow:
							if depth == 0 {
								return true
							}
						case token.EOF:
							return false
						}
						j++
					}
					return false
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
	seenParameters := make(map[string]struct{})
	if p.current().Kind != token.RightParen {
		for {
			paramStart := p.current().Start
			optional := false
			if p.current().Kind == token.Identifier && p.current().Literal == "optional" {
				optional = true
				p.advance()
			}
			name := p.parseIdentifier("expected function parameter name")
			p.reportDuplicateIdentifier(name, seenParameters, "function parameter")
			var typ ast.TypeExpr
			if p.match(token.As) {
				typ = p.parseType()
			}
			end := name.GetSpan().End
			if typ != nil {
				end = typ.GetSpan().End
			}
			params = append(params, &ast.Parameter{Base: ast.Base{Range: ast.Span{Start: paramStart, End: end}}, Name: name, Type: typ, Optional: optional})
			if !p.match(token.Comma) {
				break
			}
		}
	}
	p.expect(token.RightParen, "expected ')' after function parameters")
	var returnType ast.TypeExpr
	if p.match(token.As) {
		returnType = p.parseType()
	}
	p.expect(token.FatArrow, "expected '=>' after function signature")
	body := p.parseExpression(0)
	return &ast.FunctionExpr{Base: ast.Base{Range: ast.Span{Start: start.Start, End: body.GetSpan().End}}, Parameters: params, ReturnType: returnType, Body: body}
}

func (p *Parser) parseLet() ast.Expr {
	start := p.advance()
	var bindings []*ast.LetBinding
	seenBindings := make(map[string]struct{})
	for {
		name := p.parseIdentifier("expected binding name after let")
		p.reportDuplicateIdentifier(name, seenBindings, "let binding")
		p.expect(token.Assign, "expected '=' after binding name")
		value := p.parseExpression(0)
		bindings = append(bindings, &ast.LetBinding{Base: ast.Base{Range: ast.Span{Start: name.GetSpan().Start, End: value.GetSpan().End}}, Name: name, Value: value})
		if !p.match(token.Comma) {
			break
		}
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
			item := p.parseExpression(0)
			if p.match(token.DotDot) {
				end := p.parseExpression(0)
				item = &ast.ListRangeExpr{Base: ast.Base{Range: ast.Span{Start: item.GetSpan().Start, End: end.GetSpan().End}}, Start: item, End: end}
			}
			items = append(items, item)
			if !p.match(token.Comma) {
				break
			}
		}
	}
	end := p.expect(token.RightBrace, "expected '}' after list")
	return &ast.ListExpr{Base: ast.Base{Range: ast.Span{Start: start.Start, End: end.End}}, Items: items}
}

func (p *Parser) reportDuplicateIdentifier(name *ast.Identifier, seen map[string]struct{}, kind string) {
	if name == nil {
		return
	}
	if _, duplicate := seen[name.Name]; duplicate {
		p.report(token.Token{
			Kind: token.Identifier, Start: name.GetSpan().Start,
			End: name.GetSpan().End, Literal: name.Name,
		}, fmt.Sprintf("duplicate %s %q", kind, name.Name))
		return
	}
	seen[name.Name] = struct{}{}
}

func (p *Parser) parseRecord() ast.Expr {
	start := p.advance()
	var fields []*ast.RecordField
	seenFields := make(map[string]struct{})
	if p.current().Kind != token.RightBracket {
		for {
			name := p.parseGeneralizedIdentifier("expected record field name")
			p.reportDuplicateIdentifier(name, seenFields, "record field")
			p.expect(token.Assign, "expected '=' after record field name")
			value := p.parseExpression(0)
			fields = append(fields, &ast.RecordField{Base: ast.Base{Range: ast.Span{Start: name.GetSpan().Start, End: value.GetSpan().End}}, Name: name, Value: value})
			if !p.match(token.Comma) {
				break
			}
		}
	}
	end := p.expect(token.RightBracket, "expected ']' after record")
	return &ast.RecordExpr{Base: ast.Base{Range: ast.Span{Start: start.Start, End: end.End}}, Fields: fields}
}

func (p *Parser) looksLikeFieldSelector(offset int) bool {
	first := p.peekToken(offset)
	if !isGeneralizedWord(first) && !isDecimalInteger(first) && first.Kind != token.Identifier && first.Kind != token.QuotedIdentifier {
		return false
	}
	if first.Kind == token.QuotedIdentifier {
		return false
	}
	for i := offset + 1; ; i++ {
		next := p.peekToken(i)
		switch next.Kind {
		case token.RightBracket:
			return true
		case token.LeftBracket, token.RightParen, token.RightBrace, token.Comma, token.Semicolon, token.EOF:
			return false
		case token.Dot:
			if next.End.Offset == p.peekToken(i-1).End.Offset {
				continue
			}
			return false
		}
		if next.Kind == token.Question {
			return p.peekToken(i+1).Kind == token.RightBracket
		}
		if !isGeneralizedWord(next) && !isDecimalInteger(next) {
			return false
		}
	}
}

func (p *Parser) looksLikeImplicitFieldAccess() bool {
	if p.current().Kind != token.LeftBracket {
		return false
	}
	if p.peekToken(1).Kind == token.RightBracket {
		return false
	}
	if p.peekToken(1).Kind == token.LeftBracket {
	return true
	}
	for i := p.index + 1; i < len(p.tokens); i++ {
		switch p.tokens[i].Kind {
		case token.Assign:
			return false
		case token.RightBracket:
			return true
		case token.EOF, token.Semicolon:
			return false
		}
	}
	return false
}

func (p *Parser) parseImplicitFieldAccess() ast.Expr {
	start := p.expect(token.LeftBracket, "expected '[' before implicit field selector")
	if p.current().Kind == token.LeftBracket {
		return p.parseProjection(nil, start)
	}
	field := p.parseGeneralizedIdentifier("expected implicit field name")
	end := p.expect(token.RightBracket, "expected ']' after implicit field selector")
	optional := p.match(token.Question)
	endPos := end.End
	if optional {
		endPos = p.peekToken(-1).End
	}
	return &ast.FieldAccessExpr{
		Base:  ast.Base{Range: ast.Span{Start: start.Start, End: endPos}},
		Field: field, Optional: optional, Implicit: true,
	}
}

func (p *Parser) parseProjection(target ast.Expr, alreadyConsumed ...token.Token) ast.Expr {
	var start token.Position
	if target != nil {
		start = target.GetSpan().Start
	} else if len(alreadyConsumed) > 0 {
		start = alreadyConsumed[0].Start
	} else {
		start = p.current().Start
	}
	var fields []*ast.Identifier
	for {
		p.expect(token.LeftBracket, "expected '[' before projected field")
		for {
			field := p.parseGeneralizedIdentifier("expected projected field name")
			fields = append(fields, field)
			if !p.match(token.Comma) {
				break
			}
		}
		p.expect(token.RightBracket, "expected ']' after projected field")
		if !p.match(token.Comma) {
			break
		}
	}
	end := p.expect(token.RightBracket, "expected ']' after projection")
	optional := p.match(token.Question)
	endPos := end.End
	if optional {
		endPos = p.peekToken(-1).End
	}
	return &ast.ProjectionExpr{
		Base:   ast.Base{Range: ast.Span{Start: start, End: endPos}},
		Target: target, Fields: fields, Optional: optional, Implicit: target == nil,
	}
}

func (p *Parser) parseGeneralizedIdentifier(message string) *ast.Identifier {
	first := p.current()
	if first.Kind == token.QuotedIdentifier {
		p.advance()
		return &ast.Identifier{Base: ast.Base{Range: spanOf(first)}, Name: first.Literal, Quoted: true}
	}
	if !isGeneralizedWord(first) && !isDecimalInteger(first) {
		return p.parseIdentifier(message)
	}
	start := first.Start
	last := p.advance()
	if isDecimalInteger(first) {
		if !isGeneralizedWord(p.current()) {
			p.report(p.current(), "a digit-prefixed generalized identifier must contain an identifier segment")
			return &ast.Identifier{Base: ast.Base{Range: spanOf(first)}, Name: first.Literal, Generalized: true}
		}
		gap := p.source[last.End.Offset:p.current().Start.Offset]
		if !onlyBlanks(gap) {
			p.report(p.current(), "generalized identifier segments may only be separated by U+0020 blanks")
		}
		last = p.advance()
	}
	for {
		if p.current().Kind == token.Dot && last.End.Offset == p.current().Start.Offset {
			dot := p.current()
			next := p.peekToken(1)
			if isGeneralizedWord(next) && dot.End.Offset == next.Start.Offset {
				p.advance()
				last = p.advance()
				continue
			}
		}
		next := p.current()
		if isGeneralizedWord(next) {
			gap := p.source[last.End.Offset:next.Start.Offset]
			if onlyBlanks(gap) && len(gap) > 0 {
				last = p.advance()
				continue
			}
		}
		if isDecimalInteger(next) {
			nextWord := p.peekToken(1)
			if isGeneralizedWord(nextWord) {
				gap := p.source[last.End.Offset:next.Start.Offset]
				wordGap := p.source[next.End.Offset:nextWord.Start.Offset]
				if onlyBlanks(gap) && len(gap) > 0 && onlyBlanks(wordGap) {
					p.advance()
					last = p.advance()
					continue
				}
			}
		}
		break
	}
	return &ast.Identifier{
		Base: ast.Base{Range: ast.Span{Start: start, End: last.End}},
		Name: p.source[start.Offset:last.End.Offset], Generalized: true,
	}
}

func isGeneralizedWord(t token.Token) bool {
	switch t.Kind {
	case token.Identifier, token.IntrinsicKeyword,
		token.Let, token.In, token.If, token.Then, token.Else, token.Each,
		token.Error, token.Try, token.Otherwise, token.Catch, token.Meta, token.Not,
		token.And, token.Or, token.As, token.Is, token.Type, token.True,
		token.False, token.Null, token.Section, token.Shared:
		return true
	default:
		return false
	}
}

func isDecimalInteger(t token.Token) bool {
	if t.Kind != token.Number || t.Literal == "" {
		return false
	}
	for _, r := range t.Literal {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func onlyBlanks(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] != ' ' {
			return false
		}
	}
	return true
}

func (p *Parser) parseIdentifier(message string) *ast.Identifier {
	t := p.current()
	if t.Kind != token.Identifier && t.Kind != token.QuotedIdentifier {
		p.report(t, message)
		if !isParserRecoveryBoundary(t.Kind) {
			p.advance()
		}
		return &ast.Identifier{Base: ast.Base{Range: spanOf(t)}, Name: t.Literal}
	}
	p.advance()
	return &ast.Identifier{Base: ast.Base{Range: spanOf(t)}, Name: t.Literal, Quoted: t.Kind == token.QuotedIdentifier}
}

// parseType parses a type-expression in an annotation context. A leading
// 'type' enters the full custom-type grammar; otherwise the grammar accepts
// the same type-expression productions used by annotations.
// parseTypeOperatorOperand parses the right operand of M's as and is operators.
// A bare primitive or nullable primitive name is the common case, but the
// operators also accept the composite productions: `table [...]`, `[...]`,
// `{...}` and `function (...) as ...`. Treating those keywords as bare
// primitive names would leave their payload behind and reparse it as a call or
// an item selector.
func (p *Parser) parseTypeOperatorOperand() ast.TypeExpr {
	if p.depth >= MaxParseDepth {
		t := p.current()
		p.reportMaximumDepth(t)
		if !isParserRecoveryBoundary(t.Kind) {
			p.advance()
		}
		return &ast.PrimitiveType{Base: ast.Base{Range: spanOf(t)}, Name: "any"}
	}
	t := p.current()
	next := p.peekToken(1)
	switch {
	case t.Kind == token.LeftBrace, t.Kind == token.LeftBracket:
		return p.parseType()
	case p.isIdentifierWord(t, "table") && next.Kind == token.LeftBracket:
		return p.parseType()
	case p.isIdentifierWord(t, "function") && next.Kind == token.LeftParen:
		return p.parseType()
	case p.isIdentifierWord(t, "nullable") && startsTypeExpression(next):
		return p.parseType()
	case t.Kind == token.Type && startsTypeExpression(next):
		// `type` followed by a type body is the custom-type production; on
		// its own it is the bare primitive named "type".
		return p.parseType()
	}
	if !isPrimitiveTypeName(t) {
		p.report(t, "expected a type after type operator")
		if t.Kind != token.EOF {
			p.advance()
		}
		return &ast.PrimitiveType{Base: ast.Base{Range: ast.Span{Start: t.Start, End: t.End}}, Name: "any"}
	}
	return p.parsePrimitiveType()
}

func isPrimitiveTypeName(t token.Token) bool {
	if t.Kind != token.Identifier && t.Kind != token.IntrinsicKeyword &&
		t.Kind != token.Null && t.Kind != token.Type {
		return false
	}
	switch t.Literal {
	case "any", "anynonnull", "binary", "date", "datetime", "datetimezone",
		"duration", "function", "list", "logical", "none", "null", "number",
		"record", "table", "text", "time", "type":
		return true
	default:
		return false
	}
}

func (p *Parser) parseType() ast.TypeExpr {
	if p.depth >= MaxParseDepth {
		t := p.current()
		p.reportMaximumDepth(t)
		if !isParserRecoveryBoundary(t.Kind) {
			p.advance()
		}
		return &ast.PrimitiveType{Base: ast.Base{Range: spanOf(t)}, Name: "any"}
	}
	p.depth++
	defer func() { p.depth-- }()
	t := p.current()
	if p.isIdentifierWord(t, "typevar") {
		start := p.advance()
		name := p.current()
		if name.Kind != token.Identifier {
			p.report(name, "expected generic type-variable name after 'typevar'")
			if name.Kind != token.EOF && !isParserRecoveryBoundary(name.Kind) {
				p.advance()
			}
			return &ast.TypeVariable{Base: ast.Base{Range: spanOf(start)}, Name: ""}
		}
		p.advance()
		return &ast.TypeVariable{Base: ast.Base{Range: ast.Span{Start: start.Start, End: name.End}}, Name: name.Literal}
	}
	if t.Kind == token.Type {
		p.advance()
		return p.parsePrimaryType()
	}
	if t.Kind == token.LeftParen || t.Kind == token.LeftBrace || t.Kind == token.LeftBracket ||
		p.isIdentifierWord(t, "nullable") ||
		p.isIdentifierWord(t, "table") ||
		p.isIdentifierWord(t, "function") {
		return p.parsePrimaryType()
	}
	return p.parsePrimitiveType()
}

func (p *Parser) parsePrimaryType() ast.TypeExpr {
	t := p.current()
	if p.isIdentifierWord(t, "nullable") {
		start := p.advance()
		inner := p.parseTypeUntil("expected type expression after 'nullable'",
			token.Comma, token.RightParen, token.RightBracket, token.RightBrace, token.EOF)
		return &ast.NullableType{Base: ast.Base{Range: ast.Span{Start: start.Start, End: inner.GetSpan().End}}, Inner: inner}
	}
	switch t.Kind {
	case token.LeftBrace:
		start := p.advance()
		item := p.parseTypeUntil("expected list item type",
			token.Comma, token.RightBrace, token.EOF)
		end := p.expect(token.RightBrace, "expected '}' after list item type")
		return &ast.ListType{Base: ast.Base{Range: ast.Span{Start: start.Start, End: end.End}}, Item: item}
	case token.LeftBracket:
		return p.parseRecordType(false)
	case token.LeftParen:
		start := p.advance()
		expr := p.parseExpression(0)
		end := p.expect(token.RightParen, "expected ')' after type expression")
		return &ast.TypeFromExpression{Base: ast.Base{Range: ast.Span{Start: start.Start, End: end.End}}, Expression: expr}
	}
	if p.isIdentifierWord(t, "table") {
		// `table` on its own is the primitive; only a following record type
		// body makes it the table type production.
		if p.peekToken(1).Kind != token.LeftBracket {
			return p.parsePrimitiveType()
		}
		start := p.advance()
		row := p.parseRecordType(true)
		return &ast.TableType{Base: ast.Base{Range: ast.Span{Start: start.Start, End: row.GetSpan().End}}, Row: row}
	}
	if p.isIdentifierWord(t, "function") {
		// Likewise a bare `function` is the primitive type; a parameter list
		// is what turns it into the function type production.
		if p.peekToken(1).Kind != token.LeftParen {
			return p.parsePrimitiveType()
		}
		return p.parseFunctionType()
	}
	return p.parsePrimitiveType()
}

func (p *Parser) parsePrimitiveType() ast.TypeExpr {
	t := p.current()
	if t.Kind == token.Identifier || t.Kind == token.IntrinsicKeyword ||
		t.Kind == token.Type || t.Kind == token.Null {
		p.advance()
		return &ast.PrimitiveType{Base: ast.Base{Range: spanOf(t)}, Name: t.Literal}
	}
	p.report(t, "expected type expression")
	if t.Kind != token.EOF {
		p.advance()
	}
	return &ast.PrimitiveType{Base: ast.Base{Range: spanOf(t)}, Name: "any"}
}

// startsTypeExpression reports whether a token can begin a type production,
// which distinguishes `table` the primitive from `table [...]` the table type.
func startsTypeExpression(t token.Token) bool {
	switch t.Kind {
	case token.LeftBrace, token.LeftBracket, token.LeftParen,
		token.Identifier, token.QuotedIdentifier, token.IntrinsicKeyword,
		token.Type, token.Null:
		return true
	default:
		return false
	}
}

func (p *Parser) parseRecordType(tableRow bool) *ast.RecordType {
	start := p.expect(token.LeftBracket, "expected '[' before record type fields")
	var fields []*ast.RecordTypeField
	seenFields := make(map[string]struct{})
	open := false
	for p.current().Kind != token.RightBracket && p.current().Kind != token.EOF {
		if p.current().Kind == token.Ellipsis {
			p.advance()
			open = true
			break
		}
		fieldStart := p.current().Start
		optional := false
		if p.isIdentifierWord(p.current(), "optional") {
			optional = true
			p.advance()
		}
		name := p.parseGeneralizedIdentifier("expected field name in type")
		if name != nil {
			if _, duplicate := seenFields[name.Name]; duplicate {
				p.report(token.Token{Kind: token.Identifier, Start: name.GetSpan().Start, End: name.GetSpan().End, Literal: name.Name},
					fmt.Sprintf("duplicate record type field %q", name.Name))
			} else {
				seenFields[name.Name] = struct{}{}
			}
		}
		var fieldType ast.TypeExpr
		if p.match(token.Assign) {
			// Do not let parseType consume the field-list delimiter when the
			// annotation is empty. The enclosing loop owns commas and ']'.
			if p.current().Kind == token.Comma ||
				p.current().Kind == token.RightBracket ||
				p.current().Kind == token.EOF {
				p.report(p.current(), "expected type expression after '=' in record type field")
			} else {
				fieldType = p.parseType()
			}
		} else {
			p.report(p.current(), "expected '=' and a type expression after record type field name")
			// Preserve structural delimiters for the enclosing field list so a
			// missing field type does not consume the next field or closing ']'.
			if p.current().Kind != token.Comma &&
				p.current().Kind != token.RightBracket &&
				p.current().Kind != token.EOF {
				fieldType = p.parseType()
			}
		}
		end := name.GetSpan().End
		if fieldType != nil {
			end = fieldType.GetSpan().End
		}
		fields = append(fields, &ast.RecordTypeField{
			Base: ast.Base{Range: ast.Span{Start: fieldStart, End: end}},
			Name: name, Type: fieldType, Optional: optional,
		})
		if !p.match(token.Comma) {
			break
		}
	}
	end := p.expect(token.RightBracket, "expected ']' after record type")
	return &ast.RecordType{Base: ast.Base{Range: ast.Span{Start: start.Start, End: end.End}}, Fields: fields, Open: open}
}

func (p *Parser) parseFunctionType() ast.TypeExpr {
	start := p.advance() // function
	p.expect(token.LeftParen, "expected '(' after function type")
	var params []*ast.FunctionTypeParameter
	seenParameters := make(map[string]struct{})
	seenOptional := false
	if p.current().Kind != token.RightParen && p.current().Kind != token.EOF {
		for {
			paramStart := p.current().Start
			optional := false
			if p.isIdentifierWord(p.current(), "optional") {
				optional = true
				seenOptional = true
				p.advance()
			} else if seenOptional {
				p.report(p.current(), "required function-type parameter cannot follow an optional parameter")
			}

			// Keep separators and the 'as' keyword available for recovery when
			// a parameter name is missing.
			nameToken := p.current()
			var name *ast.Identifier
			if nameToken.Kind == token.Identifier || nameToken.Kind == token.QuotedIdentifier {
				name = p.parseIdentifier("expected function-type parameter name")
			} else {
				p.report(nameToken, "expected function-type parameter name")
				name = &ast.Identifier{Base: ast.Base{Range: spanOf(nameToken)}, Name: nameToken.Literal}
			}

			if name != nil {
				if _, duplicate := seenParameters[name.Name]; duplicate {
					p.report(token.Token{Kind: token.Identifier, Start: name.GetSpan().Start, End: name.GetSpan().End, Literal: name.Name},
						fmt.Sprintf("duplicate function type parameter %q", name.Name))
				} else {
					seenParameters[name.Name] = struct{}{}
				}
			}

			p.expect(token.As, "expected 'as' before function parameter type")
			paramType := p.parseFunctionTypeAnnotation("expected function parameter type")
			params = append(params, &ast.FunctionTypeParameter{
				Base: ast.Base{Range: ast.Span{Start: paramStart, End: paramType.GetSpan().End}},
				Name: name, Type: paramType, Optional: optional,
			})
			if !p.match(token.Comma) {
				break
			}
			if p.current().Kind == token.RightParen || p.current().Kind == token.EOF {
				p.report(p.current(), "expected function-type parameter after ','")
				break
			}
		}
	}
	p.expect(token.RightParen, "expected ')' after function-type parameters")
	p.expect(token.As, "expected 'as' before function return type")
	result := p.parseFunctionTypeAnnotation("expected function return type")
	return &ast.FunctionType{Base: ast.Base{Range: ast.Span{Start: start.Start, End: result.GetSpan().End}}, Parameters: params, Return: result}
}

// parseFunctionTypeAnnotation leaves parameter-list delimiters untouched when
// a type annotation is absent, allowing parseFunctionType to resume at the
// next parameter or closing parenthesis.
func (p *Parser) parseFunctionTypeAnnotation(message string) ast.TypeExpr {
	return p.parseTypeUntil(message,
		token.Comma, token.RightParen, token.EOF)
}

// parseTypeUntil creates a recovery type without consuming a delimiter owned
// by the enclosing grammar production. This also protects nested nullable and
// list types, not just their outer function/record annotation.
func (p *Parser) parseTypeUntil(message string, delimiters ...token.Kind) ast.TypeExpr {
	t := p.current()
	for _, delimiter := range delimiters {
		if t.Kind == delimiter {
			p.report(t, message)
			return &ast.PrimitiveType{Base: ast.Base{Range: spanOf(t)}, Name: "any"}
		}
	}
	return p.parseType()
}

func (p *Parser) isIdentifierWord(t token.Token, word string) bool {
	return (t.Kind == token.Identifier || t.Kind == token.IntrinsicKeyword) && t.Literal == word
}

func (p *Parser) badExpr(t token.Token) ast.Expr {
	return &ast.InvalidExpr{Base: ast.Base{Range: spanOf(t)}}
}

func (p *Parser) expect(kind token.Kind, message string) token.Token {
	if p.current().Kind == kind {
		return p.advance()
	}
	t := p.current()
	p.report(t, message)
	return token.Token{Kind: kind, Start: t.Start, End: t.Start}
}

func (p *Parser) match(kind token.Kind) bool {
	if p.current().Kind != kind {
		return false
	}
	p.advance()
	return true
}

func (p *Parser) peekToken(distance int) token.Token {
	index := p.index + distance
	if index < 0 || index >= len(p.tokens) {
		return token.Token{Kind: token.EOF}
	}
	return p.tokens[index]
}

func (p *Parser) current() token.Token {
	if p.index >= len(p.tokens) {
		return token.Token{Kind: token.EOF}
	}
	return p.tokens[p.index]
}

func (p *Parser) advance() token.Token {
	t := p.current()
	if p.index < len(p.tokens)-1 {
		p.index++
	}
	return t
}

func (p *Parser) report(t token.Token, message string) {
	p.errors = append(p.errors, Diagnostic{Message: message, Span: spanOf(t)})
}

func spanOf(t token.Token) ast.Span { return ast.Span{Start: t.Start, End: t.End} }

func binaryPrecedence(kind token.Kind) (int, bool) {
	switch kind {
	case token.Coalesce:
		return 1, true
	case token.Or:
		return 2, true
	case token.And:
		return 3, true
	case token.Is:
		return 4, true
	case token.As:
		return 5, true
	case token.Assign, token.NotEqual:
		return 6, true
	case token.Less, token.LessEq, token.Greater, token.GreaterEq:
		return 7, true
	case token.Ampersand, token.Plus, token.Minus:
		return 8, true
	case token.Star, token.Slash:
		return 9, true
	case token.Meta:
		return 10, true
	default:
		return 0, false
	}
}

// isRightAssociative follows the recursive direction of the corresponding
// productions in the consolidated M grammar.
func isRightAssociative(kind token.Kind) bool {
	// Follow the published consolidated grammar's recursion direction.
	// Equality, relational, logical-or, additive and multiplicative
	// productions are right-recursive. Coalesce remains provisional because
	// the consolidated grammar page omits its expression production.
	switch kind {
	case token.Coalesce, token.Or, token.Assign, token.NotEqual,
		token.Less, token.LessEq, token.Greater, token.GreaterEq,
		token.Ampersand, token.Plus, token.Minus, token.Star, token.Slash:
		return true
	default:
		return false
	}
}
