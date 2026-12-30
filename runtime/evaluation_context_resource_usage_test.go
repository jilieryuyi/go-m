package runtime

import (
	"sync"
	"sync/atomic"
	"testing"
)

func TestEvaluationContextResourceUsageReturnsAtomicSnapshot(t *testing.T) {
	const (
		workers = 8
		reservationsPerWorker = 1000
		bytesPerReservation = int64(24)
		total = workers * reservationsPerWorker
	)
	evaluation := NewEvaluationContextWithLimits(nil, total, total*bytesPerReservation)
	var started sync.WaitGroup
	var finished sync.WaitGroup
	var done atomic.Bool
	started.Add(workers)
	finished.Add(workers)
	for worker := 0; worker < workers; worker++ {
		go func() {
			defer finished.Done()
			started.Done()
			for i := 0; i < reservationsPerWorker; i++ {
				if err := evaluation.consumeResources(1, bytesPerReservation); err != nil {
					t.Errorf("consumeResources() error = %v", err)
					return
				}
			}
		}()
	}
	started.Wait()
	go func() {
		finished.Wait()
		done.Store(true)
	}()
	for !done.Load() {
		rows, bytes := evaluation.ResourceUsage()
		if want := rows * bytesPerReservation; bytes != want {
			t.Fatalf("inconsistent resource snapshot: rows=%d bytes=%d, want bytes=%d", rows, bytes, want)
		}
	}
	rows, bytes := evaluation.ResourceUsage()
	if rows != total || bytes != total*bytesPerReservation {
		t.Fatalf("final resource usage = (%d, %d), want (%d, %d)", rows, bytes, total, total*bytesPerReservation)
	}
}

func TestEvaluationContextResourceUsageNilReceiver(t *testing.T) {
	var evaluation *EvaluationContext
	rows, bytes := evaluation.ResourceUsage()
	if rows != 0 || bytes != 0 {
		t.Fatalf("nil resource usage = (%d, %d), want (0, 0)", rows, bytes)
	}
}
