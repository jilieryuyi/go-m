package semantic

import "testing"

func TestGroupTableSchemaRetainsKeysAndAggregationTypes(t *testing.T) {
	source := Type{Kind:TypeTable, Row:typePointer(Type{Kind:TypeRecord, Fields:[]TypeField{
		{Name:"Category", Type:primitive("text")},
		{Name:"Amount", Type:primitive("number")},
		{Name:"OptionalKey", Type:primitive("logical"), Optional:true},
	}})}
	got, err := GroupTableSchema(source, []string{"Category", "OptionalKey"}, []TableGroupColumn{{Name:"Total", Type:primitive("number")}})
	if err != nil { t.Fatal(err) }
	want := "table<record{Category: text, optional OptionalKey: logical, Total: number}>"
	if got.String() != want { t.Fatalf("schema = %s, want %s", got.String(), want) }
}

func TestGroupTableSchemaRejectsMissingAndDuplicateColumns(t *testing.T) {
	source := Type{Kind:TypeTable, Row:typePointer(Type{Kind:TypeRecord, Fields:[]TypeField{{Name:"Key", Type:primitive("text")}}})}
	cases := []struct{name string; keys []string; aggregations []TableGroupColumn}{
		{"missing key", []string{"Missing"}, nil},
		{"duplicate key", []string{"Key","Key"}, nil},
		{"aggregation collides with key", []string{"Key"}, []TableGroupColumn{{Name:"Key",Type:primitive("number")}}},
		{"duplicate aggregation", []string{"Key"}, []TableGroupColumn{{Name:"Total",Type:primitive("number")},{Name:"Total",Type:primitive("number")}}},
	}
	for _, test := range cases {
		if _, err := GroupTableSchema(source,test.keys,test.aggregations); err == nil { t.Errorf("%s: expected error",test.name) }
	}
	if _, err := GroupTableSchema(source,nil,nil); err == nil { t.Fatal("expected empty key error") }
}
