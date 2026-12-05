package semantic

import "testing"

func TestAnalysisSnapshotPreservesSymbolIdentityWithinEachGeneration(t *testing.T) {
	program := parseProgramForResolution(t, "section Provider; shared Base = 40; section Consumer; Result = Provider!Base;")
	original := AnalyzeProgramWithDependencies(program, nil)
	if original == nil || original.Model == nil || original.Resolution == nil {
		t.Fatal("analysis did not produce model and resolution")
	}
	section := original.Model.Sections["Provider"]
	member := section.Members[0]
	originalSymbol := original.Model.Shared["Base"][0]
	if originalSymbol == nil {
		t.Fatal("shared symbol missing from model index")
	}

	assertIdentity := func(t *testing.T, result *AnalysisResult, wantDifferentFrom *Symbol) *Symbol {
		t.Helper()
		modelSymbol := result.Model.Shared["Base"][0]
		orderedSymbol := result.Model.OrderedShared[0]
		globalSymbol := result.Resolution.Global.Symbols["Base"]
		sectionSymbol := result.Resolution.Sections[section].Symbols["Base"]
		declarationSymbol := result.Resolution.DeclarationSymbols[member]
		if modelSymbol == nil || modelSymbol != orderedSymbol || modelSymbol != globalSymbol ||
			modelSymbol != sectionSymbol || modelSymbol != declarationSymbol {
			t.Fatal("shared symbol identity diverged across model and resolution indexes")
		}
		if modelSymbol == wantDifferentFrom {
			t.Fatal("snapshot reused a mutable symbol record from another generation")
		}
		foundSectionAccess := false
		for _, binding := range result.Resolution.NodeBindings {
			if binding != nil && binding.Kind == BindingSectionAccess {
				foundSectionAccess = true
				if binding.Symbol != modelSymbol {
					t.Fatal("section-access binding does not share canonical symbol identity")
				}
			}
		}
		if !foundSectionAccess {
			t.Fatal("expected a section-access binding for Provider!Base")
		}
		if result.Model.Program != program {
			t.Fatal("snapshot did not preserve canonical AST program identity")
		}
		return modelSymbol
	}

	if err := original.Validate(); err != nil {
		t.Fatalf("original result invalid: %v", err)
	}
	snapshot := original.Snapshot()
	if err := snapshot.Validate(); err != nil {
		t.Fatalf("first snapshot invalid: %v", err)
	}
	firstSymbol := assertIdentity(t, snapshot, originalSymbol)
	if firstSymbol == originalSymbol {
		t.Fatal("first snapshot aliases original symbol")
	}

	second := snapshot.Snapshot()
	if err := second.Validate(); err != nil {
		t.Fatalf("second snapshot invalid: %v", err)
	}
	secondSymbol := assertIdentity(t, second, firstSymbol)
	if secondSymbol == originalSymbol {
		t.Fatal("second snapshot aliases original symbol")
	}

	firstSymbol.Shared = false
	if !originalSymbol.Shared || !secondSymbol.Shared {
		t.Fatal("mutating one generation's symbol leaked into another generation")
	}
	if err := original.Validate(); err != nil {
		t.Fatalf("mutating snapshots changed original result: %v", err)
	}
}
