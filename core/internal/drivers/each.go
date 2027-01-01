package drivers

import "sync"

// Each calls f for 0 to n-1, at most width at a time, and waits for all.
func Each(n, width int, f func(i int)) {
	var wg sync.WaitGroup
	slots := make(chan struct{}, max(width, 1))
	for i := range n {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() { <-slots; wg.Done() }()
			f(i)
		}()
	}
	wg.Wait()
}
