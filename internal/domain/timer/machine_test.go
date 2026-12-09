package timer

import (
	"testing"
	"time"
)

func TestDeriveAnnouncement(t *testing.T) {
	start := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	dur := 25 * time.Minute
	announcedAt := start.Add(dur)

	t.Run("running and overdue announces", func(t *testing.T) {
		f := Facts{Status: StatusRunning, StartedAt: start, Duration: dur}
		got, events := Derive(f, start.Add(dur).Add(3*time.Minute))
		if got.Status != StatusOvertime {
			t.Fatalf("status = %d, want overtime", got.Status)
		}
		if len(events) != 1 || events[0].Kind != EventAnnounced {
			t.Fatalf("events = %+v, want one announced", events)
		}
		if !events[0].At.Equal(announcedAt) {
			t.Errorf("announced at %v, want logical boundary %v", events[0].At, announcedAt)
		}
	})

	t.Run("running before end announces nothing", func(t *testing.T) {
		f := Facts{Status: StatusRunning, StartedAt: start, Duration: dur}
		got, events := Derive(f, start.Add(dur-1))
		if got.Status != StatusRunning || len(events) != 0 {
			t.Fatalf("got %+v events %+v, want unchanged", got, events)
		}
	})

	t.Run("paused crossing is impossible", func(t *testing.T) {
		f := Facts{
			Status:    StatusPaused,
			StartedAt: start,
			Duration:  dur,
			Pauses:    []PauseInterval{{PausedAt: start.Add(1 * time.Minute)}},
		}
		got, events := Derive(f, start.Add(dur).Add(3*time.Minute))
		if got.Status != StatusPaused || len(events) != 0 {
			t.Fatalf("paused must never cross: got %+v events %+v", got, events)
		}
	})

	t.Run("already overtime is idempotent", func(t *testing.T) {
		f := Facts{
			Status:     StatusOvertime,
			StartedAt:  start,
			Duration:   dur,
			LastChange: announcedAt,
		}
		got, events := Derive(f, start.Add(dur).Add(1*time.Hour))
		if got.Status != StatusOvertime || len(events) != 0 {
			t.Fatalf("derivation must not re-announce: got %+v events %+v", got, events)
		}
	})
}

func TestApplyStart(t *testing.T) {
	idle := Facts{Status: StatusIdle}
	at := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)

	t.Run("starts from idle", func(t *testing.T) {
		got, events, err := Apply(idle, Start{Duration: 25 * time.Minute}, at)
		if err != nil {
			t.Fatalf("err = %v", err)
		}
		if got.Status != StatusRunning || !got.StartedAt.Equal(at) || got.Duration != 25*time.Minute {
			t.Fatalf("facts = %+v", got)
		}
		if len(events) != 1 || events[0].Kind != EventStarted {
			t.Fatalf("events = %+v", events)
		}
	})

	t.Run("rejects while running", func(t *testing.T) {
		running := Facts{Status: StatusRunning, StartedAt: at}
		_, _, err := Apply(running, Start{Duration: 25 * time.Minute}, at)
		if err == nil {
			t.Fatal("want error")
		}
	})

	t.Run("rejects non-positive duration", func(t *testing.T) {
		if _, _, err := Apply(idle, Start{Duration: 0}, at); err == nil {
			t.Fatal("want error for zero duration")
		}
	})
}
