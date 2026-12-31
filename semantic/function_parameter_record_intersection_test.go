package semantic

import "testing"

func TestNarrowerFunctionParameterTypeIntersectsRecordFields(t *testing.T) {
	number := primitive("number")
	textType := primitive("text")
	left := Type{Kind:TypeRecord, Open:true, Fields:[]TypeField{
		{Name:"id",Type:NullableType(number)},
		{Name:"label",Type:textType,Optional:true},
	}}
	right := Type{Kind:TypeRecord, Open:true, Fields:[]TypeField{
		{Name:"id",Type:number,Optional:true},
		{Name:"active",Type:primitive("logical")},
	}}
	forward, ok := narrowerFunctionParameterType(left,right)
	if !ok { t.Fatal("expected record intersection") }
	reverse, ok := narrowerFunctionParameterType(right,left)
	if !ok { t.Fatal("expected reverse record intersection") }
	if forward.Kind!=TypeRecord || reverse.Kind!=TypeRecord { t.Fatal("intersection must be record") }
	if forward.Open!=true || reverse.Open!=true { t.Fatalf("open flags = %v/%v, want true/true",forward.Open,reverse.Open) }
	for _, got := range []Type{forward,reverse} {
		id, idOK := findTypeField(got.Fields,"id")
		if !idOK || id.Type.String()!="number" || id.Optional { t.Fatalf("id field = %+v, want required number",id) }
		label, labelOK := findTypeField(got.Fields,"label")
		if !labelOK || !label.Optional { t.Fatalf("label field = %+v, want optional",label) }
		active, activeOK := findTypeField(got.Fields,"active")
		if !activeOK || active.Optional { t.Fatalf("active field = %+v, want required",active) }
	}
}

func TestNarrowerFunctionParameterTypeRejectsConflictingClosedRecords(t *testing.T) {
	left := Type{Kind:TypeRecord,Fields:[]TypeField{{Name:"left",Type:primitive("number")}}}
	right := Type{Kind:TypeRecord,Fields:[]TypeField{{Name:"right",Type:primitive("number")}}}
	if got,ok:=narrowerFunctionParameterType(left,right); !ok || got.Kind!=TypeNever {
		t.Fatalf("intersection of disjoint closed records = %s (ok=%v), want never",got.String(),ok)
	}
}

func TestNarrowerFunctionParameterTypeRecordOptionalityAndOpenRules(t *testing.T) {
	number:=primitive("number")
	required:=Type{Kind:TypeRecord,Fields:[]TypeField{{Name:"id",Type:number}}}
	optionalOpen:=Type{Kind:TypeRecord,Open:true,Fields:[]TypeField{{Name:"id",Type:number,Optional:true}}}
	got,ok:=narrowerFunctionParameterType(required,optionalOpen)
	if !ok { t.Fatal("expected open/closed record intersection") }
	if got.Open { t.Fatal("intersection with closed record must be closed") }
	id,exists:=findTypeField(got.Fields,"id")
	if !exists || id.Optional { t.Fatalf("id field = %+v, want required",id) }
}

func TestNarrowerFunctionParameterTypeAllowsOmissionOfConflictingOptionalRecordField(t *testing.T) {
	left:=Type{Kind:TypeRecord,Fields:[]TypeField{{Name:"tag",Type:primitive("number"),Optional:true}}}
	right:=Type{Kind:TypeRecord}
	got,ok:=narrowerFunctionParameterType(left,right)
	if !ok || got.Kind!=TypeRecord || len(got.Fields)!=0 || got.Open {
		t.Fatalf("optional forbidden field intersection=%s (ok=%v), want empty closed record",got.String(),ok)
	}
}

func TestNarrowerFunctionParameterTypeRequiredDisjointRecordFieldIsNever(t *testing.T) {
	left:=Type{Kind:TypeRecord,Fields:[]TypeField{{Name:"tag",Type:primitive("number")}}}
	right:=Type{Kind:TypeRecord}
	got,ok:=narrowerFunctionParameterType(left,right)
	if !ok || got.Kind!=TypeNever {
		t.Fatalf("required forbidden field intersection=%s (ok=%v), want never",got.String(),ok)
	}
}

func TestNarrowerFunctionParameterTypeRequiredFieldWithEmptyDomainIsNever(t *testing.T) {
	left:=Type{Kind:TypeRecord,Fields:[]TypeField{{Name:"id",Type:primitive("number")}}}
	right:=Type{Kind:TypeRecord,Fields:[]TypeField{{Name:"id",Type:primitive("text")}}}
	got,ok:=narrowerFunctionParameterType(left,right)
	if !ok || got.Kind!=TypeNever {
		t.Fatalf("required field empty-domain intersection=%s (ok=%v), want never",got.String(),ok)
	}
}

func TestNarrowerFunctionParameterTypeOptionalFieldWithEmptyDomainCanBeAbsent(t *testing.T) {
	left:=Type{Kind:TypeRecord,Fields:[]TypeField{{Name:"id",Type:primitive("number"),Optional:true}}}
	right:=Type{Kind:TypeRecord,Fields:[]TypeField{{Name:"id",Type:primitive("text"),Optional:true}}}
	got,ok:=narrowerFunctionParameterType(left,right)
	if !ok || got.Kind!=TypeRecord {
		t.Fatalf("optional empty-domain field intersection=%s (ok=%v), want record",got.String(),ok)
	}
	field,exists:=findTypeField(got.Fields,"id")
	if !exists || !field.Optional || field.Type.Kind!=TypeNever {
		t.Fatalf("field=%+v (exists=%v), want optional never field",field,exists)
	}
}
