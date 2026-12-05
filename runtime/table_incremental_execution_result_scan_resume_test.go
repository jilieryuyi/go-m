package runtime

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestResumeScanTableIncrementalTaskResultsContinuesAtSavedPage(t *testing.T) {
	now:=time.Unix(2000,0).UTC()
	store:=NewMemoryTableIncrementalTaskResultStore()
	for _,key:=range []string{"a","b","c","d","e"} {
		lease:=TableIncrementalTaskLease{RunID:"resume-run",PlanNodeID:"node-"+key,WorkerID:"worker",Token:1,ExpiresAt:now.Add(time.Hour)}
		if _,_,err:=store.Begin(lease,key,now);err!=nil{t.Fatal(err)}
		if _,err:=store.Commit(lease,key,[]byte(key),now);err!=nil{t.Fatal(err)}
	}
	stop:=errors.New("pause after first page")
	first,err:=ScanTableIncrementalTaskResults(context.Background(),store,"resume-run",2,func(TableIncrementalTaskExecutionResult)error{return nil})
	if err!=nil{t.Fatal(err)}
	if first.NextCursor==""||first.SnapshotID==""{t.Fatalf("expected continuation state: %#v",first)}
	// Resume from the page boundary saved by a previous scan. The initial
	// scan already consumed all pages; this explicit resume uses its first-page
	// boundary, captured separately below.
	page,err:=store.ListByRunPage("resume-run","",2)
	if err!=nil{t.Fatal(err)}
	partial,err:=ResumeScanTableIncrementalTaskResults(context.Background(),store,"resume-run",2,page.SnapshotID,page.NextCursor,func(TableIncrementalTaskExecutionResult)error{return stop})
	if !errors.Is(err,stop)||partial.RecordsVisited!=1||partial.NextCursor!=page.NextCursor{t.Fatalf("unexpected interrupted scan: %#v %v",partial,err)}
	rest,err:=ResumeScanTableIncrementalTaskResults(context.Background(),store,"resume-run",2,page.SnapshotID,page.NextCursor,func(TableIncrementalTaskExecutionResult)error{return nil})
	if err!=nil{t.Fatal(err)}
	if rest.RecordsVisited!=3||rest.SnapshotID!=page.SnapshotID||rest.NextCursor!=""{t.Fatalf("unexpected resumed scan: %#v",rest)}
}

func TestResumeScanTableIncrementalTaskResultsRejectsIncompleteResumeIdentity(t *testing.T) {
	store:=NewMemoryTableIncrementalTaskResultStore()
	_,err:=ResumeScanTableIncrementalTaskResults(context.Background(),store,"run",1,"snapshot","",func(TableIncrementalTaskExecutionResult)error{return nil})
	if err==nil{t.Fatal("expected incomplete resume identity rejection")}
	_,err=ResumeScanTableIncrementalTaskResults(context.Background(),store,"run",1,"","cursor",func(TableIncrementalTaskExecutionResult)error{return nil})
	if err==nil{t.Fatal("expected incomplete resume identity rejection")}
}
