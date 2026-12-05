package runtime

import (
	"os"
	"testing"
	"time"
)

func TestFileTaskResultRunIndexListsOnlyRunAndSurvivesStoreReopen(t *testing.T) {
	dir:=t.TempDir()
	store,err:=NewFileTableIncrementalTaskResultStore(dir)
	if err!=nil{t.Fatal(err)}
	now:=time.Now().UTC()
	for _,item:=range []struct{run,node,key string}{{"run-index-a","node-a","key-a"},{"run-index-a","node-b","key-b"},{"run-index-b","node-c","key-c"}} {
		lease:=TableIncrementalTaskLease{RunID:item.run,PlanNodeID:item.node,WorkerID:"worker",Token:1,ExpiresAt:now.Add(time.Hour)}
		if _,_,err:=store.Begin(lease,item.key,now);err!=nil{t.Fatal(err)}
		if _,err:=store.Commit(lease,item.key,[]byte(item.node),now.Add(time.Second));err!=nil{t.Fatal(err)}
	}
	reopened,err:=NewFileTableIncrementalTaskResultStore(dir)
	if err!=nil{t.Fatal(err)}
	records,err:=reopened.ListByRun("run-index-a")
	if err!=nil{t.Fatal(err)}
	if len(records)!=2||records[0].IdempotencyKey!="key-a"||records[1].IdempotencyKey!="key-b"{t.Fatalf("unexpected indexed records: %#v",records)}
	indexPath:=reopened.runIndexPath("run-index-a")
	if _,err:=os.Stat(indexPath);err!=nil{t.Fatalf("per-run index was not persisted: %v",err)}
}

func TestFileTaskResultRunIndexRebuildsWhenMissingOrCorrupt(t *testing.T) {
	dir:=t.TempDir()
	store,err:=NewFileTableIncrementalTaskResultStore(dir)
	if err!=nil{t.Fatal(err)}
	now:=time.Now().UTC()
	for _,key:=range []string{"first","second"} {
		lease:=TableIncrementalTaskLease{RunID:"run-index-rebuild",PlanNodeID:key,WorkerID:"worker",Token:1,ExpiresAt:now.Add(time.Hour)}
		if _,_,err:=store.Begin(lease,key,now);err!=nil{t.Fatal(err)}
		if _,err:=store.Commit(lease,key,[]byte(key),now.Add(time.Second));err!=nil{t.Fatal(err)}
	}
	indexPath:=store.runIndexPath("run-index-rebuild")
	if err:=os.WriteFile(indexPath,[]byte("{broken"),0600);err!=nil{t.Fatal(err)}
	records,err:=store.ListByRun("run-index-rebuild")
	if err!=nil{t.Fatal(err)}
	if len(records)!=2{t.Fatalf("rebuilt records=%d, want 2",len(records))}
	if _,err:=decodeTaskResultRunIndexFile(indexPath,"run-index-rebuild");err!=nil{t.Fatalf("rebuilt index is invalid: %v",err)}
}

func decodeTaskResultRunIndexFile(path,runID string) error {
	data,err:=os.ReadFile(path)
	if err!=nil{return err}
	_,err=decodeTaskResultRunIndex(data,runID)
	return err
}

func TestFileTaskResultIndexIsPublishedBeforeNewRecord(t *testing.T) {
	dir:=t.TempDir()
	store,err:=NewFileTableIncrementalTaskResultStore(dir)
	if err!=nil{t.Fatal(err)}
	now:=time.Now().UTC()
	lease:=TableIncrementalTaskLease{RunID:"run-index-order",PlanNodeID:"node",WorkerID:"worker",Token:1,ExpiresAt:now.Add(time.Hour)}
	if _,_,err:=store.Begin(lease,"index-order-key",now);err!=nil{t.Fatal(err)}
	if _,err:=os.Stat(store.runIndexPath("run-index-order"));err!=nil{t.Fatalf("index must be durable before result publication: %v",err)}
	if _,err:=os.Stat(store.recordPath("index-order-key"));err!=nil{t.Fatalf("result record missing: %v",err)}
}
