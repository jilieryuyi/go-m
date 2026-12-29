package runtime

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestConcurrentStaleJoinAccuracyLockRecoveryHasSingleWinner(t *testing.T) {
	for iteration := 0; iteration < 20; iteration++ {
		path := filepath.Join(t.TempDir(), fmt.Sprintf("accuracy-%d.json", iteration))
		store := &FileJoinOrderAccuracyStore{Path: path}
		if _, err := store.AcquireLifecycleLock(); err != nil {
			t.Fatal(err)
		}
		owner, err := os.ReadFile(path + ".lock/owner")
		if err != nil {
			t.Fatal(err)
		}

		const contenders = 12
		var wg sync.WaitGroup
		var mu sync.Mutex
		successes := 0
		for i := 0; i < contenders; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				err := RecoverStaleJoinOrderAccuracyLock(path, string(owner), true)
				if err == nil {
					mu.Lock()
					successes++
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
		if successes != 1 {
			t.Fatalf("iteration %d: successful recoveries=%d, want exactly one", iteration, successes)
		}
		if _, err := os.Stat(path + ".lock"); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("iteration %d: canonical lock remains or is inaccessible: %v", iteration, err)
		}
		entries, err := os.ReadDir(filepath.Dir(path))
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), filepath.Base(path)+".lock.recovery-") {
				t.Fatalf("iteration %d: unexpected quarantine artifact %q", iteration, entry.Name())
			}
		}
		release, err := store.AcquireLifecycleLock()
		if err != nil {
			t.Fatalf("iteration %d: new owner cannot acquire recovered lock: %v", iteration, err)
		}
		if err := release(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestConcurrentUninitializedJoinAccuracyLockRecoveryHasSingleWinner(t *testing.T) {
	for iteration := 0; iteration < 20; iteration++ {
		path := filepath.Join(t.TempDir(), fmt.Sprintf("accuracy-%d.json", iteration))
		if err := os.Mkdir(path+".lock", 0700); err != nil {
			t.Fatal(err)
		}
		const contenders = 12
		var wg sync.WaitGroup
		var mu sync.Mutex
		successes := 0
		for i := 0; i < contenders; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				err := RecoverUninitializedStaleJoinOrderAccuracyLock(path, true)
				if err == nil {
					mu.Lock()
					successes++
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
		if successes != 1 {
			t.Fatalf("iteration %d: successful recoveries=%d, want exactly one", iteration, successes)
		}
		if _, err := os.Stat(path + ".lock"); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("iteration %d: canonical lock remains or is inaccessible: %v", iteration, err)
		}
		release, err := (&FileJoinOrderAccuracyStore{Path: path}).AcquireLifecycleLock()
		if err != nil {
			t.Fatalf("iteration %d: new owner cannot acquire recovered lock: %v", iteration, err)
		}
		if err := release(); err != nil {
			t.Fatal(err)
		}
	}
}
