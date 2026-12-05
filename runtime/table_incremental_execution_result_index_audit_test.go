package runtime

import (
	"fmt"
	"os"
	"sync"
	"testing"
	"time"
)

func TestFileTaskResultRunIndexAuditReportsDanglingKey(t *testing.T) {
	store,err:=NewFileTableIncrementalTaskResultStore(t.TempDir())
	if err!=nil{t.Fatal(err)}
	now:=time.Now().UTC()
	lease:=TableIncrementalTaskLease{RunID:"run-audit",PlanNodeID:"node",WorkerID:"worker",Token:1,ExpiresAt:now.Add(time.Hour)}
	if _,_,err:=store.Begin(lease,"audit-key",now);err!=nil{t.Fatal(err)}
	if err:=os.Remove(store.recordPath("audit-key"));err!=nil{t.Fatal(err)}
	audit,err:=store.AuditRunIndex("run-audit")
	if err!=nil{t.Fatal(err)}
	if audit.Consistent||audit.IndexedRecords!=1||audit.AuthoritativeRecords!=0||len(audit.StaleKeys)!=1||audit.StaleKeys[0]!="audit-key"{
		t.Fatalf("unexpected audit result: %#v",audit)
	}
}

func TestFileTaskResultRunIndexAuditReportsMissingKey(t *testing.T) {
	store,err:=NewFileTableIncrementalTaskResultStore(t.TempDir())
	if err!=nil{t.Fatal(err)}
	now:=time.Now().UTC()
	lease:=TableIncrementalTaskLease{RunID:"run-audit-missing",PlanNodeID:"node",WorkerID:"worker",Token:1,ExpiresAt:now.Add(time.Hour)}
	if _,_,err:=store.Begin(lease,"missing-index-key",now);err!=nil{t.Fatal(err)}
	index:=taskResultRunIndexPayload{Version:taskResultRunIndexVersion,RunID:"run-audit-missing",Keys:[]string{}}
	if err:=store.writeRunIndexLocked(index);err!=nil{t.Fatal(err)}
	audit,err:=store.AuditRunIndex("run-audit-missing")
	if err!=nil{t.Fatal(err)}
	if audit.Consistent||len(audit.MissingKeys)!=1||audit.MissingKeys[0]!="missing-index-key"{
		t.Fatalf("unexpected audit result: %#v",audit)
	}
}

func TestFileTaskResultRunIndexConcurrentWritersRemainConsistent(t *testing.T) {
	store,err:=NewFileTableIncrementalTaskResultStore(t.TempDir())
	if err!=nil{t.Fatal(err)}
	const writers=24
	now:=time.Now().UTC()
	var wg sync.WaitGroup
	errs:=make(chan error,writers)
	for i:=0;i<writers;i++{
		i:=i
		wg.Add(1)
		go func(){
			defer wg.Done()
			key:=fmt.Sprintf("concurrent-key-%02d",i)
			lease:=TableIncrementalTaskLease{RunID:"run-index-concurrent",PlanNodeID:fmt.Sprintf("node-%02d",i),WorkerID:"worker",Token:1,ExpiresAt:now.Add(time.Hour)}
			if _,_,err:=store.Begin(lease,key,now);err!=nil{errs<-err;return}
			if _,err:=store.Commit(lease,key,[]byte(key),now.Add(time.Second));err!=nil{errs<-err}
		}()
	}
	wg.Wait()
	close(errs)
	for err:=range errs{t.Fatal(err)}
	records,err:=store.ListByRun("run-index-concurrent")
	if err!=nil{t.Fatal(err)}
	if len(records)!=writers{t.Fatalf("records=%d, want %d",len(records),writers)}
	audit,err:=store.AuditRunIndex("run-index-concurrent")
	if err!=nil{t.Fatal(err)}
	if !audit.Consistent||audit.IndexedRecords!=writers||audit.AuthoritativeRecords!=writers{
		t.Fatalf("index is inconsistent after concurrent writes: %#v",audit)
	}
}
