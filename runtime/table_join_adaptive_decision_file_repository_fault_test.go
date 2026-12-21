package runtime

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

type decisionAppendFaultFile struct {
	data []byte
	failWrite error
	shortWrite bool
	failSyncAt int
	syncCalls int
	failTruncate error
	closeErr error
	closed bool
}

func (f *decisionAppendFaultFile) Seek(_ int64, whence int) (int64, error) {
	if whence != io.SeekEnd { return 0, errors.New("unexpected seek mode") }
	return int64(len(f.data)), nil
}
func (f *decisionAppendFaultFile) Write(p []byte) (int, error) {
	if f.failWrite != nil { return 0, f.failWrite }
	if f.shortWrite {
		n := len(p)/2
		f.data = append(f.data, p[:n]...)
		return n, nil
	}
	f.data = append(f.data, p...)
	return len(p), nil
}
func (f *decisionAppendFaultFile) Sync() error {
	f.syncCalls++
	if f.failSyncAt == f.syncCalls { return errors.New("injected sync failure") }
	return nil
}
func (f *decisionAppendFaultFile) Truncate(size int64) error {
	if f.failTruncate != nil { return f.failTruncate }
	f.data = f.data[:size]
	return nil
}
func (f *decisionAppendFaultFile) Close() error {
	f.closed = true
	return f.closeErr
}

func TestAppendJoinAdaptiveDecisionBytesRollsBackWriteFailure(t *testing.T) {
	original := []byte("durable-record\n")
	file := &decisionAppendFaultFile{data: append([]byte(nil), original...), failWrite: errors.New("injected write failure")}
	if err := appendJoinAdaptiveDecisionBytes(file, []byte("new-record\n")); err == nil {
		t.Fatal("expected injected write failure")
	}
	if !bytes.Equal(file.data, original) { t.Fatalf("rollback bytes=%q want=%q", file.data, original) }
	if file.syncCalls != 1 || !file.closed { t.Fatalf("sync calls=%d closed=%v", file.syncCalls, file.closed) }
}

func TestAppendJoinAdaptiveDecisionBytesRollsBackShortWrite(t *testing.T) {
	original := []byte("durable-record\n")
	file := &decisionAppendFaultFile{data: append([]byte(nil), original...), shortWrite: true}
	if err := appendJoinAdaptiveDecisionBytes(file, []byte("new-record\n")); err == nil {
		t.Fatal("expected short write to fail")
	}
	if !bytes.Equal(file.data, original) { t.Fatalf("short-write rollback bytes=%q want=%q", file.data, original) }
	if file.syncCalls != 1 || !file.closed { t.Fatalf("sync calls=%d closed=%v", file.syncCalls, file.closed) }
}

func TestAppendJoinAdaptiveDecisionBytesRollsBackSyncFailure(t *testing.T) {
	original := []byte("durable-record\n")
	file := &decisionAppendFaultFile{data: append([]byte(nil), original...), failSyncAt: 1}
	if err := appendJoinAdaptiveDecisionBytes(file, []byte("new-record\n")); err == nil {
		t.Fatal("expected injected sync failure")
	}
	if !bytes.Equal(file.data, original) { t.Fatalf("sync-failure rollback bytes=%q want=%q", file.data, original) }
	if file.syncCalls != 2 || !file.closed { t.Fatalf("sync calls=%d closed=%v", file.syncCalls, file.closed) }
}

func TestAppendJoinAdaptiveDecisionBytesReportsRollbackFailure(t *testing.T) {
	file := &decisionAppendFaultFile{
		data: []byte("durable-record\n"),
		failWrite: errors.New("injected write failure"),
		failTruncate: errors.New("injected truncate failure"),
	}
	err := appendJoinAdaptiveDecisionBytes(file, []byte("new-record\n"))
	if err == nil || !bytes.Contains([]byte(err.Error()), []byte("rollback failed")) {
		t.Fatalf("error=%v, want rollback failure", err)
	}
	if !file.closed { t.Fatal("file was not closed after rollback failure") }
}

func TestAppendJoinAdaptiveDecisionBytesReportsCloseFailureAfterDurableWrite(t *testing.T) {
	original := []byte("durable-record\n")
	file := &decisionAppendFaultFile{
		data: append([]byte(nil), original...),
		closeErr: errors.New("injected close failure"),
	}
	err := appendJoinAdaptiveDecisionBytes(file, []byte("committed-record\n"))
	if err == nil {
		t.Fatal("expected close failure to be reported")
	}
	if !bytes.Equal(file.data, []byte("durable-record\ncommitted-record\n")) {
		t.Fatalf("bytes after synced close failure=%q, want committed append", file.data)
	}
	if file.syncCalls != 1 || !file.closed {
		t.Fatalf("sync calls=%d closed=%v, want one sync and closed file", file.syncCalls, file.closed)
	}
}

type repositoryAppendFaultOSFile struct {
	*os.File
	failMode string
	syncCalls int
}

func (file *repositoryAppendFaultOSFile) Write(contents []byte) (int, error) {
	if file.failMode == "partial-write" {
		n := len(contents) / 2
		written, err := file.File.Write(contents[:n])
		if err != nil {
			return written, err
		}
		return written, errors.New("injected repository partial write")
	}
	return file.File.Write(contents)
}

func (file *repositoryAppendFaultOSFile) Sync() error {
	file.syncCalls++
	if file.failMode == "sync" && file.syncCalls == 1 {
		return errors.New("injected repository sync failure")
	}
	return file.File.Sync()
}

func TestFileJoinAdaptiveDecisionRepositoryAppendBatchRollsBackRepositoryFailures(t *testing.T) {
	for _, mode := range []string{"partial-write", "sync"} {
		t.Run(mode, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "repository-batch-fault.jsonl")
			repository, err := NewFileJoinAdaptiveDecisionRepository(path)
			if err != nil {
				t.Fatal(err)
			}
			records := makeAppendCloneFixture(t, "repository-batch-fault-"+mode, 3)
			if err := repository.Append(records[0]); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			repository.appendJournalBytes = func(file joinAdaptiveDecisionAppendFile, encoded []byte) (os.FileInfo, error) {
				realFile, ok := file.(*os.File)
				if !ok {
					t.Fatalf("append file type=%T, want *os.File", file)
				}
				faultFile := &repositoryAppendFaultOSFile{File: realFile, failMode: mode}
				return appendJoinAdaptiveDecisionBytesWithInfo(faultFile, encoded)
			}
			if err := repository.AppendBatch(records[1:]); err == nil {
				t.Fatal("expected injected repository batch failure")
			}
			after, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(after, before) {
				t.Fatalf("journal changed after %s failure: before=%d bytes after=%d bytes", mode, len(before), len(after))
			}
			history, err := repository.Snapshot(records[0].WorkloadID)
			if err != nil {
				t.Fatal(err)
			}
			if len(history) != 1 || history[0] != records[0] {
				t.Fatalf("in-memory history after rollback=%+v, want only original record", history)
			}

			repository.appendJournalBytes = nil
			if err := repository.AppendBatch(records[1:]); err != nil {
				t.Fatalf("retry batch after rollback: %v", err)
			}
			history, err = repository.Snapshot(records[0].WorkloadID)
			if err != nil {
				t.Fatal(err)
			}
			if len(history) != len(records) {
				t.Fatalf("history after successful retry=%d, want %d", len(history), len(records))
			}
		})
	}
}

