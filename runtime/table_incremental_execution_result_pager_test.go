package runtime

import (
	"errors"
	"testing"
	"time"
)

func TestTaskResultPaginationAcrossStores(t *testing.T) {
	now := time.Unix(900, 0).UTC()
	makeLease := func(key string) TableIncrementalTaskLease {
		return TableIncrementalTaskLease{RunID:"page-run", PlanNodeID:"node-"+key, WorkerID:"worker", Token:1, ExpiresAt:now.Add(time.Hour)}
	}
	stores := map[string]TableIncrementalTaskResultPager{
		"memory": NewMemoryTableIncrementalTaskResultStore(),
		"file": func() TableIncrementalTaskResultPager {
			store, err := NewFileTableIncrementalTaskResultStore(t.TempDir())
			if err != nil { t.Fatal(err) }
			return store
		}(),
	}
	for name, pager := range stores {
		t.Run(name, func(t *testing.T) {
			store := pager.(TableIncrementalTaskResultStore)
			for _, key := range []string{"d","a","c","b","e"} {
				lease := makeLease(key)
				if _, _, err := store.Begin(lease,key,now); err != nil { t.Fatal(err) }
				if _, err := store.Commit(lease,key,[]byte(key),now); err != nil { t.Fatal(err) }
			}
			first, err := pager.ListByRunPage("page-run","",2)
			if err != nil { t.Fatal(err) }
			if len(first.Records)!=2 || first.Records[0].IdempotencyKey!="a" || first.Records[1].IdempotencyKey!="b" || first.NextCursor=="" { t.Fatalf("unexpected first page: %#v",first) }
			second, err := pager.ListByRunPage("page-run",first.NextCursor,2)
			if err != nil { t.Fatal(err) }
			if len(second.Records)!=2 || second.Records[0].IdempotencyKey!="c" || second.Records[1].IdempotencyKey!="d" || second.SnapshotID!=first.SnapshotID { t.Fatalf("unexpected second page: %#v",second) }
			third, err := pager.ListByRunPage("page-run",second.NextCursor,2)
			if err != nil { t.Fatal(err) }
			if len(third.Records)!=1 || third.Records[0].IdempotencyKey!="e" || third.NextCursor!="" { t.Fatalf("unexpected final page: %#v",third) }
			if _, err := pager.ListByRunPage("another-run",first.NextCursor,2); err == nil { t.Fatal("expected cursor to be bound to run ID") }
			if _, err := pager.ListByRunPage("page-run","not-base64!",2); err == nil { t.Fatal("expected malformed cursor rejection") }
			if _, err := pager.ListByRunPage("page-run","",0); err == nil { t.Fatal("expected invalid page size rejection") }
		})
	}
}

func TestTaskResultPaginationRejectsChangedScan(t *testing.T) {
	now := time.Unix(901,0).UTC()
	store := NewMemoryTableIncrementalTaskResultStore()
	makeLease := func(key string) TableIncrementalTaskLease {
		return TableIncrementalTaskLease{RunID:"changing-run",PlanNodeID:"node-"+key,WorkerID:"worker",Token:1,ExpiresAt:now.Add(time.Hour)}
	}
	for _, key := range []string{"a","b","c"} {
		lease:=makeLease(key)
		if _,_,err:=store.Begin(lease,key,now);err!=nil{t.Fatal(err)}
		if _,err:=store.Commit(lease,key,[]byte(key),now);err!=nil{t.Fatal(err)}
	}
	first,err:=store.ListByRunPage("changing-run","",1)
	if err!=nil{t.Fatal(err)}
	lease:=makeLease("d")
	if _,_,err:=store.Begin(lease,"d",now);err!=nil{t.Fatal(err)}
	if _,err:=store.Commit(lease,"d",[]byte("d"),now);err!=nil{t.Fatal(err)}
	_,err=store.ListByRunPage("changing-run",first.NextCursor,1)
	if !errors.Is(err,ErrTableIncrementalTaskResultScanChanged){t.Fatalf("got %v, want scan changed",err)}
}
