package runtime

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestScanTableIncrementalTaskResultsStreamsAllPages(t *testing.T) {
	now:=time.Unix(1000,0).UTC()
	store:=NewMemoryTableIncrementalTaskResultStore()
	for _,key:=range []string{"e","a","d","b","c"} {
		lease:=TableIncrementalTaskLease{RunID:"stream-run",PlanNodeID:"node-"+key,WorkerID:"worker",Token:1,ExpiresAt:now.Add(time.Hour)}
		if _,_,err:=store.Begin(lease,key,now);err!=nil{t.Fatal(err)}
		if _,err:=store.Commit(lease,key,[]byte(key),now);err!=nil{t.Fatal(err)}
	}
	var keys []string
	summary,err:=ScanTableIncrementalTaskResults(context.Background(),store,"stream-run",2,func(record TableIncrementalTaskExecutionResult)error{
		keys=append(keys,record.IdempotencyKey)
		return nil
	})
	if err!=nil{t.Fatal(err)}
	if summary.RecordsVisited!=5||summary.PagesVisited!=3||summary.SnapshotID==""{t.Fatalf("unexpected summary: %#v",summary)}
	if got:=keys;len(got)!=5||got[0]!="a"||got[1]!="b"||got[2]!="c"||got[3]!="d"||got[4]!="e"{t.Fatalf("unexpected streamed keys: %#v",got)}
}

func TestScanTableIncrementalTaskResultsHonorsCancellationAndVisitorError(t *testing.T) {
	now:=time.Unix(1001,0).UTC()
	store:=NewMemoryTableIncrementalTaskResultStore()
	for _,key:=range []string{"a","b","c"} {
		lease:=TableIncrementalTaskLease{RunID:"cancel-run",PlanNodeID:"node-"+key,WorkerID:"worker",Token:1,ExpiresAt:now.Add(time.Hour)}
		if _,_,err:=store.Begin(lease,key,now);err!=nil{t.Fatal(err)}
		if _,err:=store.Commit(lease,key,[]byte(key),now);err!=nil{t.Fatal(err)}
	}
	stop:=errors.New("stop visitor")
	visited:=0
	summary,err:=ScanTableIncrementalTaskResults(context.Background(),store,"cancel-run",1,func(TableIncrementalTaskExecutionResult)error{
		visited++
		if visited==2{return stop}
		return nil
	})
	if !errors.Is(err,stop)||summary.RecordsVisited!=1{t.Fatalf("visitor error: summary=%#v err=%v",summary,err)}

	ctx,cancel:=context.WithCancel(context.Background())
	cancel()
	summary,err=ScanTableIncrementalTaskResults(ctx,store,"cancel-run",1,func(TableIncrementalTaskExecutionResult)error{return nil})
	if !errors.Is(err,context.Canceled)||summary.PagesVisited!=0{t.Fatalf("cancellation: summary=%#v err=%v",summary,err)}
}

func TestScanTableIncrementalTaskResultsRejectsInvalidArguments(t *testing.T) {
	store:=NewMemoryTableIncrementalTaskResultStore()
	if _,err:=ScanTableIncrementalTaskResults(context.Background(),store,"run",1,nil);err==nil{t.Fatal("expected nil visitor rejection")}
	if _,err:=ScanTableIncrementalTaskResults(context.Background(),store,"run",0,func(TableIncrementalTaskExecutionResult)error{return nil});err==nil{t.Fatal("expected invalid page size rejection")}
	if _,err:=ScanTableIncrementalTaskResults(context.Background(),nil,"run",1,func(TableIncrementalTaskExecutionResult)error{return nil});err==nil{t.Fatal("expected nil pager rejection")}
}
