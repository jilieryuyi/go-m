package runtime

import (
	"errors"
	"os"
	"sync"
	"testing"
	"time"
)

func TestFileTaskLeaseStoreSerializesCrossInstanceClaims(t *testing.T) {
	dir := t.TempDir()
	stores := make([]*FileTableIncrementalTaskLeaseStore, 2)
	for i := range stores {
		store, err := NewFileTableIncrementalTaskLeaseStore(dir)
		if err != nil { t.Fatal(err) }
		stores[i] = store
	}
	now := time.Now().UTC()
	var wg sync.WaitGroup
	results := make(chan TableIncrementalTaskLease, 32)
	held := make(chan error, 32)
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			store := stores[i%len(stores)]
			lease, err := store.Acquire("shared-run", "node-a", workerName(i), now, time.Minute)
			if errors.Is(err, ErrTableIncrementalTaskLeaseHeld) { held <- err; return }
			if err != nil { held <- err; return }
			results <- lease
		}(i)
	}
	wg.Wait()
	close(results)
	close(held)
	var acquired []TableIncrementalTaskLease
	for lease := range results { acquired = append(acquired, lease) }
	for err := range held {
		if !errors.Is(err, ErrTableIncrementalTaskLeaseHeld) { t.Fatalf("unexpected claim error: %v", err) }
	}
	if len(acquired) != 1 { t.Fatalf("successful claims = %d, want exactly one", len(acquired)) }
}

func TestFileTaskLeaseStorePersistsFencingTokenAcrossExpiry(t *testing.T) {
	dir := t.TempDir()
	firstStore, _ := NewFileTableIncrementalTaskLeaseStore(dir)
	secondStore, _ := NewFileTableIncrementalTaskLeaseStore(dir)
	now := time.Now().UTC()
	first, err := firstStore.Acquire("run", "task", "worker-a", now, time.Second)
	if err != nil { t.Fatal(err) }
	if current, err := secondStore.IsCurrent(first, now); err != nil || !current {
		t.Fatalf("first lease current=%v err=%v", current, err)
	}
	if _, err := secondStore.Acquire("run", "task", "worker-b", now.Add(500*time.Millisecond), time.Second); !errors.Is(err, ErrTableIncrementalTaskLeaseHeld) {
		t.Fatalf("active lease acquire error=%v, want held", err)
	}
	second, err := secondStore.Acquire("run", "task", "worker-b", first.ExpiresAt, time.Second)
	if err != nil { t.Fatal(err) }
	if second.Token != first.Token+1 { t.Fatalf("token advanced %d -> %d", first.Token, second.Token) }
	if current, err := firstStore.IsCurrent(first, first.ExpiresAt.Add(time.Nanosecond)); err != nil || current {
		t.Fatalf("stale lease current=%v err=%v", current, err)
	}
	renewed, err := secondStore.Renew(second, first.ExpiresAt.Add(time.Millisecond), time.Minute)
	if err != nil { t.Fatal(err) }
	if renewed.Token != second.Token || !renewed.ExpiresAt.After(second.ExpiresAt) {
		t.Fatalf("renew changed fencing identity unexpectedly: %#v", renewed)
	}
}

func TestFileTaskLeaseStoreFailsClosedOnCorruption(t *testing.T) {
	dir := t.TempDir()
	store, err := NewFileTableIncrementalTaskLeaseStore(dir)
	if err != nil { t.Fatal(err) }
	lease, err := store.Acquire("run", "task", "worker", time.Now().UTC(), time.Minute)
	if err != nil { t.Fatal(err) }
	path := store.recordPath(lease.RunID, lease.PlanNodeID)
	if err := os.WriteFile(path, []byte("{corrupt"), 0600); err != nil { t.Fatal(err) }
	if _, err := store.Acquire("run", "task", "other", time.Now().UTC(), time.Minute); err == nil {
		t.Fatal("corrupt lease record must fail closed")
	}
}

func TestRunUsesSharedTaskLeaseStoreForCrossExecutorFencing(t *testing.T) {
	schedule := incrementalTestSchedule()
	firstRun, err := NewTableIncrementalExecutionRun("shared-run", schedule)
	if err != nil { t.Fatal(err) }
	secondRun, err := NewTableIncrementalExecutionRun("shared-run", schedule)
	if err != nil { t.Fatal(err) }
	store := NewMemoryTableIncrementalTaskLeaseStore()
	first, ok, err := firstRun.ClaimReadyTaskWithLeaseStore(store, "worker-a", 25*time.Millisecond)
	if err != nil || !ok { t.Fatalf("first claim=%#v ok=%v err=%v", first, ok, err) }
	if _, ok, err := secondRun.ClaimReadyTaskWithLeaseStore(store, "worker-b", time.Second); err != nil || ok {
		t.Fatalf("competing claim ok=%v err=%v; want no claim", ok, err)
	}
	time.Sleep(time.Until(first.ExpiresAt) + 5*time.Millisecond)
	second, ok, err := secondRun.ClaimReadyTaskWithLeaseStore(store, "worker-b", time.Second)
	if err != nil || !ok { t.Fatalf("reclaim=%#v ok=%v err=%v", second, ok, err) }
	if second.Token <= first.Token { t.Fatalf("fencing token did not advance: %#v -> %#v", first, second) }
	if err := firstRun.CompleteTaskWithLeaseStore(store, first, nil); !errors.Is(err, ErrTableIncrementalTaskLeaseFenced) {
		t.Fatalf("stale executor completion error=%v, want fenced", err)
	}
	if err := secondRun.CompleteTaskWithLeaseStore(store, second, nil); err != nil { t.Fatal(err) }
	if err := validateIncrementalRunSnapshot(secondRun.Snapshot()); err != nil { t.Fatalf("snapshot invalid: %v", err) }
}

func TestTaskIdempotencyKeyStableAcrossAttemptsAndWorkers(t *testing.T) {
	first, err := TableIncrementalTaskIdempotencyKey("run", "node", "write-output")
	if err != nil { t.Fatal(err) }
	retry, err := TableIncrementalTaskIdempotencyKey("run", "node", "write-output")
	if err != nil { t.Fatal(err) }
	otherOperation, err := TableIncrementalTaskIdempotencyKey("run", "node", "publish-output")
	if err != nil { t.Fatal(err) }
	if first != retry { t.Fatal("logical retries must retain the same idempotency key") }
	if first == otherOperation { t.Fatal("distinct operations must have distinct idempotency keys") }
	if _, err := TableIncrementalTaskIdempotencyKey("", "node", "op"); err == nil { t.Fatal("empty run ID must be rejected") }
}

func workerName(i int) string { return string(rune('A' + i)) }

func TestRunRenewsSharedTaskLeaseAndUpdatesSnapshot(t *testing.T) {
	run, err := NewTableIncrementalExecutionRun("renew-run", incrementalTestSchedule())
	if err != nil { t.Fatal(err) }
	store := NewMemoryTableIncrementalTaskLeaseStore()
	lease, ok, err := run.ClaimReadyTaskWithLeaseStore(store, "worker", time.Second)
	if err != nil || !ok { t.Fatalf("claim=%#v ok=%v err=%v", lease, ok, err) }
	renewed, err := run.RenewTaskLeaseWithStore(store, lease, time.Minute)
	if err != nil { t.Fatal(err) }
	if !renewed.ExpiresAt.After(lease.ExpiresAt) { t.Fatal("renewal did not extend expiry") }
	run.mu.Lock()
	if got := run.leaseExpiry.Len(); got != 2 {
		run.mu.Unlock()
		t.Fatalf("expiry heap entries after shared renewal = %d, want stale+renewed entries", got)
	}
	if got := run.expiredLeaseTaskIndicesLocked(lease.ExpiresAt.Add(time.Second), 1); len(got) != 0 {
		run.mu.Unlock()
		t.Fatalf("renewed shared lease appeared expired at old deadline: %v", got)
	}
	if got := run.expiredLeaseTaskIndicesLocked(renewed.ExpiresAt.Add(time.Second), 1); len(got) != 1 || got[0] != run.taskIndex[lease.PlanNodeID] {
		run.mu.Unlock()
		t.Fatalf("renewed shared lease missing at new deadline: %v", got)
	}
	run.mu.Unlock()
	current, err := store.IsCurrent(renewed, time.Now().UTC())
	if err != nil || !current { t.Fatalf("renewed lease current=%v err=%v", current, err) }
	if err := run.CompleteTaskWithLeaseStore(store, renewed, nil); err != nil { t.Fatal(err) }
}

func TestSharedLeaseClaimUsesIndexedExpiredThenReadyCandidates(t *testing.T) {
	run := newLeaseIndexTestRun(t, "alpha-expired", "beta-ready")
	now := time.Now().UTC()
	run.mu.Lock()
	alpha := &run.snapshot.Tasks[run.taskIndex["alpha-expired"]]
	run.setTaskStateLocked(run.taskIndex["alpha-expired"], TableIncrementalTaskRunning)
	alpha.Attempt = 1
	startedAt := now.Add(-2 * time.Minute)
	alpha.StartedAt = &startedAt
	alpha.LeaseOwner = "local-stale-worker"
	alpha.LeaseToken = 1
	expiredAt := now.Add(-time.Second)
	alpha.LeaseExpiresAt = &expiredAt
	run.pushLeaseExpiryLocked(alpha)
	run.mu.Unlock()

	store := NewMemoryTableIncrementalTaskLeaseStore()
	// Another executor still owns the authoritative lease even though this
	// run's local snapshot considers the previous attempt expired.
	if _, err := store.Acquire(run.snapshot.RunID, "alpha-expired", "remote-worker", now, time.Minute); err != nil {
		t.Fatal(err)
	}
	lease, ok, err := run.ClaimReadyTaskWithLeaseStore(store, "claim-worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if !ok || lease.PlanNodeID != "beta-ready" {
		t.Fatalf("shared claim = %#v, ok=%v; want beta-ready after skipping held expired candidate", lease, ok)
	}
	if err := validateIncrementalRunSnapshot(run.Snapshot()); err != nil {
		t.Fatalf("claim produced invalid snapshot: %v", err)
	}
}


func TestSharedLeaseClaimMaintainsSchedulerIndexesAndExpiryHeap(t *testing.T) {
	run := newLeaseIndexTestRun(t, "alpha", "beta")
	store := NewMemoryTableIncrementalTaskLeaseStore()
	lease, ok, err := run.ClaimReadyTaskWithLeaseStore(store, "worker", time.Minute)
	if err != nil || !ok {
		t.Fatalf("claim = %#v, ok=%v, err=%v", lease, ok, err)
	}

	run.mu.Lock()
	if got := run.stateCounts[TableIncrementalTaskRunning]; got != 1 {
		t.Errorf("running count = %d, want 1", got)
	}
	if got := run.stateCounts[TableIncrementalTaskReady]; got != 1 {
		t.Errorf("ready count = %d, want 1", got)
	}
	if got := run.firstReadyTaskIDLocked(); got != "beta" {
		t.Errorf("first ready task = %q, want beta", got)
	}
	if got := run.leaseExpiry.Len(); got != 1 {
		t.Errorf("lease expiry heap length = %d, want 1", got)
	}
	run.mu.Unlock()

	if err := run.CompleteTaskWithLeaseStore(store, lease, nil); err != nil {
		t.Fatal(err)
	}
	run.mu.Lock()
	defer run.mu.Unlock()
	if got := run.stateCounts[TableIncrementalTaskSucceeded]; got != 1 {
		t.Errorf("succeeded count = %d, want 1", got)
	}
	if got := run.stateCounts[TableIncrementalTaskReady]; got != 1 {
		t.Errorf("ready count after completion = %d, want 1", got)
	}
	if got := run.expiredLeaseTaskIndicesLocked(time.Now().UTC().Add(2*time.Minute), 1); len(got) != 0 {
		t.Errorf("completed task remained in expired lease candidates: %v", got)
	}
}


func TestTaskLeaseStoreCompletionIsTerminalAcrossImplementations(t *testing.T) {
	fileStore, err := NewFileTableIncrementalTaskLeaseStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	stores := []struct {
		name string
		store TableIncrementalTaskLeaseStore
	}{
		{name: "memory", store: NewMemoryTableIncrementalTaskLeaseStore()},
		{name: "file", store: fileStore},
	}
	for _, tc := range stores {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Now().UTC()
			lease, err := tc.store.Acquire("terminal-run", "terminal-task", "worker-a", now, time.Minute)
			if err != nil { t.Fatal(err) }
			if err := tc.store.Complete(lease, now.Add(time.Second)); err != nil { t.Fatal(err) }
			// Retrying completion after a crash between shared commit and local
			// snapshot publication must be idempotent for the exact same lease.
			if err := tc.store.Complete(lease, now.Add(2*time.Minute)); err != nil {
				t.Fatalf("idempotent completion: %v", err)
			}
			stale := lease
			stale.WorkerID = "different-worker"
			if err := tc.store.Complete(stale, now.Add(2*time.Second)); !errors.Is(err, ErrTableIncrementalTaskLeaseFenced) {
				t.Fatalf("different completed owner error=%v; want fenced", err)
			}
			if current, err := tc.store.IsCurrent(lease, now.Add(2*time.Minute)); err != nil || current {
				t.Fatalf("completed lease current=%v err=%v; want false,nil", current, err)
			}
			if _, err := tc.store.Acquire("terminal-run", "terminal-task", "worker-b", now.Add(2*time.Minute), time.Minute); !errors.Is(err, ErrTableIncrementalTaskLeaseCompleted) {
				t.Fatalf("reacquire error=%v; want completed", err)
			}
			if _, err := tc.store.Renew(lease, now.Add(2*time.Second), time.Minute); !errors.Is(err, ErrTableIncrementalTaskLeaseFenced) {
				t.Fatalf("renew completed lease error=%v; want fenced", err)
			}
		})
	}
}

func TestCompletedSharedTaskCannotBeClaimedByAnotherExecutor(t *testing.T) {
	schedule := incrementalTestSchedule()
	firstRun, err := NewTableIncrementalExecutionRun("terminal-shared-run", schedule)
	if err != nil { t.Fatal(err) }
	secondRun, err := NewTableIncrementalExecutionRun("terminal-shared-run", schedule)
	if err != nil { t.Fatal(err) }
	store := NewMemoryTableIncrementalTaskLeaseStore()
	lease, ok, err := firstRun.ClaimReadyTaskWithLeaseStore(store, "worker-a", time.Minute)
	if err != nil || !ok { t.Fatalf("claim=%#v ok=%v err=%v", lease, ok, err) }
	if err := firstRun.CompleteTaskWithLeaseStore(store, lease, nil); err != nil { t.Fatal(err) }
	if _, ok, err := secondRun.ClaimReadyTaskWithLeaseStore(store, "worker-b", time.Minute); ok || !errors.Is(err, ErrTableIncrementalTaskLeaseCompleted) {
		t.Fatalf("second executor claim ok=%v err=%v; want terminal completion error", ok, err)
	}
	if err := validateIncrementalRunSnapshot(firstRun.Snapshot()); err != nil {
		t.Fatalf("completed run snapshot invalid: %v", err)
	}
}


func TestTaskLeaseCompletionLinearizesAgainstConcurrentAcquire(t *testing.T) {
	fileStore, err := NewFileTableIncrementalTaskLeaseStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	stores := []struct {
		name string
		store TableIncrementalTaskLeaseStore
	}{
		{name: "memory", store: NewMemoryTableIncrementalTaskLeaseStore()},
		{name: "file", store: fileStore},
	}
	for _, tc := range stores {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Now().UTC()
			lease, err := tc.store.Acquire("linear-run", "linear-task", "owner", now, time.Minute)
			if err != nil { t.Fatal(err) }
			start := make(chan struct{})
			var wg sync.WaitGroup
			errs := make(chan error, 32)
			for i := 0; i < cap(errs); i++ {
				wg.Add(1)
				go func(i int) {
					defer wg.Done()
					<-start
					_, err := tc.store.Acquire("linear-run", "linear-task", workerName(i), now, time.Minute)
					errs <- err
				}(i)
			}
			close(start)
			completeErr := tc.store.Complete(lease, now.Add(time.Millisecond))
			wg.Wait()
			close(errs)
			if completeErr != nil { t.Fatal(completeErr) }
			for err := range errs {
				if !errors.Is(err, ErrTableIncrementalTaskLeaseHeld) && !errors.Is(err, ErrTableIncrementalTaskLeaseCompleted) {
					t.Fatalf("concurrent Acquire error=%v; want held or completed", err)
				}
			}
		})
	}
}


func TestFileLeaseStoreReadsLegacyTerminalRecord(t *testing.T) {
	store, err := NewFileTableIncrementalTaskLeaseStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	record := TableIncrementalTaskLeaseRecord{
		RunID: "legacy-terminal-run",
		PlanNodeID: "legacy-terminal-task",
		Token: 7,
		UpdatedAt: time.Now().UTC(),
		Completed: true,
	}
	if err := store.writeRecord(record); err != nil { t.Fatal(err) }
	got, found, err := store.readRecord(record.RunID, record.PlanNodeID)
	if err != nil { t.Fatal(err) }
	if !found || !got.Completed || got.Token != record.Token {
		t.Fatalf("legacy terminal record = %#v, found=%v; want completed token %d", got, found, record.Token)
	}
}


func TestTaskLeaseRecordLookupAndStateAcrossImplementations(t *testing.T) {
	fileStore, err := NewFileTableIncrementalTaskLeaseStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	stores := []struct {
		name string
		store TableIncrementalTaskLeaseStore
		reader TableIncrementalTaskLeaseRecordReader
	}{
		{name: "memory", store: NewMemoryTableIncrementalTaskLeaseStore(), reader: NewMemoryTableIncrementalTaskLeaseStore()},
		{name: "file", store: fileStore, reader: fileStore},
	}
	// Use the same memory instance for both the command and read interfaces.
	stores[0].reader = stores[0].store.(TableIncrementalTaskLeaseRecordReader)
	for _, tc := range stores {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
			if _, found, err := tc.reader.Lookup("lookup-run", "task"); err != nil || found {
				t.Fatalf("missing lookup found=%v err=%v; want false,nil", found, err)
			}
			lease, err := tc.store.Acquire("lookup-run", "task", "worker-a", now, time.Minute)
			if err != nil { t.Fatal(err) }
			record, found, err := tc.reader.Lookup("lookup-run", "task")
			if err != nil || !found { t.Fatalf("active lookup found=%v err=%v", found, err) }
			if state := record.StateAt(now.Add(time.Second)); state != TableIncrementalTaskLeaseRecordActive {
				t.Fatalf("active record state=%q", state)
			}
			if state := record.StateAt(lease.ExpiresAt); state != TableIncrementalTaskLeaseRecordExpired {
				t.Fatalf("lease at exact expiry state=%q; want expired", state)
			}
			if record.Token != lease.Token || record.WorkerID != lease.WorkerID || !record.ExpiresAt.Equal(lease.ExpiresAt) {
				t.Fatalf("lookup record does not match acquired lease: %#v", record)
			}
			reclaimed, err := tc.store.Acquire("lookup-run", "task", "worker-b", lease.ExpiresAt, time.Minute)
			if err != nil { t.Fatal(err) }
			record, found, err = tc.reader.Lookup("lookup-run", "task")
			if err != nil || !found { t.Fatalf("reclaimed lookup found=%v err=%v", found, err) }
			if record.Token != reclaimed.Token || record.WorkerID != "worker-b" {
				t.Fatalf("lookup after reclaim=%#v; want token %d owned by worker-b", record, reclaimed.Token)
			}
			if err := tc.store.Complete(reclaimed, lease.ExpiresAt.Add(time.Second)); err != nil { t.Fatal(err) }
			record, found, err = tc.reader.Lookup("lookup-run", "task")
			if err != nil || !found { t.Fatalf("completed lookup found=%v err=%v", found, err) }
			if state := record.StateAt(lease.ExpiresAt.Add(2*time.Minute)); state != TableIncrementalTaskLeaseRecordCompleted {
				t.Fatalf("completed record state=%q", state)
			}
			if record.CompletedWorkerID != reclaimed.WorkerID || record.Token != reclaimed.Token {
				t.Fatalf("completed lookup lost completion identity: %#v", record)
			}
		})
	}
}

func TestTaskLeaseRecordStateAtUnclaimed(t *testing.T) {
	if got := (TableIncrementalTaskLeaseRecord{}).StateAt(time.Now().UTC()); got != TableIncrementalTaskLeaseRecordUnclaimed {
		t.Fatalf("zero record state=%q; want unclaimed", got)
	}
}


type guardedLeaseStore interface {
	Acquire(string, string, string, time.Time, time.Duration) (TableIncrementalTaskLease, error)
	WithCurrentIdentity(string, string, string, uint64, time.Time, bool, func() error) error
}

func TestLeaseCommitGuardSerializesPublicationAgainstAcquire(t *testing.T) {
	stores := []struct{name string; new func(*testing.T) guardedLeaseStore}{
		{name:"memory",new:func(t *testing.T) guardedLeaseStore{return NewMemoryTableIncrementalTaskLeaseStore()}},
		{name:"file",new:func(t *testing.T) guardedLeaseStore{s,err:=NewFileTableIncrementalTaskLeaseStore(t.TempDir());if err!=nil{t.Fatal(err)};return s}},
	}
	for _,tc:=range stores { t.Run(tc.name,func(t *testing.T){
		store:=tc.new(t)
		now:=time.Unix(1500,0).UTC()
		lease,err:=store.Acquire("guard-run","node","worker-a",now,time.Minute);if err!=nil{t.Fatal(err)}
		entered:=make(chan struct{});release:=make(chan struct{});published:=make(chan struct{})
		guardDone:=make(chan error,1)
		go func(){guardDone<-store.WithCurrentIdentity(lease.RunID,lease.PlanNodeID,lease.WorkerID,lease.Token,now,false,func()error{
			close(entered);<-release;close(published);return nil
		})}()
		<-entered
		acquireStarted:=make(chan struct{});acquireDone:=make(chan error,1)
		go func(){close(acquireStarted);_,err:=store.Acquire("guard-run","node","worker-b",lease.ExpiresAt,time.Minute);acquireDone<-err}()
		<-acquireStarted
		select{case err:=<-acquireDone:t.Fatalf("Acquire crossed active publication guard: %v",err);case <-time.After(25*time.Millisecond):}
		close(release)
		if err:=<-guardDone;err!=nil{t.Fatal(err)}
		if err:=<-acquireDone;err!=nil{t.Fatalf("Acquire after publication: %v",err)}
		select{case <-published:default:t.Fatal("lease was acquired before publication callback completed")}
	})}
}

func TestLeaseCommitGuardRejectsExpiredAndMismatchedIdentity(t *testing.T) {
	store:=NewMemoryTableIncrementalTaskLeaseStore()
	now:=time.Unix(1600,0).UTC()
	lease,err:=store.Acquire("guard-expired","node","worker-a",now,time.Second);if err!=nil{t.Fatal(err)}
	called:=false
	publish:=func()error{called=true;return nil}
	if err:=store.WithCurrentIdentity(lease.RunID,lease.PlanNodeID,lease.WorkerID,lease.Token,lease.ExpiresAt,false,publish);!errors.Is(err,ErrTableIncrementalTaskLeaseFenced){
		t.Fatalf("expired lease error=%v; want fenced",err)
	}
	if called{t.Fatal("expired lease invoked publication callback")}
	if err:=store.WithCurrentIdentity(lease.RunID,lease.PlanNodeID,"other-worker",lease.Token,now,false,publish);!errors.Is(err,ErrTableIncrementalTaskLeaseFenced){
		t.Fatalf("mismatched worker error=%v; want fenced",err)
	}
	if called{t.Fatal("mismatched identity invoked publication callback")}
}
