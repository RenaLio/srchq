package pool

import (
	"sync"
	"testing"
	"time"
)

func TestRunCallsEveryIndex(t *testing.T) {
	var mu sync.Mutex
	seen := map[int]bool{}
	New(4).Run(10, func(i int) {
		mu.Lock()
		defer mu.Unlock()
		seen[i] = true
	})
	if len(seen) != 10 {
		t.Fatalf("called %d distinct indices, want 10", len(seen))
	}
	for i := 0; i < 10; i++ {
		if !seen[i] {
			t.Errorf("index %d not called", i)
		}
	}
}

func TestRunBoundsConcurrency(t *testing.T) {
	var cur, max int32
	var mu sync.Mutex
	New(2).Run(4, func(i int) {
		mu.Lock()
		cur++
		if cur > max {
			max = cur
		}
		mu.Unlock()
		time.Sleep(30 * time.Millisecond)
		mu.Lock()
		cur--
		mu.Unlock()
	})
	if max > 2 {
		t.Errorf("max concurrent = %d, want <= 2", max)
	}
}

func TestRunWorkersOneIsSequential(t *testing.T) {
	start := time.Now()
	New(1).Run(3, func(i int) {
		time.Sleep(20 * time.Millisecond)
	})
	elapsed := time.Since(start)
	if elapsed < 60*time.Millisecond {
		t.Fatalf("elapsed = %v, want sequential (~60ms)", elapsed)
	}
}

func TestRunZeroAndNegative(t *testing.T) {
	New(4).Run(0, func(i int) { t.Error("should not be called") })
	New(0).Run(3, func(i int) {}) // must not deadlock
}
