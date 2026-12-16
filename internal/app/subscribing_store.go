package app

import (
	"context"

	adaptTimer "github.com/4sp1/vipo-go/internal/adapter/state/timer"
	domtimer "github.com/4sp1/vipo-go/internal/domain/timer"
)

// subscribingStore wraps the session store so every successful commit
// publishes the new facts to stream subscribers. The decorator keeps svc
// free of broadcast concerns: from svc's point of view this is just the
// Store.
type subscribingStore struct {
	base adaptTimer.Store
	hub  *timerHub
}

func (s *subscribingStore) Snapshot(ctx context.Context) (domtimer.Facts, error) {
	return s.base.Snapshot(ctx)
}

func (s *subscribingStore) Commit(ctx context.Context, prev, next domtimer.Facts, events []domtimer.Event) error {
	if err := s.base.Commit(ctx, prev, next, events); err != nil {
		return err
	}
	s.hub.publish(next)
	return nil
}
