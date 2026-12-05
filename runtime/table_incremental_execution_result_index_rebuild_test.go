package runtime

import (
	"os"
	"testing"
	"time"
)

func TestFileTaskResultRunIndexDetectsAndRepairsDanglingEntryExplicitly(t *testing.T) {
	store,err:=NewFileTableIncrementalTaskResultStore(t.TempDir())
	if err!=nil{t.Fatal(err)}
	now:=time.Now().UTC()
	lease:=TableIncrementalTaskLease{RunID:"run-dangling-index",PlanNodeID:"node",WorkerID:"worker",Token:1,ExpiresAt:now.Add(time.Hour)}
	if _,_,err:=store.Begin(lease,"dangling-key",now);err!=nil{t.Fatal(err)}
	if err:=os.Remove(store.recordPath("dangling-key"));err!=nil{t.Fatal(err)}
	if _,err:=store.ListByRun("run-dangling-index");err==nil{t.Fatal("dangling index entry must fail closed")}
	if err:=store.RebuildRunIndex("run-dangling-index");err!=nil{t.Fatal(err)}
	records,err:=store.ListByRun("run-dangling-index")
	if err!=nil{t.Fatal(err)}
	if len(records)!=0{t.Fatalf("records after explicit rebuild=%d, want 0",len(records))}
}
