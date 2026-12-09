package app

import (
	"sync"

	domtimer "github.com/4sp1/vipo-go/internal/domain/timer"
)

// timerHub fans fact tuples out to stream subscribers. Sending is
// non-blocking: a slow client misses intermediate updates and re-syncs
// from its own clock (issue 34), so one stalled connection can never
// stall the loop.
type timerHub struct {
	mu   sync.Mutex
	next int
	subs map[int]chan domtimer.Facts
}

func newTimerHub() *timerHub {
	return &timerHub{subs: make(map[int]chan domtimer.Facts)}
}

func (h *timerHub) subscribe() (<-chan domtimer.Facts, func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	id := h.next
	h.next++
	ch := make(chan domtimer.Facts, 4)
	h.subs[id] = ch
	return ch, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.subs, id)
	}
}

func (h *timerHub) publish(f domtimer.Facts) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, ch := range h.subs {
		select {
		case ch <- f:
		default:
		}
	}
}

func (h *timerHub) close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.subs = make(map[int]chan domtimer.Facts)
}
