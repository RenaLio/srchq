// Package pool provides a bounded-concurrency runner for fan-out work.
package pool

import "sync"

type Pool struct {
	workers int
}

func New(workers int) *Pool {
	if workers < 1 {
		workers = 1
	}
	return &Pool{workers: workers}
}

// Run calls fn(i) for i in [0, n) with at most p.workers invocations running
// concurrently. Run returns after all invocations complete.
func (p *Pool) Run(n int, fn func(i int)) {
	if n <= 0 {
		return
	}
	sem := make(chan struct{}, p.workers)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			fn(i)
		}(i)
	}
	wg.Wait()
}
