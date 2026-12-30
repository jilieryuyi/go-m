package runtime

import "testing"

func TestHashAndNestedLoopJoinMatchForCompositeFallbackKeys(t *testing.T) {
  left := joinTestTable(t, []TableColumn{{Name:"a"},{Name:"b"},{Name:"left_tag"}},
    joinTestNumberRow(t, RecordField{Name:"a",Value:NullValue()}, RecordField{Name:"b",Value:ListValue(NumberFromInt64(1))}, RecordField{Name:"left_tag",Value:TextValue("L0")}),
    joinTestNumberRow(t, RecordField{Name:"a",Value:ListValue(NumberFromInt64(1))}, RecordField{Name:"b",Value:NullValue()}, RecordField{Name:"left_tag",Value:TextValue("L1")}),
    joinTestNumberRow(t, RecordField{Name:"a",Value:ListValue(NumberFromInt64(2))}, RecordField{Name:"b",Value:ListValue(NumberFromInt64(3))}, RecordField{Name:"left_tag",Value:TextValue("L2")}),
    joinTestNumberRow(t, RecordField{Name:"a",Value:ListValue(NumberFromInt64(1))}, RecordField{Name:"b",Value:NullValue()}, RecordField{Name:"left_tag",Value:TextValue("L3")}),
  )
  right := joinTestTable(t, []TableColumn{{Name:"x"},{Name:"y"},{Name:"right_tag"}},
    joinTestNumberRow(t, RecordField{Name:"x",Value:NullValue()}, RecordField{Name:"y",Value:ListValue(NumberFromInt64(1))}, RecordField{Name:"right_tag",Value:TextValue("R0")}),
    joinTestNumberRow(t, RecordField{Name:"x",Value:ListValue(NumberFromInt64(1))}, RecordField{Name:"y",Value:NullValue()}, RecordField{Name:"right_tag",Value:TextValue("R1")}),
    joinTestNumberRow(t, RecordField{Name:"x",Value:ListValue(NumberFromInt64(1))}, RecordField{Name:"y",Value:NullValue()}, RecordField{Name:"right_tag",Value:TextValue("R2")}),
    joinTestNumberRow(t, RecordField{Name:"x",Value:ListValue(NumberFromInt64(9))}, RecordField{Name:"y",Value:NullValue()}, RecordField{Name:"right_tag",Value:TextValue("R3")}),
  )
  kinds := []JoinKind{JoinKindInner,JoinKindLeftOuter,JoinKindRightOuter,JoinKindFullOuter,JoinKindLeftAnti,JoinKindRightAnti,JoinKindLeftSemi,JoinKindRightSemi}
  signature := func(t *testing.T, table *Table) []string {
    t.Helper()
    result := make([]string,0,table.RowCount())
    for rowIndex,row := range table.rows {
      leftValue,leftFound,leftErr := row.FieldWithContext("left_tag",NewEvaluationContext())
      rightValue,rightFound,rightErr := row.FieldWithContext("right_tag",NewEvaluationContext())
      if leftErr != nil || rightErr != nil { t.Fatalf("row %d field errors: left=%v right=%v",rowIndex,leftErr,rightErr) }
      leftTag,rightTag := "<absent>","<absent>"
      if leftFound && leftValue.Kind()!=KindNull { leftTag=leftValue.String() }
      if rightFound && rightValue.Kind()!=KindNull { rightTag=rightValue.String() }
      result=append(result,leftTag+"|"+rightTag)
    }
    return result
  }
  for _,kind := range kinds {
    t.Run(joinKindName(kind),func(t *testing.T) {
      hash,err := left.joinLazyWithStrategy(right,[]string{"a","b"},[]string{"x","y"},kind,JoinStrategyHash)
      if err != nil { t.Fatal(err) }
      nested,err := left.joinLazyWithStrategy(right,[]string{"a","b"},[]string{"x","y"},kind,JoinStrategyNestedLoop)
      if err != nil { t.Fatal(err) }
      hashRows,err := hash.Materialize(NewEvaluationContext(),0); if err != nil { t.Fatal(err) }
      nestedRows,err := nested.Materialize(NewEvaluationContext(),0); if err != nil { t.Fatal(err) }
      want,got := signature(t,hashRows),signature(t,nestedRows)
      if len(want)!=len(got) { t.Fatalf("row count differs: hash=%v nested=%v",want,got) }
      for i := range want { if want[i]!=got[i] { t.Fatalf("row %d differs: hash=%q nested=%q",i,want[i],got[i]) } }
    })
  }
}
