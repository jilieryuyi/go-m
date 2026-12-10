package parser

import (
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/token"
)

func parseOK(t *testing.T, source string) ast.Expr {
	t.Helper()
	program, diagnostics := Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("Parse(%q) diagnostics: %v", source, diagnostics)
	}
	if program == nil || program.Expression == nil {
		t.Fatalf("Parse(%q) returned no expression", source)
	}
	return program.Expression
}

func TestArithmeticPrecedence(t *testing.T) {
	expr := parseOK(t, "1 + 2 * 3")
	add, ok := expr.(*ast.BinaryExpr)
	if !ok || add.Operator != token.Plus {
		t.Fatalf("root = %#v, want addition", expr)
	}
	mul, ok := add.Right.(*ast.BinaryExpr)
	if !ok || mul.Operator != token.Star {
		t.Fatalf("right = %#v, want multiplication", add.Right)
	}
}

func TestLetAndIfExpressions(t *testing.T) {
	expr := parseOK(t, "let x = 1, y = x + 2 in if y > 2 then true else false")
	let, ok := expr.(*ast.LetExpr)
	if !ok || len(let.Bindings) != 2 {
		t.Fatalf("root = %#v, want let with two bindings", expr)
	}
	conditional, ok := let.In.(*ast.IfExpr)
	if !ok {
		t.Fatalf("let body = %#v, want if", let.In)
	}
	if _, ok := conditional.Condition.(*ast.BinaryExpr); !ok {
		t.Fatalf("condition = %#v, want binary expression", conditional.Condition)
	}
}

func TestListRecordAndPostfixExpressions(t *testing.T) {
	expr := parseOK(t, "[answer = {1, 2, 3}{0}, nested = [ok = true]][answer]")
	field, ok := expr.(*ast.FieldAccessExpr)
	if !ok {
		t.Fatalf("root = %#v, want field access", expr)
	}
	record, ok := field.Target.(*ast.RecordExpr)
	if !ok || len(record.Fields) != 2 {
		t.Fatalf("target = %#v, want two-field record", field.Target)
	}
}

func TestFunctionInvocationAndUnaryExpression(t *testing.T) {
	expr := parseOK(t, "-Number.Abs(1)")
	unary, ok := expr.(*ast.UnaryExpr)
	if !ok || unary.Operator != token.Minus {
		t.Fatalf("root = %#v, want unary minus", expr)
	}
	call, ok := unary.Operand.(*ast.InvokeExpr)
	if !ok || len(call.Arguments) != 1 {
		t.Fatalf("operand = %#v, want one-argument invocation", unary.Operand)
	}
}

func TestParserReportsLexicalAndSyntaxErrors(t *testing.T) {
	_, diagnostics := Parse("let x = # in x")
	if len(diagnostics) == 0 {
		t.Fatal("expected diagnostics for malformed source")
	}
}

func TestSourceSpansCoverCompositeExpressions(t *testing.T) {
	expr := parseOK(t, "(10 + 20)")
	span := expr.GetSpan()
	if span.Start.Offset != 0 || span.End.Offset <= span.Start.Offset {
		t.Fatalf("invalid parenthesized span: %#v", span)
	}
}

func TestFunctionExpressionAndNamedArguments(t *testing.T) {
	expr := parseOK(t, "(optional x as number, y) as number => Number.Add(x, y = 2)")
	fn, ok := expr.(*ast.FunctionExpr)
	if !ok || len(fn.Parameters) != 2 {
		t.Fatalf("root = %#v, want function with two parameters", expr)
	}
	if !fn.Parameters[0].Optional || fn.Parameters[0].Type == nil || fn.ReturnType == nil {
		t.Fatalf("function signature was not preserved: %#v", fn)
	}
	call, ok := fn.Body.(*ast.InvokeExpr)
	if !ok || len(call.Arguments) != 2 || call.Arguments[1].Name == nil || call.Arguments[1].Name.Name != "y" {
		t.Fatalf("function body = %#v, want named argument invocation", fn.Body)
	}
}

func TestOptionalFieldSelection(t *testing.T) {
	expr := parseOK(t, "record[field]?")
	field, ok := expr.(*ast.FieldAccessExpr)
	if !ok || !field.Optional || field.Field.Name != "field" {
		t.Fatalf("expression = %#v, want optional field selection", expr)
	}
}

func TestPrimitiveAndNullableTypeValues(t *testing.T) {
	expr := parseOK(t, "type nullable number")
	value, ok := expr.(*ast.TypeValueExpr)
	if !ok {
		t.Fatalf("expression = %#v, want type value", expr)
	}
	nullable, ok := value.Type.(*ast.NullableType)
	if !ok {
		t.Fatalf("type = %#v, want nullable type", value.Type)
	}
	primitive, ok := nullable.Inner.(*ast.PrimitiveType)
	if !ok || primitive.Name != "number" {
		t.Fatalf("nullable inner = %#v, want number", nullable.Inner)
	}
}

func TestListAndRecordTypeValues(t *testing.T) {
	listExpr := parseOK(t, "type { number }")
	listValue, ok := listExpr.(*ast.TypeValueExpr)
	if !ok {
		t.Fatalf("expression = %#v, want type value", listExpr)
	}
	if _, ok := listValue.Type.(*ast.ListType); !ok {
		t.Fatalf("type = %#v, want list type", listValue.Type)
	}

	recordExpr := parseOK(t, "type [ A = number, optional B = text, ... ]")
	recordValue := recordExpr.(*ast.TypeValueExpr)
	record, ok := recordValue.Type.(*ast.RecordType)
	if !ok || !record.Open || len(record.Fields) != 2 {
		t.Fatalf("type = %#v, want open record type with two fields", recordValue.Type)
	}
	if !record.Fields[1].Optional {
		t.Fatal("second record field should be optional")
	}
}

func TestTableAndFunctionTypeValues(t *testing.T) {
	tableExpr := parseOK(t, "type table [ A = number, B = text ]")
	tableValue := tableExpr.(*ast.TypeValueExpr)
	table, ok := tableValue.Type.(*ast.TableType)
	if !ok || table.Row == nil || len(table.Row.Fields) != 2 {
		t.Fatalf("type = %#v, want table type with two columns", tableValue.Type)
	}

	fnExpr := parseOK(t, "type function (x as number, optional y as text) as logical")
	fnValue := fnExpr.(*ast.TypeValueExpr)
	fn, ok := fnValue.Type.(*ast.FunctionType)
	if !ok || len(fn.Parameters) != 2 || fn.Return == nil {
		t.Fatalf("type = %#v, want function type", fnValue.Type)
	}
	if !fn.Parameters[1].Optional {
		t.Fatal("second function parameter should be optional")
	}
}

func TestTypeAnnotationsAcceptNullablePrimitiveTypes(t *testing.T) {
	expr := parseOK(t, "value as nullable number")
	as, ok := expr.(*ast.AsExpr)
	if !ok {
		t.Fatalf("expression = %#v, want as expression", expr)
	}
	if _, ok := as.Type.(*ast.NullableType); !ok {
		t.Fatalf("type = %#v, want nullable type", as.Type)
	}

	primitive := parseOK(t, "value as type")
	primitiveAs, ok := primitive.(*ast.AsExpr)
	if !ok {
		t.Fatalf("expression = %#v, want as expression", primitive)
	}
	if typ, ok := primitiveAs.Type.(*ast.PrimitiveType); !ok || typ.Name != "type" {
		t.Fatalf("type = %#v, want primitive type", primitiveAs.Type)
	}
}

func TestFunctionExpressionWithNullableReturnType(t *testing.T) {
	expr := parseOK(t, "(x) as nullable number => x")
	fn, ok := expr.(*ast.FunctionExpr)
	if !ok {
		t.Fatalf("expression = %#v, want function expression", expr)
	}
	if _, ok := fn.ReturnType.(*ast.NullableType); !ok {
		t.Fatalf("return type = %#v, want nullable type", fn.ReturnType)
	}
}

func TestRecordTypeAllowsOmittedFieldType(t *testing.T) {
	expr := parseOK(t, "type [ optional Description, Name ]")
	value := expr.(*ast.TypeValueExpr)
	record, ok := value.Type.(*ast.RecordType)
	if !ok || len(record.Fields) != 2 {
		t.Fatalf("type = %#v, want record type with two fields", value.Type)
	}
	if record.Fields[0].Type != nil || !record.Fields[0].Optional {
		t.Fatalf("optional field declaration = %#v", record.Fields[0])
	}
}

func TestNullableTypeCanWrapParenthesizedTypeExpression(t *testing.T) {
	expr := parseOK(t, "type nullable (Type.ForList({type number}))")
	value := expr.(*ast.TypeValueExpr)
	nullable, ok := value.Type.(*ast.NullableType)
	if !ok {
		t.Fatalf("type = %#v, want nullable type", value.Type)
	}
	if _, ok := nullable.Inner.(*ast.TypeFromExpression); !ok {
		t.Fatalf("nullable inner = %#v, want expression-backed type", nullable.Inner)
	}
}

func TestGeneralizedIdentifiersInRecordAndFieldAccess(t *testing.T) {
	expr := parseOK(t, "[Base Line = 1, each = 2, 1998 Sales = 3][Base Line]?")
	field, ok := expr.(*ast.FieldAccessExpr)
	if !ok || !field.Optional || field.Field.Name != "Base Line" || !field.Field.Generalized {
		t.Fatalf("selector = %#v, want optional generalized field access", expr)
	}
	record, ok := field.Target.(*ast.RecordExpr)
	if !ok || len(record.Fields) != 3 {
		t.Fatalf("target = %#v, want three-field record", field.Target)
	}
	if record.Fields[0].Name.Name != "Base Line" || record.Fields[1].Name.Name != "each" || record.Fields[2].Name.Name != "1998 Sales" {
		t.Fatalf("generalized field names were not preserved: %#v", record.Fields)
	}
}

func TestOptionalItemSelection(t *testing.T) {
	expr := parseOK(t, "items{0}?")
	item, ok := expr.(*ast.ItemAccessExpr)
	if !ok || !item.Optional {
		t.Fatalf("expression = %#v, want optional item selection", expr)
	}
}

func TestGeneralizedIdentifiersDoNotCrossNonBlankGaps(t *testing.T) {
	for _, source := range []string{
		"[Base\tLine = 1]",
		"[Base // comment\n Line = 1]",
		"record[Base\tLine]",
	} {
		if _, diagnostics := Parse(source); len(diagnostics) == 0 {
			t.Errorf("Parse(%q) unexpectedly accepted a non-U+0020 generalized-identifier gap", source)
		}
	}
}

func TestListRangeExpression(t *testing.T) {
	expr := parseOK(t, "{1..5, 8}")
	list, ok := expr.(*ast.ListExpr)
	if !ok || len(list.Items) != 2 {
		t.Fatalf("expression = %#v, want list with two items", expr)
	}
	if _, ok := list.Items[0].(*ast.ListRangeExpr); !ok {
		t.Fatalf("first item = %#v, want range expression", list.Items[0])
	}
}

func TestTryOtherwiseExpression(t *testing.T) {
	expr := parseOK(t, `try error "failure" otherwise 42`)
	try, ok := expr.(*ast.TryExpr)
	if !ok || try.Otherwise == nil {
		t.Fatalf("expression = %#v, want try/otherwise expression", expr)
	}
	if _, ok := try.Otherwise.(*ast.Literal); !ok {
		t.Fatalf("otherwise = %#v, want literal", try.Otherwise)
	}
}

func TestTryCatchExpression(t *testing.T) {
	expr := parseOK(t, `try error "failure" catch (e) => e`)
	try, ok := expr.(*ast.TryExpr)
	if !ok || try.Catch == nil || try.Otherwise != nil {
		t.Fatalf("expression = %#v, want try/catch expression", expr)
	}
	if len(try.Catch.Parameters) != 1 || try.Catch.Parameters[0].Name.Name != "e" {
		t.Fatalf("catch parameters = %#v, want parameter e", try.Catch.Parameters)
	}
	if id, ok := try.Catch.Body.(*ast.Identifier); !ok || id.Name != "e" {
		t.Fatalf("catch body = %#v, want identifier e", try.Catch.Body)
	}
}

func TestTryCatchWithoutParameter(t *testing.T) {
	expr := parseOK(t, `try error "failure" catch () => 42`)
	try, ok := expr.(*ast.TryExpr)
	if !ok || try.Catch == nil || len(try.Catch.Parameters) != 0 {
		t.Fatalf("expression = %#v, want zero-parameter catch", expr)
	}
	if _, ok := try.Catch.Body.(*ast.Literal); !ok {
		t.Fatalf("catch body = %#v, want literal", try.Catch.Body)
	}
}

func TestSectionAccessAndNotImplementedExpressions(t *testing.T) {
	section := parseOK(t, "Section1!Member")
	access, ok := section.(*ast.SectionAccessExpr)
	if !ok || access.Member.Name != "Member" {
		t.Fatalf("expression = %#v, want section access", section)
	}
	unimplemented := parseOK(t, "...")
	if _, ok := unimplemented.(*ast.NotImplementedExpr); !ok {
		t.Fatalf("expression = %#v, want not-implemented node", unimplemented)
	}
}

func TestImplicitTargetFieldSelection(t *testing.T) {
	expr := parseOK(t, "[Customer Name]?")
	field, ok := expr.(*ast.FieldAccessExpr)
	if !ok || !field.Implicit || !field.Optional || field.Target != nil {
		t.Fatalf("expression = %#v, want implicit optional field selection", expr)
	}
	if field.Field.Name != "Customer Name" {
		t.Fatalf("field = %#v, want generalized field name", field.Field)
	}
}

func TestExplicitAndImplicitProjection(t *testing.T) {
	explicit := parseOK(t, "row[[Name],[Age]]?")
	projection, ok := explicit.(*ast.ProjectionExpr)
	if !ok || projection.Implicit || !projection.Optional || projection.Target == nil || len(projection.Fields) != 2 {
		t.Fatalf("explicit projection = %#v", explicit)
	}

	implicit := parseOK(t, "[[Name],[Age]]?")
	projection, ok = implicit.(*ast.ProjectionExpr)
	if !ok || !projection.Implicit || !projection.Optional || projection.Target != nil || len(projection.Fields) != 2 {
		t.Fatalf("implicit projection = %#v", implicit)
	}
	if projection.Fields[0].Name != "Name" || projection.Fields[1].Name != "Age" {
		t.Fatalf("projection fields = %#v", projection.Fields)
	}
}

func TestRecordLiteralStillDistinguishedFromImplicitSelection(t *testing.T) {
	expr := parseOK(t, `[Name = "Ada", Age = 37]`)
	record, ok := expr.(*ast.RecordExpr)
	if !ok || len(record.Fields) != 2 {
		t.Fatalf("expression = %#v, want record literal", expr)
	}
}

func TestMOperatorPrecedenceAndAssociativity(t *testing.T) {
	t.Run("not binds tighter than equality", func(t *testing.T) {
		expr := parseOK(t, "not a = b")
		equality, ok := expr.(*ast.BinaryExpr)
		if !ok || equality.Operator != token.Assign {
			t.Fatalf("root = %#v, want equality", expr)
		}
		if unary, ok := equality.Left.(*ast.UnaryExpr); !ok || unary.Operator != token.Not {
			t.Fatalf("left = %#v, want unary not", equality.Left)
		}
	})

	t.Run("metadata binds tighter than multiplication", func(t *testing.T) {
		expr := parseOK(t, "x meta [A = 1] * y")
		multiply, ok := expr.(*ast.BinaryExpr)
		if !ok || multiply.Operator != token.Star {
			t.Fatalf("root = %#v, want multiplication", expr)
		}
		if _, ok := multiply.Left.(*ast.MetadataExpr); !ok {
			t.Fatalf("left = %#v, want metadata expression", multiply.Left)
		}
	})

	t.Run("as binds tighter than is", func(t *testing.T) {
		expr := parseOK(t, "x as number is number")
		is, ok := expr.(*ast.IsExpr)
		if !ok {
			t.Fatalf("root = %#v, want is expression", expr)
		}
		if _, ok := is.Expression.(*ast.AsExpr); !ok {
			t.Fatalf("is operand = %#v, want as expression", is.Expression)
		}
	})

	t.Run("additive operators are right recursive", func(t *testing.T) {
		expr := parseOK(t, "a + b - c")
		add, ok := expr.(*ast.BinaryExpr)
		if !ok || add.Operator != token.Plus {
			t.Fatalf("root = %#v, want addition", expr)
		}
		if right, ok := add.Right.(*ast.BinaryExpr); !ok || right.Operator != token.Minus {
			t.Fatalf("right = %#v, want right-recursive subtraction", add.Right)
		}
	})

	t.Run("multiplicative operators are right recursive", func(t *testing.T) {
		expr := parseOK(t, "a * b / c")
		multiply, ok := expr.(*ast.BinaryExpr)
		if !ok || multiply.Operator != token.Star {
			t.Fatalf("root = %#v, want multiplication", expr)
		}
		if right, ok := multiply.Right.(*ast.BinaryExpr); !ok || right.Operator != token.Slash {
			t.Fatalf("right = %#v, want right-recursive division", multiply.Right)
		}
	})

	t.Run("equality is right recursive", func(t *testing.T) {
		expr := parseOK(t, "a = b <> c")
		equal, ok := expr.(*ast.BinaryExpr)
		if !ok || equal.Operator != token.Assign {
			t.Fatalf("root = %#v, want equality", expr)
		}
		if right, ok := equal.Right.(*ast.BinaryExpr); !ok || right.Operator != token.NotEqual {
			t.Fatalf("right = %#v, want right-recursive inequality", equal.Right)
		}
	})

	t.Run("relational is right recursive", func(t *testing.T) {
		expr := parseOK(t, "a < b >= c")
		less, ok := expr.(*ast.BinaryExpr)
		if !ok || less.Operator != token.Less {
			t.Fatalf("root = %#v, want less-than", expr)
		}
		if right, ok := less.Right.(*ast.BinaryExpr); !ok || right.Operator != token.GreaterEq {
			t.Fatalf("right = %#v, want right-recursive greater-or-equal", less.Right)
		}
	})

	t.Run("logical and is left recursive", func(t *testing.T) {
		expr := parseOK(t, "a and b and c")
		and, ok := expr.(*ast.BinaryExpr)
		if !ok || and.Operator != token.And {
			t.Fatalf("root = %#v, want and", expr)
		}
		if left, ok := and.Left.(*ast.BinaryExpr); !ok || left.Operator != token.And {
			t.Fatalf("left = %#v, want left-recursive and", and.Left)
		}
	})

	t.Run("logical or is right recursive", func(t *testing.T) {
		expr := parseOK(t, "a or b or c")
		or, ok := expr.(*ast.BinaryExpr)
		if !ok || or.Operator != token.Or {
			t.Fatalf("root = %#v, want or", expr)
		}
		if right, ok := or.Right.(*ast.BinaryExpr); !ok || right.Operator != token.Or {
			t.Fatalf("right = %#v, want right-recursive or", or.Right)
		}
	})

	t.Run("combination operator is right recursive", func(t *testing.T) {
		expr := parseOK(t, "a & b & c")
		combine, ok := expr.(*ast.BinaryExpr)
		if !ok || combine.Operator != token.Ampersand {
			t.Fatalf("root = %#v, want combination", expr)
		}
		if right, ok := combine.Right.(*ast.BinaryExpr); !ok || right.Operator != token.Ampersand {
			t.Fatalf("right = %#v, want right-recursive combination", combine.Right)
		}
	})

	t.Run("as and is are left recursive", func(t *testing.T) {
		asExpr := parseOK(t, "a as number as number")
		as, ok := asExpr.(*ast.AsExpr)
		if !ok {
			t.Fatalf("as root = %#v", asExpr)
		}
		if _, ok := as.Expression.(*ast.AsExpr); !ok {
			t.Fatalf("as operand = %#v, want left-recursive as", as.Expression)
		}
		isExpr := parseOK(t, "a is number is number")
		is, ok := isExpr.(*ast.IsExpr)
		if !ok {
			t.Fatalf("is root = %#v", isExpr)
		}
		if _, ok := is.Expression.(*ast.IsExpr); !ok {
			t.Fatalf("is operand = %#v, want left-recursive is", is.Expression)
		}
	})

	t.Run("coalesce is lower than logical or", func(t *testing.T) {
		expr := parseOK(t, "a ?? b or c")
		coalesce, ok := expr.(*ast.BinaryExpr)
		if !ok || coalesce.Operator != token.Coalesce {
			t.Fatalf("root = %#v, want coalesce", expr)
		}
		if right, ok := coalesce.Right.(*ast.BinaryExpr); !ok || right.Operator != token.Or {
			t.Fatalf("right = %#v, want logical or", coalesce.Right)
		}
	})

	t.Run("inclusive identifier reference", func(t *testing.T) {
		expr := parseOK(t, "@value")
		ref, ok := expr.(*ast.UnaryExpr)
		if !ok || ref.Operator != token.At {
			t.Fatalf("expression = %#v, want inclusive identifier reference", expr)
		}
		if id, ok := ref.Operand.(*ast.Identifier); !ok || id.Name != "value" {
			t.Fatalf("operand = %#v, want identifier", ref.Operand)
		}
	})
}

func TestSectionDocumentAndSharedMembers(t *testing.T) {
	program, diagnostics := Parse("section Section1; A = 1; shared B = A + 2;")
	if len(diagnostics) != 0 {
		t.Fatalf("Parse section diagnostics: %v", diagnostics)
	}
	if program.Expression != nil || len(program.Sections) != 1 {
		t.Fatalf("program = %#v, want one section and no expression", program)
	}
	section := program.Sections[0]
	if section.Name.Name != "Section1" || len(section.Members) != 2 {
		t.Fatalf("section = %#v", section)
	}
	if section.Members[0].Shared || section.Members[0].Name.Name != "A" {
		t.Fatalf("first member = %#v", section.Members[0])
	}
	if !section.Members[1].Shared || section.Members[1].Name.Name != "B" {
		t.Fatalf("second member = %#v, want shared B", section.Members[1])
	}
	if _, ok := section.Members[1].Value.(*ast.BinaryExpr); !ok {
		t.Fatalf("member value = %#v, want binary expression", section.Members[1].Value)
	}
}

func TestMultipleSectionsAndSectionAccess(t *testing.T) {
	source := "section Section1; shared A = 1; section Section2; B = Section1!A + 2;"
	program, diagnostics := Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("Parse multiple sections diagnostics: %v", diagnostics)
	}
	if len(program.Sections) != 2 {
		t.Fatalf("sections = %d, want 2", len(program.Sections))
	}
	value := program.Sections[1].Members[0].Value
	add, ok := value.(*ast.BinaryExpr)
	if !ok {
		t.Fatalf("member value = %#v, want binary expression", value)
	}
	if _, ok := add.Left.(*ast.SectionAccessExpr); !ok {
		t.Fatalf("left operand = %#v, want section access", add.Left)
	}
}

func TestSectionAndMemberLiteralAttributes(t *testing.T) {
	source := `[Documentation.Name = "module", Tags = {"one", "two"}]
section Section1;
[Documentation.Description = "value", Version = 1]
shared A = 42;`
	program, diagnostics := Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("Parse attributed section diagnostics: %v", diagnostics)
	}
	section := program.Sections[0]
	if section.Attributes == nil || len(section.Attributes.Fields) != 2 {
		t.Fatalf("section attributes = %#v", section.Attributes)
	}
	if len(section.Members) != 1 {
		t.Fatalf("members = %d, want 1", len(section.Members))
	}
	member := section.Members[0]
	if member.Attributes == nil || len(member.Attributes.Fields) != 2 || !member.Shared {
		t.Fatalf("member = %#v, want attributed shared member", member)
	}
}

func TestSectionAttributesRequireLiteralValues(t *testing.T) {
	_, diagnostics := Parse(`[Version = 1 + 1] section S; A = 1;`)
	if len(diagnostics) == 0 {
		t.Fatal("expected diagnostic for non-literal attribute value")
	}
}

func TestSectionParserRecoversAtNextSection(t *testing.T) {
	program, diagnostics := Parse("section Broken; A = 1 section Valid; B = 2;")
	if len(diagnostics) == 0 {
		t.Fatal("expected missing-semicolon diagnostic")
	}
	if len(program.Sections) != 2 || program.Sections[1].Name.Name != "Valid" {
		t.Fatalf("sections = %#v, want recovery at Valid section", program.Sections)
	}
}

func TestTypeOperatorsRequirePrimitiveTypes(t *testing.T) {
	for _, source := range []string{
		"x as number", "x as nullable text", "x is logical", "x is nullable datetime",
	} {
		_, diagnostics := Parse(source)
		if len(diagnostics) != 0 {
			t.Errorf("Parse(%q) diagnostics: %v", source, diagnostics)
		}
	}
	for _, source := range []string{
		"x as {number}", "x as [A = number]", "x is table [A = number]",
		"x is function (a as number) as number",
	} {
		_, diagnostics := Parse(source)
		if len(diagnostics) == 0 {
			t.Errorf("Parse(%q) should reject a non-primitive type operand", source)
		}
	}
}

func TestTypeOperatorRejectsUnknownTypeName(t *testing.T) {
	_, diagnostics := Parse("x as CustomType")
	if len(diagnostics) == 0 {
		t.Fatal("expected unknown type name to be rejected")
	}
}


func TestRecordTypeFieldsRequireExplicitTypes(t *testing.T) {
	for _, source := range []string{
		"type [A]",
		"type [A, B = number]",
		"type [optional A]",
		"type [A =]",
		"type [A = number, B]",
	} {
		_, diagnostics := Parse(source)
		if len(diagnostics) == 0 {
			t.Errorf("Parse(%q) should reject a record type field without an explicit type", source)
		}
	}

	program, diagnostics := Parse("type [A, B = number, C = text]")
	if len(diagnostics) == 0 {
		t.Fatal("expected a diagnostic for the untyped first field")
	}
	value, ok := program.Expression.(*ast.TypeValueExpr)
	if !ok {
		t.Fatalf("expression = %#v, want type value", program.Expression)
	}
	record, ok := value.Type.(*ast.RecordType)
	if !ok {
		t.Fatalf("type = %#v, want record type", value.Type)
	}
	if len(record.Fields) != 3 {
		t.Fatalf("fields = %d, want parser to recover and retain all three fields", len(record.Fields))
	}
	if record.Fields[1].Name.Name != "B" || record.Fields[1].Type == nil ||
		record.Fields[2].Name.Name != "C" || record.Fields[2].Type == nil {
		t.Fatalf("later typed fields were not preserved during recovery: %#v", record.Fields)
	}
}


func TestRecordTypeParserRecoversFromMissingFieldType(t *testing.T) {
	tests := []struct {
		name       string
		source     string
		wantFields []string
		table      bool
	}{
		{
			name:       "record type",
			source:     "type [A =, B = number]",
			wantFields: []string{"A", "B"},
		},
		{
			name:       "table row type",
			source:     "type table [A =, B = number]",
			wantFields: []string{"A", "B"},
			table:      true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			program, diagnostics := Parse(tt.source)
			if len(diagnostics) != 1 {
				t.Fatalf("diagnostics = %v, want exactly one missing-type diagnostic", diagnostics)
			}
			value, ok := program.Expression.(*ast.TypeValueExpr)
			if !ok {
				t.Fatalf("expression = %#v, want type value", program.Expression)
			}

			var record *ast.RecordType
			if tt.table {
				table, ok := value.Type.(*ast.TableType)
				if !ok {
					t.Fatalf("type = %#v, want table type", value.Type)
				}
				record = table.Row
			} else {
				var ok bool
				record, ok = value.Type.(*ast.RecordType)
				if !ok {
					t.Fatalf("type = %#v, want record type", value.Type)
				}
			}

			if len(record.Fields) != len(tt.wantFields) {
				t.Fatalf("fields = %#v, want %d fields", record.Fields, len(tt.wantFields))
			}
			if record.Fields[0].Type != nil {
				t.Fatalf("malformed first field type = %#v, want nil", record.Fields[0].Type)
			}
			for i, name := range tt.wantFields {
				if record.Fields[i].Name.Name != name {
					t.Errorf("field %d name = %q, want %q", i, record.Fields[i].Name.Name, name)
				}
			}
			if record.Fields[1].Type == nil {
				t.Fatal("later valid field type was lost during recovery")
			}
		})
	}
}

func TestRecordTypeParserPreservesClosingBracketAfterMissingFieldType(t *testing.T) {
	_, diagnostics := Parse("type [A =]")
	if len(diagnostics) != 1 {
		t.Fatalf("diagnostics = %v, want only the missing-type diagnostic", diagnostics)
	}
	if diagnostics[0].Message != "expected type expression after '=' in record type field" {
		t.Fatalf("diagnostic = %q, want missing field type", diagnostics[0].Message)
	}
}


func TestFunctionTypeParserRecoversFromMissingParameterType(t *testing.T) {
	program, diagnostics := Parse("type function (x as, y as text) as logical")
	if len(diagnostics) != 1 {
		t.Fatalf("diagnostics = %v, want one missing parameter type diagnostic", diagnostics)
	}
	value, ok := program.Expression.(*ast.TypeValueExpr)
	if !ok {
		t.Fatalf("expression = %#v, want type value", program.Expression)
	}
	fn, ok := value.Type.(*ast.FunctionType)
	if !ok {
		t.Fatalf("type = %#v, want function type", value.Type)
	}
	if len(fn.Parameters) != 2 {
		t.Fatalf("parameters = %d, want both parameters preserved", len(fn.Parameters))
	}
	if fn.Parameters[1].Name.Name != "y" || fn.Parameters[1].Type == nil {
		t.Fatalf("second parameter was not recovered: %#v", fn.Parameters[1])
	}
	if fn.Return == nil {
		t.Fatal("function return type was lost")
	}
}

func TestFunctionTypeParserRecoversFromMissingAsKeyword(t *testing.T) {
	program, diagnostics := Parse("type function (x number, y as text) as logical")
	if len(diagnostics) != 1 {
		t.Fatalf("diagnostics = %v, want one missing-as diagnostic", diagnostics)
	}
	value := program.Expression.(*ast.TypeValueExpr)
	fn, ok := value.Type.(*ast.FunctionType)
	if !ok {
		t.Fatalf("type = %#v, want function type", value.Type)
	}
	if len(fn.Parameters) != 2 || fn.Parameters[1].Name.Name != "y" {
		t.Fatalf("later parameter was lost: %#v", fn.Parameters)
	}
}

func TestFunctionTypeParserRecoversFromMissingReturnType(t *testing.T) {
	program, diagnostics := Parse("type function (x as number) as")
	if len(diagnostics) != 1 {
		t.Fatalf("diagnostics = %v, want one missing return type diagnostic", diagnostics)
	}
	value := program.Expression.(*ast.TypeValueExpr)
	fn, ok := value.Type.(*ast.FunctionType)
	if !ok {
		t.Fatalf("type = %#v, want function type", value.Type)
	}
	if len(fn.Parameters) != 1 || fn.Parameters[0].Type == nil {
		t.Fatalf("parameter was damaged by missing return type: %#v", fn.Parameters)
	}
	if fn.Return == nil {
		t.Fatal("missing return type should retain a recovery node")
	}
}

func TestFunctionTypeParserRecoversFromTrailingParameterComma(t *testing.T) {
	program, diagnostics := Parse("type function (x as number,) as logical")
	if len(diagnostics) != 1 {
		t.Fatalf("diagnostics = %v, want one trailing-comma diagnostic", diagnostics)
	}
	value := program.Expression.(*ast.TypeValueExpr)
	fn, ok := value.Type.(*ast.FunctionType)
	if !ok {
		t.Fatalf("type = %#v, want function type", value.Type)
	}
	if len(fn.Parameters) != 1 || fn.Return == nil {
		t.Fatalf("function type was not recovered: %#v", fn)
	}
}


func TestFunctionTypeParserPreservesDelimitersInNestedNullableType(t *testing.T) {
	program, diagnostics := Parse("type function (x as nullable, y as text) as logical")
	if len(diagnostics) != 1 {
		t.Fatalf("diagnostics = %v, want one missing nullable inner type diagnostic", diagnostics)
	}
	value, ok := program.Expression.(*ast.TypeValueExpr)
	if !ok {
		t.Fatalf("expression = %#v, want type value", program.Expression)
	}
	fn, ok := value.Type.(*ast.FunctionType)
	if !ok {
		t.Fatalf("type = %#v, want function type", value.Type)
	}
	if len(fn.Parameters) != 2 || fn.Parameters[1].Name.Name != "y" {
		t.Fatalf("later parameter was lost: %#v", fn.Parameters)
	}
	if _, ok := fn.Parameters[0].Type.(*ast.NullableType); !ok {
		t.Fatalf("first parameter type = %#v, want nullable recovery node", fn.Parameters[0].Type)
	}
	if fn.Return == nil {
		t.Fatal("function return type was lost")
	}
}

func TestNestedFunctionTypesAreParsedRecursively(t *testing.T) {
	source := "type function (callback as function (value as number) as text) as logical"
	program, diagnostics := Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("Parse diagnostics: %v", diagnostics)
	}
	value, ok := program.Expression.(*ast.TypeValueExpr)
	if !ok {
		t.Fatalf("expression = %#v, want type value", program.Expression)
	}
	outer, ok := value.Type.(*ast.FunctionType)
	if !ok || len(outer.Parameters) != 1 {
		t.Fatalf("outer type = %#v, want one-parameter function type", value.Type)
	}
	inner, ok := outer.Parameters[0].Type.(*ast.FunctionType)
	if !ok || len(inner.Parameters) != 1 {
		t.Fatalf("callback type = %#v, want nested function type", outer.Parameters[0].Type)
	}
	if inner.Parameters[0].Name.Name != "value" || inner.Return == nil || outer.Return == nil {
		t.Fatalf("nested function type is incomplete: outer=%#v inner=%#v", outer, inner)
	}
}

func TestListTypeParserPreservesClosingBraceAfterMissingItemType(t *testing.T) {
	program, diagnostics := Parse("type function (items as {}, next as text) as logical")
	if len(diagnostics) == 0 {
		t.Fatal("expected diagnostic for missing list item type")
	}
	value, ok := program.Expression.(*ast.TypeValueExpr)
	if !ok {
		t.Fatalf("expression = %#v, want type value", program.Expression)
	}
	fn, ok := value.Type.(*ast.FunctionType)
	if !ok {
		t.Fatalf("type = %#v, want function type", value.Type)
	}
	if len(fn.Parameters) < 2 || fn.Parameters[1].Name.Name != "next" {
		t.Fatalf("later function parameter was lost: %#v", fn.Parameters)
	}
}


func TestCompoundTypesNestInsideRecordAndTableTypes(t *testing.T) {
	tests := []struct {
		name   string
		source string
	}{
		{
			name:   "function field in record",
			source: "type [Callback = function (x as number) as text]",
		},
		{
			name:   "nullable field in table row",
			source: "type table [Value = nullable number]",
		},
		{
			name:   "function field in table row",
			source: "type table [Callback = function (x as number) as text]",
		},
		{
			name:   "list of nullable values in record",
			source: "type [Values = {nullable number}]",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			program, diagnostics := Parse(tt.source)
			if len(diagnostics) != 0 {
				t.Fatalf("Parse diagnostics: %v", diagnostics)
			}
			value, ok := program.Expression.(*ast.TypeValueExpr)
			if !ok || value.Type == nil {
				t.Fatalf("expression = %#v, want type value", program.Expression)
			}
			span := value.Type.GetSpan()
			if span.End <= span.Start {
				t.Fatalf("type span = %#v, want non-empty source range", span)
			}
		})
	}
}

func TestNestedTypeParserStopsAtMaximumDepth(t *testing.T) {
	source := "type " + strings.Repeat("nullable ", MaxParseDepth+16) + "number"
	_, diagnostics := Parse(source)
	found := false
	for _, diagnostic := range diagnostics {
		if strings.Contains(diagnostic.Message, "maximum parser nesting depth") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected maximum-depth diagnostic, got %v", diagnostics)
	}
}


func TestCompoundTypeSourceSpansAreNestedAndExact(t *testing.T) {
	tests := []struct {
		name   string
		source string
		table  bool
	}{
		{
			name:   "record with function field",
			source: "type [Callback = function (x as number) as text]",
		},
		{
			name:   "table with nullable field",
			source: "type table [Value = nullable number]",
			table:  true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			program, diagnostics := Parse(tt.source)
			if len(diagnostics) != 0 {
				t.Fatalf("Parse diagnostics: %v", diagnostics)
			}
			value, ok := program.Expression.(*ast.TypeValueExpr)
			if !ok || value.Type == nil {
				t.Fatalf("expression = %#v, want type value", program.Expression)
			}
			if got, want := value.GetSpan(), (ast.Span{Start: 0, End: len(tt.source)}); got != want {
				t.Fatalf("type-value span = %#v, want %#v", got, want)
			}

			var record *ast.RecordType
			if tt.table {
				table, ok := value.Type.(*ast.TableType)
				if !ok {
					t.Fatalf("type = %#v, want table type", value.Type)
				}
				if got, want := table.GetSpan(), (ast.Span{Start: strings.Index(tt.source, "table"), End: len(tt.source)}); got != want {
					t.Fatalf("table span = %#v, want %#v", got, want)
				}
				record = table.Row
			} else {
				var ok bool
				record, ok = value.Type.(*ast.RecordType)
				if !ok {
					t.Fatalf("type = %#v, want record type", value.Type)
				}
			}
			if record == nil || len(record.Fields) != 1 {
				t.Fatalf("record = %#v, want one field", record)
			}
			field := record.Fields[0]
			if field.Type == nil {
				t.Fatal("record field type is nil")
			}
			if field.GetSpan().Start < record.GetSpan().Start ||
				field.GetSpan().End > record.GetSpan().End ||
				field.GetSpan().End < field.GetSpan().Start {
				t.Fatalf("field span %#v escapes record span %#v", field.GetSpan(), record.GetSpan())
			}
			if field.Type.GetSpan().Start < field.GetSpan().Start ||
				field.Type.GetSpan().End > field.GetSpan().End ||
				field.Type.GetSpan().End < field.Type.GetSpan().Start {
				t.Fatalf("field type span %#v escapes field span %#v", field.Type.GetSpan(), field.GetSpan())
			}
			if fn, ok := field.Type.(*ast.FunctionType); ok {
				if fn.Return == nil || len(fn.Parameters) != 1 {
					t.Fatalf("function type is incomplete: %#v", fn)
				}
				if fn.Parameters[0].GetSpan().Start < fn.GetSpan().Start ||
					fn.Parameters[0].GetSpan().End > fn.GetSpan().End {
					t.Fatalf("parameter span %#v escapes function span %#v", fn.Parameters[0].GetSpan(), fn.GetSpan())
				}
			}
		})
	}
}

func TestTypeValueUsesGuardedTypeParser(t *testing.T) {
	source := "type " + strings.Repeat("nullable ", MaxParseDepth+16) + "number"
	_, diagnostics := Parse(source)
	found := false
	for _, diagnostic := range diagnostics {
		if strings.Contains(diagnostic.Message, "maximum parser nesting depth") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected type-value parsing to enforce maximum depth, got %v", diagnostics)
	}
}


func TestDepthLimitPreservesEnclosingRecoveryBoundaries(t *testing.T) {
	tests := []struct {
		name  string
		parse func(*Parser)
	}{
		{
			name: "expression",
			parse: func(p *Parser) {
				p.parseExpression(0)
			},
		},
		{
			name: "type",
			parse: func(p *Parser) {
				p.parseType()
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := New(", 1")
			p.depth = MaxParseDepth
			before := p.index
			tt.parse(p)
			if p.index != before {
				t.Fatalf("depth recovery consumed enclosing comma: index %d -> %d", before, p.index)
			}
			if len(p.errors) != 1 || !strings.Contains(p.errors[0].Message, "maximum parser nesting depth") {
				t.Fatalf("diagnostics = %v, want one maximum-depth diagnostic", p.errors)
			}
		})
	}
}

func TestParserDepthCounterIsRestoredAfterNestedTypeAndExpression(t *testing.T) {
	p := New("nullable number")
	p.parseType()
	if p.depth != 0 {
		t.Fatalf("type parser leaked depth counter: got %d, want 0", p.depth)
	}

	p = New("(1 + 2)")
	p.parseExpression(0)
	if p.depth != 0 {
		t.Fatalf("expression parser leaked depth counter: got %d, want 0", p.depth)
	}
}


func TestMissingExpressionPreservesEnclosingDelimiters(t *testing.T) {
	tests := []struct {
		name       string
		source     string
		wantErrors int
	}{
		{name: "trailing list comma", source: "{1,}", wantErrors: 1},
		{name: "trailing invocation comma", source: "f(1,)", wantErrors: 1},
		{name: "missing if branch", source: "if true then else 2", wantErrors: 1},
		{name: "missing let value", source: "let x = in 1", wantErrors: 1},
		{name: "trailing record comma", source: "[A = 1,]", wantErrors: 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := New(tt.source)
			program := p.ParseProgram()
			if got := len(p.Errors()); got != tt.wantErrors {
				t.Fatalf("diagnostics = %v, want %d diagnostics", p.Errors(), tt.wantErrors)
			}
			if program == nil || program.Expression == nil {
				t.Fatalf("ParseProgram(%q) returned no expression", tt.source)
			}
			if got := p.current().Kind; got != token.EOF {
				t.Fatalf("parser stopped at %s instead of EOF after recovery", got)
			}
		})
	}
}

func TestMissingIdentifierPreservesClosingDelimiter(t *testing.T) {
	p := New("[A = 1,]")
	program := p.ParseProgram()
	record, ok := program.Expression.(*ast.RecordExpr)
	if !ok {
		t.Fatalf("expression = %#v, want record", program.Expression)
	}
	if len(record.Fields) != 2 {
		t.Fatalf("record fields = %d, want recovered second field", len(record.Fields))
	}
	if p.current().Kind != token.EOF {
		t.Fatalf("parser did not consume closing bracket during recovery: current=%s", p.current())
	}
}


func TestRecoveredExpressionsUseInvalidSyntaxNodes(t *testing.T) {
	tests := []struct {
		name   string
		source string
		check  func(ast.Expr) ast.Expr
	}{
		{
			name: "list element",
			source: "{1,}",
			check: func(expr ast.Expr) ast.Expr {
				list, ok := expr.(*ast.ListExpr)
				if !ok || len(list.Items) != 2 { return nil }
				return list.Items[1]
			},
		},
		{
			name: "invocation argument",
			source: "f(1,)",
			check: func(expr ast.Expr) ast.Expr {
				call, ok := expr.(*ast.InvokeExpr)
				if !ok || len(call.Arguments) != 2 { return nil }
				return call.Arguments[1].Value
			},
		},
		{
			name: "if branch",
			source: "if true then else 2",
			check: func(expr ast.Expr) ast.Expr {
				node, ok := expr.(*ast.IfExpr)
				if !ok { return nil }
				return node.Then
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			program, diagnostics := Parse(tt.source)
			if program == nil || program.Expression == nil {
				t.Fatalf("Parse(%q) returned no expression", tt.source)
			}
			node := tt.check(program.Expression)
			if _, ok := node.(*ast.InvalidExpr); !ok {
				t.Fatalf("recovered node = %#v, want *ast.InvalidExpr", node)
			}
			span := node.GetSpan()
			if span.Start.Offset < 0 || span.End.Offset < span.Start.Offset {
				t.Fatalf("invalid error-node span: %#v", span)
			}
			if len(diagnostics) == 0 {
				t.Fatal("expected a diagnostic for recovered expression")
			}
		})
	}
}

func TestParserDiagnosticsAreDeterministicForMalformedInput(t *testing.T) {
	source := "[A = 1,]"
	firstProgram, firstDiagnostics := Parse(source)
	secondProgram, secondDiagnostics := Parse(source)
	if firstProgram == nil || secondProgram == nil {
		t.Fatal("Parse returned nil program")
	}
	if len(firstDiagnostics) != len(secondDiagnostics) {
		t.Fatalf("diagnostic count changed: %d != %d", len(firstDiagnostics), len(secondDiagnostics))
	}
	for i := range firstDiagnostics {
		if firstDiagnostics[i] != secondDiagnostics[i] {
			t.Fatalf("diagnostic %d changed between parses: %#v != %#v", i, firstDiagnostics[i], secondDiagnostics[i])
		}
	}
}


func TestProgramRecordsWhetherParsingProducedDiagnostics(t *testing.T) {
	valid, validDiagnostics := Parse("1 + 2")
	if len(validDiagnostics) != 0 || valid.HasSyntaxErrors {
		t.Fatalf("valid program diagnostics=%v HasSyntaxErrors=%v", validDiagnostics, valid.HasSyntaxErrors)
	}
	invalid, invalidDiagnostics := Parse("if true then else 2")
	if len(invalidDiagnostics) == 0 || !invalid.HasSyntaxErrors {
		t.Fatalf("invalid program diagnostics=%v HasSyntaxErrors=%v; want diagnostics and syntax-error marker", invalidDiagnostics, invalid.HasSyntaxErrors)
	}
}


func TestParserRejectsDuplicateRecordTypeFields(t *testing.T) {
	for _, source := range []string{
		"type [A = number, A = text]",
		"type table [A = number, A = text]",
	} {
		t.Run(source, func(t *testing.T) {
			_, diagnostics := Parse(source)
			if len(diagnostics) == 0 {
				t.Fatalf("Parse(%q) should report duplicate record type fields", source)
			}
			found := false
			for _, diagnostic := range diagnostics {
				if strings.Contains(diagnostic.Message, "duplicate record type field") {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("Parse(%q) diagnostics = %v, want duplicate-field diagnostic", source, diagnostics)
			}
		})
	}
}

func TestParserRejectsDuplicateFunctionTypeParameters(t *testing.T) {
	source := "type function (value as number, value as text) as logical"
	_, diagnostics := Parse(source)
	if len(diagnostics) == 0 {
		t.Fatalf("Parse(%q) should report duplicate function type parameters", source)
	}
	for _, diagnostic := range diagnostics {
		if strings.Contains(diagnostic.Message, "duplicate function type parameter") {
			return
		}
	}
	t.Fatalf("Parse(%q) diagnostics = %v, want duplicate-parameter diagnostic", source, diagnostics)
}


func TestFunctionSignatureParsesExplicitGenericTypeVariables(t *testing.T) {
	expression := parseOK(t, "(value as typevar T) as typevar T => value")
	function, ok := expression.(*ast.FunctionExpr)
	if !ok {
		t.Fatalf("expression = %T, want function", expression)
	}
	parameterType, ok := function.Parameters[0].Type.(*ast.TypeVariable)
	if !ok || parameterType.Name != "T" {
		t.Fatalf("parameter type = %#v, want typevar T", function.Parameters[0].Type)
	}
	returnType, ok := function.ReturnType.(*ast.TypeVariable)
	if !ok || returnType.Name != "T" {
		t.Fatalf("return type = %#v, want typevar T", function.ReturnType)
	}
}


func TestGeneralizedIdentifierPreservesExactSpellingAndSourceSpan(t *testing.T) {
	source := "[1998 Sales Q1 = 1, A.B C = 2, let = 3]"
	expression := parseOK(t, source)
	record, ok := expression.(*ast.RecordExpr)
	if !ok || len(record.Fields) != 3 {
		t.Fatalf("expression = %#v, want record with three generalized fields", expression)
	}
	for _, test := range []struct {
		index int
		name  string
	}{
		{0, "1998 Sales Q1"},
		{1, "A.B C"},
		{2, "let"},
	} {
		field := record.Fields[test.index].Name
		if field.Name != test.name || !field.Generalized {
			t.Errorf("field %d = %#v, want generalized name %q", test.index, field, test.name)
			continue
		}
		start := strings.Index(source, test.name)
		if start < 0 {
			t.Fatalf("fixture does not contain %q", test.name)
		}
		span := field.GetSpan()
		if span.Start.Offset != start || span.End.Offset != start+len(test.name) {
			t.Errorf("field %q span = [%d,%d), want [%d,%d)", test.name,
				span.Start.Offset, span.End.Offset, start, start+len(test.name))
		}
		if got := source[span.Start.Offset:span.End.Offset]; got != test.name {
			t.Errorf("source slice for %q = %q", test.name, got)
		}
	}
}


func TestGeneralizedIdentifierPreservesSpellingInRecordTypes(t *testing.T) {
	source := "type [1998 Sales Q1 = number, A.B C = text, let = logical]"
	expression := parseOK(t, source)
	typeValue, ok := expression.(*ast.TypeValueExpr)
	if !ok {
		t.Fatalf("expression = %T, want type value", expression)
	}
	record, ok := typeValue.Type.(*ast.RecordType)
	if !ok || len(record.Fields) != 3 {
		t.Fatalf("type = %#v, want record type with three fields", typeValue.Type)
	}
	for _, test := range []struct {
		index int
		name  string
	}{
		{0, "1998 Sales Q1"},
		{1, "A.B C"},
		{2, "let"},
	} {
		field := record.Fields[test.index].Name
		if field.Name != test.name || !field.Generalized {
			t.Errorf("record type field %d = %#v, want generalized name %q", test.index, field, test.name)
			continue
		}
		start := strings.Index(source, test.name)
		span := field.GetSpan()
		if span.Start.Offset != start || span.End.Offset != start+len(test.name) {
			t.Errorf("record type field %q span = [%d,%d), want [%d,%d)", test.name,
				span.Start.Offset, span.End.Offset, start, start+len(test.name))
		}
	}
}


func TestSectionRejectsDuplicateMemberNamesAcrossSharedDeclarations(t *testing.T) {
	source := "section S; Value = 1; shared Value = 2;"
	program, diagnostics := Parse(source)
	if len(program.Sections) != 1 || len(program.Sections[0].Members) != 2 {
		t.Fatalf("parsed section = %#v, want both declarations preserved for diagnostics", program.Sections)
	}
	if len(diagnostics) != 1 {
		t.Fatalf("diagnostics = %v, want exactly one duplicate-member diagnostic", diagnostics)
	}
	if diagnostics[0].Message != `duplicate section member "Value"` {
		t.Fatalf("diagnostic message = %q", diagnostics[0].Message)
	}
	secondNameOffset := len("section S; Value = 1; shared ")
	if diagnostics[0].Span.Start.Offset != secondNameOffset {
		t.Fatalf("diagnostic starts at byte %d, want duplicate name at byte %d", diagnostics[0].Span.Start.Offset, secondNameOffset)
	}
	if !program.HasSyntaxErrors {
		t.Fatal("program.HasSyntaxErrors = false, want true")
	}
}

func TestSectionMemberNamesRemainCaseSensitive(t *testing.T) {
	_, diagnostics := Parse("section S; Value = 1; value = 2;")
	if len(diagnostics) != 0 {
		t.Fatalf("case-distinct member names produced diagnostics: %v", diagnostics)
	}
}


func TestSectionDocumentRejectsDuplicateSectionNames(t *testing.T) {
	source := "section S; A = 1; section S; B = 2;"
	program, diagnostics := Parse(source)
	if len(program.Sections) != 2 {
		t.Fatalf("sections = %d, want both declarations preserved", len(program.Sections))
	}
	if len(diagnostics) != 1 || diagnostics[0].Message != `duplicate section "S"` {
		t.Fatalf("diagnostics = %v, want one duplicate section diagnostic", diagnostics)
	}
	secondNameOffset := len("section S; A = 1; section ")
	if diagnostics[0].Span.Start.Offset != secondNameOffset {
		t.Fatalf("diagnostic starts at byte %d, want %d", diagnostics[0].Span.Start.Offset, secondNameOffset)
	}
	if !program.HasSyntaxErrors {
		t.Fatal("program.HasSyntaxErrors = false, want true")
	}
}

func TestSameSharedMemberNameAcrossSectionsRemainsValidSyntax(t *testing.T) {
	_, diagnostics := Parse("section First; shared Value = 1; section Second; shared Value = 2;")
	if len(diagnostics) != 0 {
		t.Fatalf("cross-section shared member collision is valid syntax, got diagnostics: %v", diagnostics)
	}
}
