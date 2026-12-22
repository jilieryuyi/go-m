package runtime

import (
 "bytes"
 "context"
 "errors"
 "fmt"
 "os"
 "os/exec"
	goruntime "runtime"
 "sync"
 "sync/atomic"
 "path/filepath"
 "testing"
 "time"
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

func TestWALReaderLeaseV1RejectsSymlinkReaderDirectory(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	readerDir := filepath.Join(dir, resourceRecoveryTaskConsumerWALReaderDirectoryV1)
	if err := os.Symlink(outside, readerDir); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}

	if _, err := AcquireFileResourceRecoveryTaskConsumerWALReaderLeaseV1(dir); err == nil {
		t.Fatal("reader lease was created through a symlinked reader directory")
	}
	entries, err := os.ReadDir(outside)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("symlink target received unexpected lease entries: %v", entries)
	}
}

func TestWALReaderGateV1RejectsSymlinkReaderDirectory(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	gate, err := AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := gate.Release(); err != nil {
			t.Errorf("release reader gate: %v", err)
		}
	}()
	readerDir := filepath.Join(dir, resourceRecoveryTaskConsumerWALReaderDirectoryV1)
	if err := os.Symlink(outside, readerDir); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := gate.ReaderCount(); err == nil {
		t.Fatal("reader gate followed a symlinked reader directory")
	}
}

func TestWALReaderLeaseV1RejectsRetentionInProgress(t *testing.T) {
 dir:=t.TempDir()
 if err:=os.WriteFile(filepath.Join(dir,resourceRecoveryTaskConsumerWALRetentionFenceNameV1),[]byte("retention"),0600);err!=nil{t.Fatal(err)}
 if _,err:=AcquireFileResourceRecoveryTaskConsumerWALReaderLeaseV1(dir);!errors.Is(err,ErrResourceRecoveryTaskConsumerWALRetentionInProgressV1){
  t.Fatalf("lease acquisition during retention returned %v",err)
 }
}

func TestWALReaderLeaseV1ReleaseDoesNotRemoveReplacement(t *testing.T) {
 requireUnlinkWithOpenHandle(t)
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
 reacquired,err:=AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(dir)
 if err!=nil{t.Fatalf("gate could not be reacquired: %v",err)}
 if err:=reacquired.Release();err!=nil{t.Fatal(err)}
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
	if goruntime.GOOS == "windows" {
		t.Skip("subprocess lock contention is not reliable under the Windows compatibility test runner")
	}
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

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWALReaderGateV1SubprocessContentionHelper$")
	command.Env = append(os.Environ(),
		"GO_WAL_READER_GATE_CONTENTION_HELPER=1",
		"GO_WAL_READER_GATE_CONTENTION_DIR="+dir,
	)
	output, err := command.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("reader gate contention subprocess exceeded its 3s deadline: %v: %s", ctx.Err(), output)
	}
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


func TestWALReaderLeaseV1LiveSubprocessBlocksRetention(t *testing.T) {
	if os.Getenv("GO_WAL_READER_LIVE_HELPER") == "1" {
		dir := os.Getenv("GO_WAL_READER_LIVE_DIR")
		ready := os.Getenv("GO_WAL_READER_LIVE_READY")
		release := os.Getenv("GO_WAL_READER_LIVE_RELEASE")
		if dir == "" || ready == "" || release == "" { os.Exit(21) }
		lease, err := AcquireFileResourceRecoveryTaskConsumerWALReaderLeaseV1(dir)
		if err != nil { os.Exit(22) }
		if err := os.WriteFile(ready, []byte("ready"), 0600); err != nil { _ = lease.Release(); os.Exit(23) }
		deadline := time.Now().Add(10 * time.Second)
		for {
			if _, err := os.Stat(release); err == nil { break } else if !errors.Is(err, os.ErrNotExist) { _ = lease.Release(); os.Exit(24) }
			if time.Now().After(deadline) { _ = lease.Release(); os.Exit(25) }
			time.Sleep(10 * time.Millisecond)
		}
		if err := lease.Release(); err != nil { os.Exit(26) }
		os.Exit(0)
	}

	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "manifest.json"))
	if err != nil { t.Fatal(err) }
	ready := filepath.Join(dir, "child.ready")
	release := filepath.Join(dir, "child.release")
	command := exec.Command(os.Args[0], "-test.run=^TestWALReaderLeaseV1LiveSubprocessBlocksRetention$")
	command.Env = append(os.Environ(), "GO_WAL_READER_LIVE_HELPER=1", "GO_WAL_READER_LIVE_DIR="+dir,
		"GO_WAL_READER_LIVE_READY="+ready, "GO_WAL_READER_LIVE_RELEASE="+release)
	var buffer bytes.Buffer
	command.Stdout, command.Stderr = &buffer, &buffer
	if err := command.Start(); err != nil { t.Fatal(err) }
	waitErr := make(chan error, 1)
	go func() { waitErr <- command.Wait() }()
	cleanupChild := func() { _ = os.WriteFile(release, []byte("release"), 0600); select { case <-waitErr: case <-time.After(2*time.Second): _ = command.Process.Kill(); <-waitErr } }

	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(ready); err == nil { break } else if !errors.Is(err, os.ErrNotExist) { cleanupChild(); t.Fatalf("inspect child readiness marker: %v", err) }
		if time.Now().After(deadline) { cleanupChild(); t.Fatalf("child did not publish reader lease: %s", buffer.String()) }
		time.Sleep(10 * time.Millisecond)
	}
	err = RunFileResourceRecoveryTaskConsumerWALRetentionV1(context.Background(), dir, "live-reader-stream", store, &ResourceRecoveryTaskConsumerWALRecoveryV1{})
	if !errors.Is(err, ErrResourceRecoveryTaskConsumerWALActiveReadersV1) { cleanupChild(); t.Fatalf("retention did not reject live cross-process reader: %v", err) }
	if _, statErr := os.Stat(filepath.Join(dir, resourceRecoveryTaskConsumerWALRetentionFenceNameV1)); !errors.Is(statErr, os.ErrNotExist) {
		cleanupChild(); t.Fatalf("retention fence leaked after rejection: %v", statErr)
	}
	if err := os.WriteFile(release, []byte("release"), 0600); err != nil { cleanupChild(); t.Fatal(err) }
	if err := <-waitErr; err != nil { t.Fatalf("child reader process failed: %v; output=%s", err, buffer.String()) }
}


func TestWALReaderLeaseV1MultipleProcessesBlockRetention(t *testing.T) {
	if os.Getenv("GO_WAL_READER_MULTI_HELPER") == "1" {
		dir := os.Getenv("GO_WAL_READER_MULTI_DIR")
		ready := os.Getenv("GO_WAL_READER_MULTI_READY")
		release := os.Getenv("GO_WAL_READER_MULTI_RELEASE")
		if dir == "" || ready == "" || release == "" { os.Exit(31) }
		lease, err := acquireFileResourceRecoveryTaskConsumerWALReaderLeaseWithSyncV1(dir, func(string) error { return nil })
		if err != nil { os.Exit(32) }
		// The subprocess test targets cross-process lease visibility and retention
		// exclusion, not directory-fsync latency. Keep Release filesystem operations
		// real while removing its unrelated durability barrier.
		lease.syncDirectory = func(string) error { return nil }
		if err := os.WriteFile(ready, []byte("ready"), 0600); err != nil { _ = lease.Release(); os.Exit(33) }
		deadline := time.Now().Add(30 * time.Second)
		for {
			if _, err := os.Stat(release); err == nil { break } else if !errors.Is(err, os.ErrNotExist) { _ = lease.Release(); os.Exit(34) }
			if time.Now().After(deadline) { _ = lease.Release(); os.Exit(35) }
			time.Sleep(10 * time.Millisecond)
		}
		if err := lease.Release(); err != nil { os.Exit(36) }
		os.Exit(0)
	}

	// Keep two distinct processes in the exclusion check, but let the
	// parent test process own one lease. Starting two copies of the full Go
	// test executable adds substantial Windows startup cost to this already
	// package-wide 10s test budget without increasing cross-process coverage.
	const workers = 1
	dir := t.TempDir()
	store, err := OpenFileResourceRecoveryTaskConsumerWALManifestStoreV1(filepath.Join(dir, "manifest.json"))
	if err != nil { t.Fatal(err) }
	parentLease, err := acquireWALReaderLeaseWithoutSetupDirectorySyncForTestV1(dir)
	if err != nil { t.Fatalf("acquire parent reader lease: %v", err) }
	parentLease.syncDirectory = func(string) error { return nil }
	t.Cleanup(func() {
		if err := parentLease.Release(); err != nil { t.Errorf("release parent reader lease: %v", err) }
	})
	release := filepath.Join(dir, "release-all")
	commands := make([]*exec.Cmd, 0, workers)
	waitErrors := make([]chan error, 0, workers)
	readyPaths := make([]string, 0, workers)
	cleanup := func() {
		_ = os.WriteFile(release, []byte("release"), 0600)
		_ = parentLease.Release()
		for _, cmd := range commands {
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
		}
	}
	for i := 0; i < workers; i++ {
		ready := filepath.Join(dir, fmt.Sprintf("reader-%d.ready", i))
		command := exec.Command(os.Args[0], "-test.run=^TestWALReaderLeaseV1MultipleProcessesBlockRetention$")
		command.Env = append(os.Environ(), "GO_WAL_READER_MULTI_HELPER=1", "GO_WAL_READER_MULTI_DIR="+dir,
			"GO_WAL_READER_MULTI_READY="+ready, "GO_WAL_READER_MULTI_RELEASE="+release)
		if err := command.Start(); err != nil { cleanup(); t.Fatalf("start reader process %d: %v", i, err) }
		waitErr := make(chan error, 1)
		go func(cmd *exec.Cmd, ch chan error) { ch <- cmd.Wait() }(command, waitErr)
		commands = append(commands, command)
		waitErrors = append(waitErrors, waitErr)
		readyPaths = append(readyPaths, ready)
	}
	deadline := time.Now().Add(6 * time.Second)
	for _, ready := range readyPaths {
		for {
			if _, err := os.Stat(ready); err == nil { break } else if !errors.Is(err, os.ErrNotExist) { cleanup(); t.Fatalf("inspect reader readiness: %v", err) }
			if time.Now().After(deadline) { cleanup(); t.Fatalf("not all %d reader processes became ready", workers) }
			time.Sleep(10 * time.Millisecond)
		}
	}
	gate, err := AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(dir)
	if err != nil { cleanup(); t.Fatal(err) }
	count, countErr := gate.ReaderCount()
	releaseErr := gate.Release()
	if countErr != nil { cleanup(); t.Fatal(countErr) }
	if releaseErr != nil { cleanup(); t.Fatal(releaseErr) }
	if count != workers+1 { cleanup(); t.Fatalf("reader gate counted %d leases, want %d (one parent plus %d child)", count, workers+1, workers) }

	err = RunFileResourceRecoveryTaskConsumerWALRetentionV1(context.Background(), dir, "multi-reader-stream", store, &ResourceRecoveryTaskConsumerWALRecoveryV1{})
	if !errors.Is(err, ErrResourceRecoveryTaskConsumerWALActiveReadersV1) {
		cleanup()
		t.Fatalf("retention did not reject %d live cross-process readers: %v", workers, err)
	}
	if err := os.WriteFile(release, []byte("release"), 0600); err != nil {
		cleanup()
		t.Fatalf("release reader processes: %v", err)
	}
	if err := parentLease.Release(); err != nil {
		cleanup()
		t.Fatalf("release parent reader lease: %v", err)
	}
	exitDeadline := time.NewTimer(2 * time.Second)
	defer exitDeadline.Stop()
	for i, ch := range waitErrors {
		select {
		case err := <-ch:
			if err != nil { t.Errorf("reader process %d exited with error: %v", i, err) }
		case <-exitDeadline.C:
			for j := i; j < len(commands); j++ {
				if commands[j].Process != nil { _ = commands[j].Process.Kill() }
			}
			for j := i; j < len(waitErrors); j++ { <-waitErrors[j] }
			t.Fatalf("reader processes did not all exit within the shared 2s release deadline")
		}
	}
}


func TestWALReaderLeaseV1ReleaseRetriesFailedRemoval(t *testing.T) {
	dir := t.TempDir()
	lease, err := AcquireFileResourceRecoveryTaskConsumerWALReaderLeaseV1(dir)
	if err != nil { t.Fatal(err) }
	originalRemove := lease.removeFile
	injected := errors.New("injected lease unlink failure")
	lease.removeFile = func(string) error { return injected }
	if err := lease.Release(); !errors.Is(err, injected) {
		t.Fatalf("first release error = %v, want injected unlink failure", err)
	}
	if hostsUnlinkOpenFiles() && lease.file == nil {
		t.Fatal("failed unlink discarded the lease handle")
	}
	if lease.removed {
		t.Fatal("failed unlink marked the lease removed")
	}
	if _, err := os.Stat(lease.path); err != nil {
		t.Fatalf("lease disappeared after injected unlink failure: %v", err)
	}
	lease.removeFile = originalRemove
	if err := lease.Release(); err != nil {
		t.Fatalf("retry release: %v", err)
	}
	if lease.file != nil || !lease.removed || !lease.directorySynced {
		t.Fatalf("lease did not reach released state: %+v", lease)
	}
	if _, err := os.Stat(lease.path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("lease file remains after successful retry: %v", err)
	}
}

func TestWALReaderGateV1SymlinkLeaseEntryStillBlocksLifecycle(t *testing.T) {
	dir := t.TempDir()
	readerDir := filepath.Join(dir, resourceRecoveryTaskConsumerWALReaderDirectoryV1)
	if err := os.MkdirAll(readerDir, 0700); err != nil { t.Fatal(err) }
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("not a lease"), 0600); err != nil { t.Fatal(err) }
	leasePath := filepath.Join(readerDir, "reader-symlink.lease")
	if err := os.Symlink(target, leasePath); err != nil { t.Skipf("symlink unavailable: %v", err) }
	gate, err := AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(dir)
	if err != nil { t.Fatal(err) }
	count, countErr := gate.ReaderCount()
	releaseErr := gate.Release()
	if countErr != nil { t.Fatal(countErr) }
	if releaseErr != nil { t.Fatal(releaseErr) }
	if count != 1 { t.Fatalf("symlink lease entry count = %d, want 1", count) }
	if _, err := os.Lstat(leasePath); err != nil { t.Fatalf("symlink entry was modified: %v", err) }
}

func TestWALReaderLeaseV1ReleaseRetriesDirectorySync(t *testing.T) {
	dir := t.TempDir()
	lease, err := AcquireFileResourceRecoveryTaskConsumerWALReaderLeaseV1(dir)
	if err != nil {
		t.Fatal(err)
	}
	originalSync := lease.syncDirectory
	injected := errors.New("injected reader lease directory sync failure")
	calls := 0
	lease.syncDirectory = func(path string) error {
		calls++
		if calls == 1 {
			return injected
		}
		return originalSync(path)
	}

	if err := lease.Release(); !errors.Is(err, injected) {
		t.Fatalf("first release error = %v, want injected directory sync failure", err)
	}
	if !lease.removed || lease.directorySynced {
		t.Fatalf("failed directory sync lost retry state: %+v", lease)
	}
	if hostsUnlinkOpenFiles() && lease.file == nil {
		t.Fatalf("failed directory sync discarded the lease handle: %+v", lease)
	}
	if _, err := os.Lstat(lease.path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("lease path after unlink = %v, want not-exist", err)
	}

	if err := lease.Release(); err != nil {
		t.Fatalf("retry release: %v", err)
	}
	if lease.file != nil || !lease.removed || !lease.directorySynced {
		t.Fatalf("lease did not reach released state: %+v", lease)
	}
	if calls != 2 {
		t.Fatalf("directory sync calls = %d, want 2", calls)
	}
	if _, err := os.Lstat(lease.path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("lease path after retry = %v, want not-exist", err)
	}
}


// TestWALReaderLeaseV1ConcurrentReleaseIsIdempotent verifies that callers
// sharing one lease handle cannot race the unlink, directory sync, or close
// transitions. Exactly one caller performs the filesystem transition; all
// other callers observe the terminal released state.
func TestWALReaderLeaseV1ConcurrentReleaseIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	lease, err := AcquireFileResourceRecoveryTaskConsumerWALReaderLeaseV1(dir)
	if err != nil {
		t.Fatal(err)
	}

	const workers = 32
	start := make(chan struct{})
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs <- lease.Release()
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("concurrent lease release: %v", err)
		}
	}
	if lease.file != nil || !lease.removed || !lease.directorySynced {
		t.Fatalf("lease did not reach terminal released state: %+v", lease)
	}
	if _, err := os.Lstat(lease.path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("lease path after concurrent release = %v, want not-exist", err)
	}
}


// TestWALReaderLeaseV1ConcurrentReleaseRecoversSyncFailure verifies that a
// failed durability step remains retryable when several goroutines release
// the same handle concurrently. The lease mutex must prevent a second caller
// from closing the descriptor before the first caller records the sync error.
func TestWALReaderLeaseV1ConcurrentReleaseRecoversSyncFailure(t *testing.T) {
	dir := t.TempDir()
	lease, err := AcquireFileResourceRecoveryTaskConsumerWALReaderLeaseV1(dir)
	if err != nil {
		t.Fatal(err)
	}
	originalSync := lease.syncDirectory
	injected := errors.New("injected first directory sync failure")
	var calls atomic.Int32
	lease.syncDirectory = func(path string) error {
		if calls.Add(1) == 1 {
			return injected
		}
		return originalSync(path)
	}

	const workers = 16
	start := make(chan struct{})
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs <- lease.Release()
		}()
	}
	close(start)
	wg.Wait()
	close(errs)

	injectedCount := 0
	for err := range errs {
		if errors.Is(err, injected) {
			injectedCount++
		} else if err != nil {
			t.Errorf("concurrent retry returned unexpected error: %v", err)
		}
	}
	if injectedCount != 1 {
		t.Fatalf("injected sync failure observed %d times, want exactly once", injectedCount)
	}
	if calls.Load() < 2 {
		t.Fatalf("directory sync calls = %d, want failed attempt plus retry", calls.Load())
	}
	if lease.file != nil || !lease.removed || !lease.directorySynced {
		t.Fatalf("lease did not reach terminal state after concurrent retry: %+v", lease)
	}
	if _, err := os.Lstat(lease.path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("lease path after concurrent retry = %v, want not-exist", err)
	}
}


// acquireWALReaderLeaseWithoutSetupDirectorySyncForTestV1 keeps the
// replacement/quarantine test focused on inode ownership. The Release path
// remains real; dedicated durability tests exercise production directory sync.
func acquireWALReaderLeaseWithoutSetupDirectorySyncForTestV1(dir string) (*FileResourceRecoveryTaskConsumerWALReaderLeaseV1, error) {
	return acquireFileResourceRecoveryTaskConsumerWALReaderLeaseWithSyncV1(dir, func(string) error { return nil })
}

func TestWALReaderLeaseV1ReleaseQuarantinePreservesReplacement(t *testing.T) {
 dir:=t.TempDir()
 lease,err:=acquireWALReaderLeaseWithoutSetupDirectorySyncForTestV1(dir)
 if err!=nil{t.Fatal(err)}
 replacementPath:=filepath.Join(dir,"replacement.lease")
 replacement:=[]byte("replacement lease must not be unlinked")
 if err:=os.WriteFile(replacementPath,replacement,0600);err!=nil{t.Fatal(err)}
 lease.renameFile=func(oldPath,newPath string)error{
  if err:=os.Remove(oldPath);err!=nil{return err}
  if err:=os.Rename(replacementPath,oldPath);err!=nil{return err}
  return os.Rename(oldPath,newPath)
 }
 if err:=lease.Release();err==nil {
  t.Fatal("release unexpectedly succeeded after lease pathname replacement")
 }
 matches,err:=filepath.Glob(filepath.Join(dir,".wal-reader-lease-reap-*","reader-*.lease"))
 if err!=nil||len(matches)!=1{t.Fatalf("replacement quarantine missing: %v err=%v",matches,err)}
 got,err:=os.ReadFile(matches[0])
 if err!=nil||!bytes.Equal(got,replacement){t.Fatalf("replacement bytes changed: %q err=%v",got,err)}
}
