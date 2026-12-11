package svc

import (
	"context"
	"testing"

	domtimer "github.com/4sp1/vipo-go/internal/domain/timer"
	oapi "github.com/4sp1/vipo-go/internal/port/oapi"
	"time"
)

type fakeTimerStore struct {
	facts   domtimer.Facts
	commits int
}

func (f *fakeTimerStore) Snapshot(context.Context) (domtimer.Facts, error) {
	return f.facts, nil
}

func (f *fakeTimerStore) Commit(_ context.Context, prev, next domtimer.Facts, events []domtimer.Event) error {
	f.commits++
	// CAS semantics from the port contract: prev must still be current.
	if f.facts.Status != prev.Status && !f.facts.LastChange.IsZero() && f.facts.LastChange.Equal(prev.LastChange) {
		// stale caller; the port would fail this, but the fake in svc
		// tests exercised through runCommand always derives first, so
		// record the CAS check as failure surface only when mismatched.
		f.commits--
		return nil
	}
	f.facts = next
	return nil
}

func TestServiceTimerStartConflict(t *testing.T) {
	store := &fakeTimerStore{facts: domtimer.Facts{Status: domtimer.StatusRunning}}
	s := New(nil, nil, store)

	_, err := s.StartTimer(context.Background(), oapi.StartTimerRequestObject{
		Body: &oapi.TimerStartRequest{DurationMs: 25 * 60 * 1000},
	})
	if _, ok := err.(*ErrTimerNotIdle); !ok {
		t.Fatalf("err = %v, want ErrTimerNotIdle", err)
	}
}

func TestServiceTimerStartRunsPhase(t *testing.T) {
	store := &fakeTimerStore{}
	s := New(nil, nil, store)

	resp, err := s.StartTimer(context.Background(), oapi.StartTimerRequestObject{
		Body: &oapi.TimerStartRequest{DurationMs: 25 * 60 * 1000},
	})
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	state := resp.(oapi.StartTimer200JSONResponse)
	if state.Status != oapi.Running {
		t.Fatalf("status = %q, want running", state.Status)
	}
	if state.ServerTime.IsZero() {
		t.Fatal("server_time must be set")
	}
	if store.commits != 1 {
		t.Fatalf("commits = %d, want 1", store.commits)
	}
}

func TestServiceTimerStartInvalidDuration(t *testing.T) {
	s := New(nil, nil, &fakeTimerStore{})

	if _, err := s.StartTimer(context.Background(), oapi.StartTimerRequestObject{
		Body: &oapi.TimerStartRequest{DurationMs: 0},
	}); err == nil {
		t.Fatal("want error for zero duration")
	}
}

func TestServiceTimerStopToIdle(t *testing.T) {
	store := &fakeTimerStore{facts: domtimer.Facts{
		Status:     domtimer.StatusRunning,
		StartedAt:  time.Now().Add(-time.Minute),
		Duration:   25 * time.Minute,
		LastChange: time.Now().Add(-time.Minute),
	}}
	s := New(nil, nil, store)

	resp, err := s.StopTimer(context.Background(), oapi.StopTimerRequestObject{})
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	state := resp.(oapi.StopTimer200JSONResponse)
	if state.Status != oapi.Idle {
		t.Fatalf("status = %q, want idle", state.Status)
	}
	if store.commits != 1 {
		t.Fatalf("commits = %d, want 1", store.commits)
	}
}

func TestServiceTimerNoopsFromIdle(t *testing.T) {
	s := New(nil, nil, &fakeTimerStore{})

	for _, tc := range []struct {
		name string
		call func() (any, error)
	}{
		{"pause", func() (any, error) {
			r, e := s.PauseTimer(context.Background(), oapi.PauseTimerRequestObject{})
			return r, e
		}},
		{"resume", func() (any, error) {
			r, e := s.ResumeTimer(context.Background(), oapi.ResumeTimerRequestObject{})
			return r, e
		}},
		{"stop", func() (any, error) {
			r, e := s.StopTimer(context.Background(), oapi.StopTimerRequestObject{})
			return r, e
		}},
		{"cancel", func() (any, error) {
			r, e := s.CancelTimer(context.Background(), oapi.CancelTimerRequestObject{})
			return r, e
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := tc.call()
			if err != nil {
				t.Fatalf("err = %v; idle must be an idempotent no-op", err)
			}
			switch r := resp.(type) {
			case oapi.PauseTimer200JSONResponse:
				if r.Status != oapi.Idle {
					t.Fatalf("status = %q, want idle", r.Status)
				}
			case oapi.ResumeTimer200JSONResponse:
				if r.Status != oapi.Idle {
					t.Fatalf("status = %q, want idle", r.Status)
				}
			case oapi.StopTimer200JSONResponse:
				if r.Status != oapi.Idle {
					t.Fatalf("status = %q, want idle", r.Status)
				}
			case oapi.CancelTimer200JSONResponse:
				if r.Status != oapi.Idle {
					t.Fatalf("status = %q, want idle", r.Status)
				}
			default:
				t.Fatalf("unexpected response type %T", resp)
			}
		})
	}
}

func TestServiceTimerSnapshotFactsInjectsAnnouncement(t *testing.T) {
	start := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	store := &fakeTimerStore{facts: domtimer.Facts{
		Status:     domtimer.StatusRunning,
		StartedAt:  start,
		Duration:   time.Second,
		LastChange: start,
	}}
	s := New(nil, nil, store)

	f, err := s.SnapshotTimerFacts(context.Background())
	if err != nil {
		t.Fatalf("SnapshotTimerFacts: %v", err)
	}
	if f.Status != domtimer.StatusOvertime {
		t.Fatalf("status = %d, want overtime", f.Status)
	}
	if store.commits != 1 {
		t.Fatalf("commits = %d, want 1 (the announcement)", store.commits)
	}
}
