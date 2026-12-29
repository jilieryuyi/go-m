package semantic

import "testing"

func TestAppendGenericRelatedUniqueDeduplicatesExactDiagnosticEntries(t *testing.T) {
	location := SourceSpan{File: "generic.m", Start: 4, End: 8, StartLine: 1, StartColumn: 5, EndLine: 1, EndColumn: 9}
	otherLocation := SourceSpan{File: "generic.m", Start: 12, End: 16, StartLine: 1, StartColumn: 13, EndLine: 1, EndColumn: 17}
	diagnostic := &GenericConstraintError{}
	appendGenericRelatedUnique(diagnostic, GenericRelatedInformation{Message: "bound declared here", Location: location})
	appendGenericRelatedUnique(diagnostic, GenericRelatedInformation{Message: "bound declared here", Location: location})
	appendGenericRelatedUnique(diagnostic, GenericRelatedInformation{Message: "generic parameter declared here", Location: location})
	appendGenericRelatedUnique(diagnostic, GenericRelatedInformation{Message: "bound declared here", Location: otherLocation})

	if len(diagnostic.Related) != 3 {
		t.Fatalf("related count = %d, want 3 distinct message/location pairs: %+v", len(diagnostic.Related), diagnostic.Related)
	}
	if diagnostic.Related[0].Message != "bound declared here" ||
		diagnostic.Related[1].Message != "generic parameter declared here" ||
		diagnostic.Related[2].Location != otherLocation {
		t.Fatalf("related entries lost stable insertion order or distinct information: %+v", diagnostic.Related)
	}
}

func TestAttachGenericConstraintDeclarationLocationsIsIdempotent(t *testing.T) {
	binder := &SourceSpan{File: "generic.m", Start: 1, End: 2, StartLine: 1, StartColumn: 2, EndLine: 1, EndColumn: 3}
	bound := &SourceSpan{File: "generic.m", Start: 5, End: 10, StartLine: 1, StartColumn: 6, EndLine: 1, EndColumn: 11}
	diagnostic := &GenericConstraintError{Variable: "T"}
	parameters := []GenericParameter{{
		Name: "T", Location: binder,
		LowerBoundLocation: bound, UpperBoundLocation: bound,
	}}

	attachGenericConstraintDeclarationLocations(diagnostic, parameters)
	attachGenericConstraintDeclarationLocations(diagnostic, parameters)
	if len(diagnostic.Related) != 3 {
		t.Fatalf("related count = %d, want 3 unique declaration messages: %+v", len(diagnostic.Related), diagnostic.Related)
	}
	if diagnostic.Related[1].Location != *bound || diagnostic.Related[2].Location != *bound {
		t.Fatalf("bound declaration locations were not retained: %+v", diagnostic.Related)
	}
}
