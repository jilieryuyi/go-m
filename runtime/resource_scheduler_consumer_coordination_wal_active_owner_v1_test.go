package runtime

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWALActiveCreationOwnerV1PersistsAndVerifiesToken(t *testing.T) {
	dir := t.TempDir()
	token := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	if err := persistWALActiveCreationOwnerV1(dir, "active-next.wal", token); err != nil {
		t.Fatal(err)
	}
	if err := verifyWALActiveCreationOwnerV1(dir, "active-next.wal", token); err != nil {
		t.Fatalf("valid ownership proof rejected: %v", err)
	}
	if err := verifyWALActiveCreationOwnerV1(dir, "active-next.wal", token[:62]+"aa"); err == nil {
		t.Fatal("mismatched ownership token was accepted")
	}
	if err := persistWALActiveCreationOwnerV1(dir, "active-next.wal", token); err == nil {
		t.Fatal("ownership sidecar was overwritten")
	}
}

func TestWALActiveCreationOwnerV1RejectsSymlinkSidecar(t *testing.T) {
	dir := t.TempDir()
	token := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte(token+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	sidecar, err := walActiveCreationOwnerPathV1(dir, "active-next.wal")
	if err != nil { t.Fatal(err) }
	if err := os.Symlink(target, sidecar); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := verifyWALActiveCreationOwnerV1(dir, "active-next.wal", token); err == nil {
		t.Fatal("symlink ownership sidecar was accepted")
	}
}

func TestWALRotationIntentV1RejectsMalformedActiveCreationToken(t *testing.T) {
	intent := testWALRotationIntentV1(t)
	intent.ActiveCreationToken = "not-a-256-bit-token"
	if err := ValidateResourceRecoveryTaskConsumerWALRotationIntentV1(intent); err == nil {
		t.Fatal("malformed active creation token was accepted")
	}
}


type injectedWALActiveOwnerFileV1 struct {
	*os.File
	fail string
}
func (f *injectedWALActiveOwnerFileV1) Write(data []byte) (int, error) {
	if f.fail == "write" { return 0, errors.New("injected sidecar write failure") }
	return f.File.Write(data)
}
func (f *injectedWALActiveOwnerFileV1) Sync() error {
	if f.fail == "sync" { return errors.New("injected sidecar sync failure") }
	return f.File.Sync()
}

func TestWALActiveCreationOwnerV1CleansFailedExclusiveInstall(t *testing.T) {
	for _, fail := range []string{"write", "sync"} {
		t.Run(fail, func(t *testing.T) {
			dir := t.TempDir()
			token := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
			path, err := walActiveCreationOwnerPathV1(dir, "active-failed.wal")
			if err != nil { t.Fatal(err) }
			openFile := func(path string) (walActiveCreationOwnerFileV1, error) {
				file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
				if err != nil { return nil, err }
				return &injectedWALActiveOwnerFileV1{File:file, fail:fail}, nil
			}
			syncCalls := 0
			err = persistWALActiveCreationOwnerWithOpsV1(
				dir, "active-failed.wal", token, openFile, os.Lstat, os.Remove,
				func(directory string) error {
					syncCalls++
					return syncResourceRecoveryTaskConsumerWALDirectoryV1(directory)
				},
			)
			if err == nil || !strings.Contains(err.Error(), "sidecar "+fail+" failure") {
				t.Fatalf("expected injected %s failure, got %v", fail, err)
			}
			if _, statErr := os.Lstat(path); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("incomplete sidecar remains after %s failure: %v", fail, statErr)
			}
			if syncCalls != 1 {
				t.Fatalf("directory sync called %d times, want one cleanup barrier", syncCalls)
			}
		})
	}
}

func TestWALActiveCreationOwnerV1FailedInstallPreservesReplacementPath(t *testing.T) {
	dir := t.TempDir()
	token := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	path, err := walActiveCreationOwnerPathV1(dir, "active-replaced.wal")
	if err != nil { t.Fatal(err) }
	replacement := []byte("replacement sidecar")
	lstatCalls := 0
	openFile := func(path string) (walActiveCreationOwnerFileV1, error) {
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil { return nil, err }
		return &injectedWALActiveOwnerFileV1{File:file, fail:"write"}, nil
	}
	lstatFile := func(path string) (os.FileInfo, error) {
		lstatCalls++
		if lstatCalls == 2 {
			owned := path+".owned"
			if err := os.Rename(path, owned); err != nil { return nil, err }
			if err := os.WriteFile(path, replacement, 0600); err != nil { return nil, err }
		}
		return os.Lstat(path)
	}
	err = persistWALActiveCreationOwnerWithOpsV1(
		dir, "active-replaced.wal", token, openFile, lstatFile, os.Remove,
		syncResourceRecoveryTaskConsumerWALDirectoryV1,
	)
	if err == nil || !strings.Contains(err.Error(), "injected sidecar write failure") {
		t.Fatalf("expected write failure, got %v", err)
	}
	got, readErr := os.ReadFile(path)
	if readErr != nil { t.Fatalf("replacement sidecar was removed: %v", readErr) }
	if string(got) != string(replacement) {
		t.Fatalf("replacement sidecar contents changed: %q", got)
	}
	if !strings.Contains(err.Error(), "identity changed") {
		t.Fatalf("expected cleanup ownership refusal to be reported, got %v", err)
	}
}
