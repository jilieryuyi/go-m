//go:build linux

package runtime

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	walRecoveryProcessRoleEnvV1 = "GO_M_WAL_RECOVERY_PROCESS_ROLE_V1"
	walRecoveryProcessPathEnvV1 = "GO_M_WAL_RECOVERY_PROCESS_PATH_V1"
)

func TestWALRecoveryProcessHelperV1(t *testing.T) {
	if os.Getenv(walRecoveryProcessRoleEnvV1) != "recover" {
		return
	}
	path := os.Getenv(walRecoveryProcessPathEnvV1)
	if path == "" {
		os.Exit(81)
	}
	reader := func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, errResourceRecoveryTaskConsumerWALProcessNotFoundV1
	}
	report, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, reader)
	if err != nil {
		t.Errorf("inspect lock: %v", err)
		os.Exit(82)
	}
	quarantine, err := recoverFileResourceRecoveryTaskConsumerWALLockWithReaderV1(path, report, reader)
	if err != nil {
		t.Errorf("recover lock: %v", err)
		os.Exit(83)
	}
	if quarantine == "" {
		t.Errorf("recovery returned empty quarantine path")
		os.Exit(84)
	}
	if err := os.WriteFile(path+".recovery-result."+strconv.Itoa(os.Getpid()), []byte(quarantine), 0600); err != nil {
		t.Errorf("publish recovery result: %v", err)
		os.Exit(85)
	}
	os.Exit(0)
}

func TestWALRecoveryAcrossIndependentProcessesConvergesOnOneQuarantineV1(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.wal.lock")
	writeTestResourceRecoveryTaskConsumerWALLockV1(t, path, 4242, 100)

	const workers = 6
	commands := make([]*exec.Cmd, 0, workers)
	outputs := make([]*bytes.Buffer, 0, workers)
	for i := 0; i < workers; i++ {
		cmd := exec.Command(os.Args[0], "-test.run=^TestWALRecoveryProcessHelperV1$")
		cmd.Env = append(os.Environ(),
			walRecoveryProcessRoleEnvV1+"=recover",
			walRecoveryProcessPathEnvV1+"="+path,
		)
		output := &bytes.Buffer{}
		cmd.Stdout = output
		cmd.Stderr = output
		if err := cmd.Start(); err != nil {
			t.Fatalf("start recovery process %d: %v", i, err)
		}
		commands = append(commands, cmd)
		outputs = append(outputs, output)
	}
	for i, cmd := range commands {
		err := cmd.Wait()
		if err != nil {
			t.Errorf("recovery process %d failed: %v: %s", i, err, outputs[i].String())
		}
	}

	deadline := time.Now().Add(5 * time.Second)
	var results []string
	for time.Now().Before(deadline) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		results = results[:0]
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), filepath.Base(path)+".recovery-result.") {
				raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
				if err != nil {
					t.Fatal(err)
				}
				results = append(results, string(raw))
			}
		}
		if len(results) == workers {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if len(results) != workers {
		t.Fatalf("received %d recovery results, want %d", len(results), workers)
	}
	canonical := results[0]
	if canonical == "" {
		t.Fatal("empty canonical quarantine path")
	}
	for _, got := range results[1:] {
		if got != canonical {
			t.Errorf("processes returned different quarantine paths: %q and %q", canonical, got)
		}
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("original lock remains: %v", err)
	}
	if _, err := os.Lstat(canonical); err != nil {
		t.Fatalf("canonical quarantine missing: %v", err)
	}

	owner, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(canonical, func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, errResourceRecoveryTaskConsumerWALProcessNotFoundV1
	})
	if err != nil {
		t.Fatalf("inspect quarantined owner: %v", err)
	}
	journalPath := resourceRecoveryTaskConsumerWALLockRecoveryJournalPathV1(path, owner.MetadataSHA256)
	journal, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath)
	if err != nil {
		t.Fatal(err)
	}
	if !found || journal.Phase != "complete" || journal.QuarantineName != filepath.Base(canonical) {
		t.Fatalf("recovery journal did not converge: %+v found=%v", journal, found)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	quarantines := 0
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), filepath.Base(path)+".quarantine.") {
			quarantines++
		}
	}
	if quarantines != 1 {
		t.Fatalf("quarantine link count=%d want=1", quarantines)
	}
}

func TestWALRecoveryCleanupWaitsForLifecycleGateBeforeRemovingStaleTempsV1(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.wal.lock")
	writeTestResourceRecoveryTaskConsumerWALLockV1(t, path, 4242, 100)

	tempPath := filepath.Join(dir, resourceRecoveryTaskConsumerWALJournalTempPrefixV1+"active-writer"+resourceRecoveryTaskConsumerWALJournalTempSuffixV1)
	if err := os.WriteFile(tempPath, []byte("active writer temp"), 0600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(tempPath, old, old); err != nil {
		t.Fatal(err)
	}

	release, err := acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(dir)
	if err != nil {
		t.Fatalf("acquire parent lifecycle gate: %v", err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestWALRecoveryProcessHelperV1$")
	cmd.Env = append(os.Environ(),
		walRecoveryProcessRoleEnvV1+"=recover",
		walRecoveryProcessPathEnvV1+"="+path,
	)
	output := &bytes.Buffer{}
	cmd.Stdout = output
	cmd.Stderr = output
	if err := cmd.Start(); err != nil {
		_ = release()
		t.Fatalf("start recovery process: %v", err)
	}

	// The recovery process cannot reach stale-temp cleanup until this process
	// releases the same cross-process lifecycle gate.
	time.Sleep(150 * time.Millisecond)
	if _, err := os.Lstat(tempPath); err != nil {
		_ = release()
		_ = cmd.Wait()
		t.Fatalf("stale temp disappeared while recovery was excluded by lifecycle gate: %v", err)
	}
	if err := release(); err != nil {
		t.Fatalf("release parent lifecycle gate: %v", err)
	}
	waitErr := cmd.Wait()
	if waitErr != nil {
		t.Fatalf("recovery process failed after gate release: %v: %s", waitErr, output.String())
	}
	if _, err := os.Lstat(tempPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale temp was not cleaned after recovery acquired gate: %v", err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("original lock remains after recovery: %v", err)
	}
}
