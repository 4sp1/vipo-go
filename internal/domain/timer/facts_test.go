package timer

import "testing"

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
