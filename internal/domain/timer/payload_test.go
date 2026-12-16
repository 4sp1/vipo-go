package timer

import (
	"testing"
	"time"
)

func TestBuildPayload(t *testing.T) {
	start := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	dur := 25 * time.Minute

	t.Run("start payload has no actual end", func(t *testing.T) {
		f := Facts{Status: StatusRunning, StartedAt: start, Duration: dur, LastChange: start}
		p := BuildPayload(f, Event{Kind: EventStarted, At: start})
		if p.Tallied || p.ActualEnd != nil {
			t.Fatalf("payload = %+v", p)
		}
		if !p.AnnouncedEnd.Equal(start.Add(dur)) || p.DurationMS != uint64(dur.Milliseconds()) {
			t.Fatalf("payload = %+v", p)
		}
	})

	t.Run("stop payload tallied with actual end", func(t *testing.T) {
		running := Facts{Status: StatusRunning, StartedAt: start, Duration: dur, LastChange: start}
		f, ev, _ := Apply(running, Stop{}, start.Add(10*time.Minute))
		p := BuildPayload(f, ev[0])
		if !p.Tallied || p.ActualEnd == nil || !p.ActualEnd.Equal(start.Add(10*time.Minute)) {
			t.Fatalf("payload = %+v", p)
		}
	})

	t.Run("cancel payload untallied", func(t *testing.T) {
		running := Facts{Status: StatusRunning, StartedAt: start, Duration: dur, LastChange: start}
		f, ev, _ := Apply(running, Cancel{}, start.Add(3*time.Minute))
		p := BuildPayload(f, ev[0])
		if p.Tallied {
			t.Fatalf("payload = %+v", p)
		}
	})

	t.Run("announced payload untallied yet with true boundary", func(t *testing.T) {
		f := Facts{Status: StatusRunning, StartedAt: start, Duration: dur, LastChange: start}
		d, events := Derive(f, start.Add(dur).Add(2*time.Minute))
		p := BuildPayload(d, events[0])
		if p.Tallied || p.ActualEnd != nil || !p.AnnouncedEnd.Equal(start.Add(dur)) {
			t.Fatalf("payload = %+v", p)
		}
	})
}
