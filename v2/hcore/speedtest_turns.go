package hcore

import (
	"context"
	"slices"
	"sync"
)

// speedTestTurns lets a few tests at once do something, in the order they ask. Each says how many
// at once it accepts, itself among them, and the smallest of these counts: one that wants to be
// alone waits for the others to end, and none starts beside it.
type speedTestTurns struct {
	sync.Mutex
	held    []int // the limits of those that have a turn
	waiting []*speedTestWaiter
}

type speedTestWaiter struct {
	limit int
	ready chan struct{} // closed once it has its turn
}

// take waits for a turn beside at most limit-1 others, and tells whether it had to wait. It ends
// with give(limit), or with an error, and no turn, when ctx ends first.
func (t *speedTestTurns) take(ctx context.Context, limit int) (waited bool, err error) {
	waiter := &speedTestWaiter{limit: max(limit, 1), ready: make(chan struct{})}
	t.Lock()
	t.waiting = append(t.waiting, waiter)
	t.grantLocked()
	t.Unlock()
	select {
	case <-waiter.ready:
		return false, nil
	default:
	}
	select {
	case <-waiter.ready:
		return true, nil
	case <-ctx.Done():
	}
	t.Lock()
	defer t.Unlock()
	if at := slices.Index(t.waiting, waiter); at >= 0 {
		t.waiting = slices.Delete(t.waiting, at, at+1)
		// it may have held up the ones behind it
		t.grantLocked()
	} else {
		// its turn came as ctx ended
		t.giveLocked(waiter.limit)
	}
	return true, ctx.Err()
}

// give ends a turn taken with limit.
func (t *speedTestTurns) give(limit int) {
	t.Lock()
	defer t.Unlock()
	t.giveLocked(max(limit, 1))
}

func (t *speedTestTurns) giveLocked(limit int) {
	at := slices.Index(t.held, limit)
	t.held = slices.Delete(t.held, at, at+1)
	t.grantLocked()
}

// grantLocked gives the first ones waiting their turns, while they fit.
func (t *speedTestTurns) grantLocked() {
	for len(t.waiting) > 0 {
		next := t.waiting[0]
		if len(t.held) >= slices.Min(append([]int{next.limit}, t.held...)) {
			return
		}
		t.waiting = t.waiting[1:]
		t.held = append(t.held, next.limit)
		close(next.ready)
	}
}
