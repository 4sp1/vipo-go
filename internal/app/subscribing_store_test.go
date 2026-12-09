package app

import (
	"context"
	"testing"
	"time"

	adaptTimer "github.com/4sp1/vipo-go/internal/adapter/state/timer"
	domtimer "github.com/4sp1/vipo-go/internal/domain/timer"
)

var _ adaptTimer.Store = (*subscribingStore)(nil)

type countingStore struct {
	failNext bool
	calls    int
}

func (c *countingStore) Snapshot(context.Context) (domtimer.Facts, error) {
	return domtimer.Facts{Status: domtimer.StatusIdle}, nil
}

func (c *countingStore) Commit(_ context.Context, prev, next domtimer.Facts, _ []domtimer.Event) error {
	c.calls++
	if c.failNext {
		return &boomError{}
	}
	return nil
}

type boomError struct{}

func (e *boomError) Error() string { return "boom" }

func TestSubscribingStorePublishesOnlyOnSuccess(t *testing.T) {
	base := &countingStore{}
	hub := newTimerHub()
	defer hub.close()
	ch, cancel := hub.subscribe()
	defer cancel()

	st := &subscribingStore{base: base, hub: hub}
	ctx := context.Background()

	if err := st.Commit(ctx, domtimer.Facts{}, domtimer.Facts{Status: domtimer.StatusRunning}, nil); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	select {
	case got := <-ch:
		if got.Status != domtimer.StatusRunning {
			t.Fatalf("published status %d", got.Status)
		}
	case <-time.After(time.Second):
		t.Fatal("no publish after success")
	}

	base.failNext = true
	if err := st.Commit(ctx, domtimer.Facts{Status: domtimer.StatusRunning}, domtimer.Facts{Status: domtimer.StatusIdle}, nil); err == nil {
		t.Fatal("want error from failing base")
	}
	select {
	case got := <-ch:
		t.Fatalf("published on failed commit: %+v", got)
	default:
	}
}
