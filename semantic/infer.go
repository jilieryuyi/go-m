func (in *typeInferencer) addStaticTypeValueCycleDiagnostic(path []ast.Expr) {
	if in == nil || in.result == nil || len(path) == 0 { return }

	// path[0] is the consumer expression. The remaining expressions form
	// the alias chain; anchor diagnostics to that chain, not to each consumer.
	cycle := path
	if len(path) > 1 { cycle = path[1:] }
	anchorIndex := 0
	for index := 1; index < len(cycle); index++ {
		if cycle[index] == nil { continue }
		if cycle[anchorIndex] == nil ||
			cycle[index].GetSpan().Start.Offset < cycle[anchorIndex].GetSpan().Start.Offset {
			anchorIndex = index
		}
	}
	if cycle[anchorIndex] == nil { return }
	span := cycle[anchorIndex].GetSpan()

	for _, existing := range in.result.Diagnostics {
		if existing.Code == DiagnosticStaticTypeValueCycle &&
			existing.Span.Start.Offset == span.Start.Offset &&
			existing.Span.End.Offset == span.End.Offset {
			return
		}
	}

	diagnostic := Diagnostic{
		Code: DiagnosticStaticTypeValueCycle,
		Severity: SeverityError,
		Message: "cyclic static type value alias",
		Span: span,
	}
	seen := make(map[ast.Expr]bool, len(cycle))
	for _, expression := range cycle {
		if expression == nil || seen[expression] { continue }
		seen[expression] = true
		expressionSpan := expression.GetSpan()
		if expressionSpan.Start.Offset == span.Start.Offset &&
			expressionSpan.End.Offset == span.End.Offset {
			continue
		}
		diagnostic.Related = append(diagnostic.Related, RelatedInformation{
			Message: "type value alias participates in this cycle",
			Span: expressionSpan,
		})
	}
	in.result.Diagnostics = append(in.result.Diagnostics, diagnostic)
}