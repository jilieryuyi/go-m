package runtime

import (
 "errors"
 "fmt"
 "os"
 "os/exec"
 "path/filepath"
 "testing"
)

func TestWALReaderLeaseV1LifecycleAndRetentionGate(t *testing.T) {
 dir:=t.TempDir()
 first,err:=AcquireFileResourceRecoveryTaskConsumerWALReaderLeaseV1(dir);if err!=nil{t.Fatal(err)}
 second,err:=AcquireFileResourceRecoveryTaskConsumerWALReaderLeaseV1(dir);if err!=nil{t.Fatal(err)}
 gate,err:=AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(dir);if err!=nil{t.Fatal(err)}
 count,err:=gate.ReaderCount();if err!=nil{t.Fatal(err)};if count!=2{t.Fatalf("reader count=%d, want 2",count)}
 if err:=gate.Release();err!=nil{t.Fatal(err)}
 if err:=first.Release();err!=nil{t.Fatal(err)}
 gate,err=AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(dir);if err!=nil{t.Fatal(err)}
 count,err=gate.ReaderCount();if err!=nil{t.Fatal(err)};if count!=1{t.Fatalf("reader count=%d, want 1",count)}
 if err:=gate.Release();err!=nil{t.Fatal(err)}
 if err:=second.Release();err!=nil{t.Fatal(err)}
 gate,err=AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(dir);if err!=nil{t.Fatal(err)}
 count,err=gate.ReaderCount();if err!=nil{t.Fatal(err)};if count!=0{t.Fatalf("reader count=%d, want 0",count)}
 if err:=gate.Release();err!=nil{t.Fatal(err)}
}

func TestWALReaderLeaseV1RejectsRetentionInProgress(t *testing.T) {
 dir:=t.TempDir()
 if err:=os.WriteFile(filepath.Join(dir,resourceRecoveryTaskConsumerWALRetentionFenceNameV1),[]byte("retention"),0600);err!=nil{t.Fatal(err)}
 if _,err:=AcquireFileResourceRecoveryTaskConsumerWALReaderLeaseV1(dir);!errors.Is(err,ErrResourceRecoveryTaskConsumerWALRetentionInProgressV1){
  t.Fatalf("lease acquisition during retention returned %v",err)
 }
}

func TestWALReaderLeaseV1ReleaseDoesNotRemoveReplacement(t *testing.T) {
 dir:=t.TempDir()
 lease,err:=AcquireFileResourceRecoveryTaskConsumerWALReaderLeaseV1(dir);if err!=nil{t.Fatal(err)}
 if err:=os.Remove(lease.path);err!=nil{t.Fatal(err)}
 if err:=os.WriteFile(lease.path,[]byte("replacement"),0600);err!=nil{t.Fatal(err)}
 if err:=lease.Release();!errors.Is(err,ErrResourceRecoveryTaskConsumerWALReaderLeaseLostV1){
  t.Fatalf("replacement ownership loss returned %v",err)
 }
 data,err:=os.ReadFile(lease.path);if err!=nil{t.Fatal(err)}
 if string(data)!="replacement"{t.Fatalf("replacement lease was changed: %q",data)}
}

func TestWALReaderGateV1IsExclusive(t *testing.T) {
 dir:=t.TempDir()
 gate,err:=AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(dir);if err!=nil{t.Fatal(err)}
 if _,err:=AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(dir);!errors.Is(err,os.ErrExist){
  t.Fatalf("second reader gate acquisition returned %v",err)
 }
 if err:=gate.Release();err!=nil{t.Fatal(err)}
 if _,err:=AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(dir);err!=nil{t.Fatalf("gate could not be reacquired: %v",err)}
}


func TestWALReaderGateV1SubprocessContentionHelper(t *testing.T) {
	if os.Getenv("GO_WAL_READER_GATE_CONTENTION_HELPER") != "1" {
		return
	}
	dir := os.Getenv("GO_WAL_READER_GATE_CONTENTION_DIR")
	if dir == "" {
		os.Exit(2)
	}
	gate, err := AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(dir)
	if errors.Is(err, os.ErrExist) {
		os.Exit(0)
	}
	if err != nil {
		os.Exit(3)
	}
	_ = gate.Release()
	os.Exit(4)
}

func TestWALReaderGateV1ExcludesOtherProcesses(t *testing.T) {
	dir := t.TempDir()
	gate, err := AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := gate.Release(); err != nil {
			t.Errorf("release parent gate: %v", err)
		}
	}()

	command := exec.Command(os.Args[0], "-test.run=^TestWALReaderGateV1SubprocessContentionHelper$")
	command.Env = append(os.Environ(),
		"GO_WAL_READER_GATE_CONTENTION_HELPER=1",
		"GO_WAL_READER_GATE_CONTENTION_DIR="+dir,
	)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("second process did not observe exclusive gate ownership: %v: %s", err, output)
	}
}

func TestWALReaderLeaseV1FenceAndGateOrdering(t *testing.T) {
	dir := t.TempDir()
	lease, err := AcquireFileResourceRecoveryTaskConsumerWALReaderLeaseV1(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := lease.Release(); err != nil {
			t.Errorf("release reader lease: %v", err)
		}
	}()

	// Retention publishes its fence before acquiring the reader gate. Once
	// the gate is held, the pre-existing lease must remain visible and block
	// lifecycle mutation; the fence prevents any subsequent lease admission.
	fencePath := filepath.Join(dir, resourceRecoveryTaskConsumerWALRetentionFenceNameV1)
	if err := os.WriteFile(fencePath, []byte("pid=test\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := AcquireFileResourceRecoveryTaskConsumerWALReaderLeaseV1(dir); !errors.Is(err, ErrResourceRecoveryTaskConsumerWALRetentionInProgressV1) {
		t.Fatalf("new reader admission after fence returned %v", err)
	}
	gate, err := AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(dir)
	if err != nil {
		t.Fatal(err)
	}
	count, countErr := gate.ReaderCount()
	releaseErr := gate.Release()
	if countErr != nil {
		t.Fatal(countErr)
	}
	if releaseErr != nil {
		t.Fatal(releaseErr)
	}
	if count != 1 {
		t.Fatalf("retention gate observed %d readers, want existing lease count 1", count)
	}
}


func TestWALReaderGateV1ConcurrentSubprocessContention(t *testing.T) {
	dir := t.TempDir()
	gate, err := AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := gate.Release(); err != nil {
			t.Errorf("release parent gate: %v", err)
		}
	}()

	const workers = 8
	start := make(chan struct{})
	results := make(chan error, workers)
	for i := 0; i < workers; i++ {
		go func() {
			<-start
			command := exec.Command(os.Args[0], "-test.run=^TestWALReaderGateV1SubprocessContentionHelper$")
			command.Env = append(os.Environ(),
				"GO_WAL_READER_GATE_CONTENTION_HELPER=1",
				"GO_WAL_READER_GATE_CONTENTION_DIR="+dir,
			)
			output, runErr := command.CombinedOutput()
			if runErr != nil {
				results <- fmt.Errorf("contending child unexpectedly acquired or failed gate: %w: %s", runErr, output)
				return
			}
			results <- nil
		}()
	}
	close(start)
	for i := 0; i < workers; i++ {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
}

func TestWALReaderGateV1MalformedLeaseStillBlocksLifecycle(t *testing.T) {
	dir := t.TempDir()
	readerDir := filepath.Join(dir, resourceRecoveryTaskConsumerWALReaderDirectoryV1)
	if err := os.MkdirAll(readerDir, 0700); err != nil {
		t.Fatal(err)
	}
	leasePath := filepath.Join(readerDir, "reader-corrupt.lease")
	if err := os.WriteFile(leasePath, []byte("not-valid-metadata\n"), 0600); err != nil {
		t.Fatal(err)
	}

	gate, err := AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(dir)
	if err != nil {
		t.Fatal(err)
	}
	count, countErr := gate.ReaderCount()
	releaseErr := gate.Release()
	if countErr != nil {
		t.Fatal(countErr)
	}
	if releaseErr != nil {
		t.Fatal(releaseErr)
	}
	if count != 1 {
		t.Fatalf("malformed lease was not counted conservatively: got %d, want 1", count)
	}
	if _, err := os.Stat(leasePath); err != nil {
		t.Fatalf("malformed lease was removed during accounting: %v", err)
	}
}
