package ui

import "sync"

// Some work must outlive the screen that started it: a command that
// removes something for good, once started, is let finish and its
// outcome written to the removal log, even when the terminal goes away
// or the program is told to end. Such work holds the program open
// (Hold); when the interface ends, StopAndWait stops what would come
// after it and waits for it.

// held is the work that holds the program open.
var held struct {
	mu    sync.Mutex
	wg    sync.WaitGroup
	next  int
	stops map[int]func()
}

// Hold marks work the program waits for before it exits. stop, when
// the interface ends, stops what would come after the work in hand; it
// may be nil. The returned release ends the hold; calling it more than
// once is harmless.
func Hold(stop func()) func() {
	held.mu.Lock()
	defer held.mu.Unlock()

	if held.stops == nil {
		held.stops = make(map[int]func())
	}

	id := held.next
	held.next++
	held.stops[id] = stop
	held.wg.Add(1)

	return sync.OnceFunc(func() {
		held.mu.Lock()
		delete(held.stops, id)
		held.mu.Unlock()

		held.wg.Done()
	})
}

// StopAndWait stops what held work would do after the work in hand,
// and waits until all of it is released. The interface calls it when it
// ends, however it ends.
func StopAndWait() {
	held.mu.Lock()

	for _, stop := range held.stops {
		if stop != nil {
			stop()
		}
	}

	held.mu.Unlock()

	held.wg.Wait()
}
