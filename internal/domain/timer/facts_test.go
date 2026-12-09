package timer

import (
	"testing"
	"time"
)

func TestStatusHasFlowingClock(t *testing.T) {
	f := Facts{Status: StatusIdle}
	if f.Flowing() {
		t.Fatal("idle must not flow")
	}
	for _, st := range []struct {
		status Status
		want   bool
	}{
		{StatusRunning, true},
		{StatusOvertime, true},
		{StatusPaused, false},
		{StatusOvertimePaused, false},
	} {
		f := Facts{Status: st.status}
		if f.Flowing() != st.want {
			t.Errorf("status %d: flowing = %v, want %v", st.status, f.Flowing(), st.want)
		}
	}
}

func TestEffectiveElapsed(t *testing.T) {
	start := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	cases := []struct {
		name  string
		facts func() Facts
		now   time.Time
		want  time.Duration
	}{
		{
			name: "no pauses",
			facts: func() Facts {
				return Facts{Status: StatusRunning, StartedAt: start}
			},
			now:  start.Add(5 * time.Minute),
			want: 5 * time.Minute,
		},
		{
			name: "closed pause interval is subtracted",
			facts: func() Facts {
				return Facts{
					Status:    StatusRunning,
					StartedAt: start,
					Pauses: []PauseInterval{
						{PausedAt: start.Add(2 * time.Minute), ResumedAt: start.Add(5 * time.Minute)},
					},
				}
			},
			now:  start.Add(10 * time.Minute),
			want: 7 * time.Minute,
		},
		{
			name: "open pause interval extends to now",
			facts: func() Facts {
				return Facts{
					Status:    StatusPaused,
					StartedAt: start,
					Pauses: []PauseInterval{
						{PausedAt: start.Add(2 * time.Minute)},
					},
				}
			},
			now:  start.Add(10 * time.Minute),
			want: 2 * time.Minute,
		},
		{
			name: "idle counts zero",
			facts: func() Facts {
				return Facts{Status: StatusIdle, StartedAt: start}
			},
			now:  start.Add(5 * time.Minute),
			want: 0,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.facts().EffectiveElapsed(tc.now); got != tc.want {
				t.Errorf("EffectiveElapsed = %v, want %v", got, tc.want)
			}
		})
	}
}
