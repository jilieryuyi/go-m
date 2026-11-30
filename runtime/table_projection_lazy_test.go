package runtime

import "testing"

func TestLazyProjectionRemovalAndRenameCompose(t *testing.T){
	rows:=[]Value{
		mustRecord(t,RecordField{Name:"id",Value:NumberFromInt64(1)},RecordField{Name:"name",Value:TextValue("one")},RecordField{Name:"drop",Value:LogicalValue(true)}),
		mustRecord(t,RecordField{Name:"id",Value:NumberFromInt64(2)},RecordField{Name:"name",Value:TextValue("two")},RecordField{Name:"drop",Value:LogicalValue(false)}),
	}
	sourceOpens:=0
	source,err:=NewLazyTable([]TableColumn{{Name:"id"},{Name:"name"},{Name:"drop"}},func()(TableRowIterator,error){
		sourceOpens++
		return &sliceTableIterator{rows:rows},nil
	})
	if err!=nil{t.Fatal(err)}
	projected,err:=source.RemoveColumnsLazy([]string{"drop"})
	if err!=nil{t.Fatal(err)}
	renamed,err:=projected.RenameColumnsLazy([][2]string{{"id","key"},{"name","label"}})
	if err!=nil{t.Fatal(err)}
	selected,err:=renamed.SelectColumnsLazy([]string{"label","key"})
	if err!=nil{t.Fatal(err)}
	if sourceOpens!=0{t.Fatal("lazy projection opened source before consumption")}
	it,err:=selected.Iterate();if err!=nil{t.Fatal(err)}
	first,ok,err:=it.Next(NewEvaluationContext())
	if err!=nil||!ok{t.Fatalf("first row: ok=%v err=%v",ok,err)}
	label,_:=first.Field("label");key,_:=first.Field("key")
	if label.String()!=`"one"`||key.String()!="1"{t.Fatalf("projected row=%v",first)}
	if sourceOpens!=1{t.Fatalf("source opens=%d",sourceOpens)}
	if err:=it.Close();err!=nil{t.Fatal(err)}
}

func TestLazyProjectionRejectsInvalidColumns(t *testing.T){
	source,_:=NewLazyTable([]TableColumn{{Name:"id"},{Name:"name"}},func()(TableRowIterator,error){return &sliceTableIterator{},nil})
	if _,err:=source.SelectColumnsLazy([]string{"missing"});err==nil{t.Fatal("expected unknown projection column error")}
	if _,err:=source.SelectColumnsLazy([]string{"id","id"});err==nil{t.Fatal("expected duplicate projection column error")}
	if _,err:=source.RemoveColumnsLazy([]string{"id","name"});err==nil{t.Fatal("expected all-columns removal error")}
	if _,err:=source.RenameColumnsLazy([][2]string{{"id","name"}});err==nil{t.Fatal("expected rename collision error")}
}
