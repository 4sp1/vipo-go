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

func TestApplyPauseResume(t *testing.T) {
	start := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	running := Facts{Status: StatusRunning, StartedAt: start, Duration: 25 * time.Minute}
	pausedAt := start.Add(5 * time.Minute)
	resumedAt := start.Add(9 * time.Minute)

	t.Run("pause opens interval", func(t *testing.T) {
		got, events, err := Apply(running, Pause{}, pausedAt)
		if err != nil {
			t.Fatalf("err = %v", err)
		}
		if got.Status != StatusPaused {
			t.Fatalf("status = %d", got.Status)
		}
		if len(got.Pauses) != 1 || !got.Pauses[0].PausedAt.Equal(pausedAt) || !got.Pauses[0].ResumedAt.IsZero() {
			t.Fatalf("pauses = %+v", got.Pauses)
		}
		if len(events) != 1 || events[0].Kind != EventPaused {
			t.Fatalf("events = %+v", events)
		}
	})

	t.Run("resume closes interval", func(t *testing.T) {
		paused, _, _ := Apply(running, Pause{}, pausedAt)
		got, events, err := Apply(paused, Resume{}, resumedAt)
		if err != nil {
			t.Fatalf("err = %v", err)
		}
		if got.Status != StatusRunning || !got.Pauses[0].ResumedAt.Equal(resumedAt) {
			t.Fatalf("facts = %+v", got)
		}
		if len(events) != 1 || events[0].Kind != EventResumed {
			t.Fatalf("events = %+v", events)
		}
	})

	t.Run("pause is idempotent", func(t *testing.T) {
		paused, _, _ := Apply(running, Pause{}, pausedAt)
		got, events, err := Apply(paused, Pause{}, pausedAt.Add(time.Minute))
		if err != nil || got.Status != StatusPaused || len(events) != 0 {
			t.Fatalf("err = %v, facts = %+v, events = %+v", err, got, events)
		}
	})

	t.Run("resume is idempotent", func(t *testing.T) {
		got, events, err := Apply(running, Resume{}, resumedAt)
		if err != nil || got.Status != StatusRunning || len(events) != 0 {
			t.Fatalf("err = %v, facts = %+v, events = %+v", err, got, events)
		}
	})

	t.Run("pause rejected from idle", func(t *testing.T) {
		if _, _, err := Apply(Facts{Status: StatusIdle}, Pause{}, pausedAt); err == nil {
			t.Fatal("want error")
		}
	})

	t.Run("resume in overtime leaves overtime region", func(t *testing.T) {
		overtime := Facts{
			Status:     StatusOvertime,
			StartedAt:  start,
			Duration:   25 * time.Minute,
			LastChange: start.Add(26 * time.Minute),
		}
		op, _, _ := Apply(overtime, Pause{}, start.Add(27*time.Minute))
		if op.Status != StatusOvertimePaused {
			t.Fatalf("status = %d, want overtime paused", op.Status)
		}
		got, _, err := Apply(op, Resume{}, start.Add(28*time.Minute))
		if err != nil || got.Status != StatusOvertime {
			t.Fatalf("err = %v, status = %d", err, got.Status)
		}
	})
}

func TestApplyStopCancel(t *testing.T) {
	start := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	stopAt := start.Add(30 * time.Minute)

	t.Run("stop from running tallies", func(t *testing.T) {
		running := Facts{Status: StatusRunning, StartedAt: start, Duration: 25 * time.Minute, LastChange: start}
		got, events, err := Apply(running, Stop{}, stopAt)
		if err != nil {
			t.Fatalf("err = %v", err)
		}
		if got.Status != StatusIdle {
			t.Fatalf("status = %d", got.Status)
		}
		if len(events) != 1 || events[0].Kind != EventStopped {
			t.Fatalf("events = %+v", events)
		}
	})

	t.Run("stop in overtime is legal", func(t *testing.T) {
		ot := Facts{
			Status:     StatusOvertime,
			StartedAt:  start,
			Duration:   25 * time.Minute,
			LastChange: start.Add(25 * time.Minute),
		}
		got, events, err := Apply(ot, Stop{}, stopAt)
		if err != nil || got.Status != StatusIdle || len(events) != 1 || events[0].Kind != EventStopped {
			t.Fatalf("err = %v facts = %+v events = %+v", err, got, events)
		}
	})

	t.Run("cancel untallied emits cancelled event", func(t *testing.T) {
		running := Facts{Status: StatusRunning, StartedAt: start, Duration: 25 * time.Minute, LastChange: start}
		got, events, err := Apply(running, Cancel{}, stopAt)
		if err != nil || got.Status != StatusIdle {
			t.Fatalf("err = %v facts = %+v", err, got)
		}
		if len(events) != 1 || events[0].Kind != EventCancelled {
			t.Fatalf("events = %+v", events)
		}
	})

	t.Run("stop idle is rejected", func(t *testing.T) {
		if _, _, err := Apply(Facts{Status: StatusIdle}, Stop{}, stopAt); err == nil {
			t.Fatal("want error")
		}
	})
}
