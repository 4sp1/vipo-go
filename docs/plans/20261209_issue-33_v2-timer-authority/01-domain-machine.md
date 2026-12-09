# V2 Timer Authority — 01: Domain Machine

> **For agentic workers:** REQUIRED SUB-SKILL: Use supervised-plan-execution to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Issue:** docs/issues/33.md
**Index:** 00-index.md in this directory

**Goal:** a pure, dependency-free state machine in `internal/domain/timer`
that derives all timer truth (including the announcement of a phase end)
from an immutable fact tuple, accepts the five client commands
(start/pause/resume/stop/cancel), and emits events for a later sub-plan to
persist.

**Architecture:** facts-in/events-out. The machine never touches clocks,
storage, or HTTP: every function takes facts and an explicit `now
time.Time` and returns new facts plus the truth-change events that the
transition implies. Persisted lazily by a later layer, which also gives us
the idempotent reconnect behavior for free (re-applying derivation to
already-announced facts emits nothing).

**Tech Stack:** stdlib only (`time`, `errors`, `fmt`). Package `timer` sits
next to `internal/domain/state/{pomodoro,note,log}` but is not a persisted
aggregate — it is the derivation over `sessions` facts that 02 will
persist.

---

### Task 1: Fact types and status derivation predicate

**Files:**

- Create: `internal/domain/timer/facts.go`
- Test: `internal/domain/timer/facts_test.go`

The fact tuple is the single source of truth 02 persists and 03 returns to
clients. Statuses follow the state machine in issue 33 ("The state
machine"): only `Running` and `Overtime` have a flowing clock.

- [x] **Step 1: Write the failing test**

```go
package timer

import (
	"testing"
	"time"
)

func TestStatusHasFlowingClock(t *testing.T) {
	idle := Facts{Status: StatusIdle}
	if idle.Flowing() {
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
```

- [x] **Step 2: Run test to verify it fails**

Run: `go test ./internal/domain/timer/ -run TestStatusHasFlowingClock -v`
Expected: FAIL (types do not exist)

- [x] **Step 3: Write minimal implementation**

```go
// Package timer derives the authoritative pomodoro loop state from an
// immutable fact tuple. See docs/issues/33.md for the machine's semantics.
package timer

import "time"

// Status is the derived status of the single global loop.
type Status int

const (
	StatusIdle Status = iota
	StatusRunning
	StatusPaused
	StatusOvertime
	StatusOvertimePaused
)

// PauseInterval records one clock halt. ResumedAt is zero while the halt is
// ongoing (status paused).
type PauseInterval struct {
	PausedAt  time.Time
	ResumedAt time.Time
}

// Facts is the immutable fact tuple of the loop. 02 persists exactly this
// shape in the sessions table row.
type Facts struct {
	Status     Status
	StartedAt  time.Time
	Duration   time.Duration
	Pauses     []PauseInterval
	LastChange time.Time
}

// Flowing reports whether the clock currently advances announced duration
// (true only in Running and Overtime, per issue 33).
func (f Facts) Flowing() bool {
	return f.Status == StatusRunning || f.Status == StatusOvertime
}
```

- [x] **Step 4: Run test to verify it passes**

Run: `go test ./internal/domain/timer/ -v`
Expected: PASS

- [x] **Step 5: Commit**

Use `core-commands` commit sequence:

1. `mktemp`
2. Read the temp file
3. Write the caveman-commit message into it (`feat(domain): timer fact tuple`), plus body only if needed
4. `jj describe --stdin < "/tmp/tmp.XXXXXX" && rm "/tmp/tmp.XXXXXX" && jj new`

---

### Task 2: Effective elapsed time and paused-total arithmetic

**Files:**

- Modify: `internal/domain/timer/facts.go`
- Test: `internal/domain/timer/facts_test.go`

Pause halts the clock: only time spent in flowing states counts toward the
announced duration (issue 33, "pause actually stops the clock"). This fuel
is what makes the disconnect case derivable later.

- [x] **Step 1: Write the failing test**

```go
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
					Status: StatusPaused,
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
```

- [x] **Step 2: Run test to verify it fails**

Run: `go test ./internal/domain/timer/ -run TestEffectiveElapsed -v`
Expected: FAIL (method undefined)

- [x] **Step 3: Write minimal implementation**

Add to `internal/domain/timer/facts.go`:

```go
// PausedTotal sums all clock time that does not count toward the announced
// duration, up to now.
func (f Facts) PausedTotal(now time.Time) time.Duration {
	var total time.Duration
	for _, p := range f.Pauses {
		end := p.ResumedAt
		if end.IsZero() {
			end = now
		}
		total += end.Sub(p.PausedAt)
	}
	return total
}

// EffectiveElapsed is the clock time that counts toward the announced
// duration at now: wall time minus paused time.
func (f Facts) EffectiveElapsed(now time.Time) time.Duration {
	if f.Status == StatusIdle {
		return 0
	}
	return now.Sub(f.StartedAt) - f.PausedTotal(now)
}
```

- [x] **Step 4: Run test to verify it passes**

Run: `go test ./internal/domain/timer/ -v`
Expected: PASS

- [x] **Step 5: Commit with caveman-commit**

Message: `feat(domain): paused-aware elapsed derivation`
Sequence: mktemp, Read, Write, `jj describe --stdin < path && rm path && jj new`

---

### Task 3: Derived announcement crossing into overtime

**Files:**

- Create: `internal/domain/timer/machine.go`
- Test: `internal/domain/timer/machine_test.go`

The announcement is derived, never commanded (issue 33). When the clock
crosses the announced end in a flowing state, Derive moves facts into the
overtime region and emits the announced event with the **logical**
announcement time — the boundary itself, not the moment a later caller
queried. Re-deriving already-overtime facts emits nothing, so the
persistence layer's reconnect trigger is idempotent by construction.

- [x] **Step 1: Write the failing test**

```go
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
```

- [x] **Step 2: Run test to verify it fails**

Run: `go test ./internal/domain/timer/ -run TestDeriveAnnouncement -v`
Expected: FAIL

- [x] **Step 3: Write minimal implementation**

```go
package timer

import "time"

type EventKind int

const (
	EventAnnounced EventKind = iota
	EventStarted
	EventPaused
	EventResumed
	EventStopped
	EventCancelled
)

func (k EventKind) String() string {
	return [...]string{
		"announced", "started", "paused", "resumed", "stopped", "cancelled",
	}[k]
}

// Event is one truth change the derivation or a command implies. At is the
// logical time of the truth: the boundary crossing for announced, the
// server time of the command otherwise.
type Event struct {
	Kind EventKind
	At   time.Time
}

// Derive resolves any overdue announcement lazily. It is pure and
// idempotent: facts already in the overtime region produce no events, so
// callers may derive on every read and on every reconnect.
func Derive(f Facts, now time.Time) (Facts, []Event) {
	if !f.Flowing() || f.Status == StatusOvertime {
		return f, nil
	}
	if f.EffectiveElapsed(now) < f.Duration {
		return f, nil
	}
	// The logical boundary: the announced end shifted by every pause that
	// had already completed by then. Because crossing requires a flowing
	// clock and pause freezes the clock, PausedTotal(now) equals
	// PausedTotal(boundary) here.
	boundary := f.StartedAt.Add(f.Duration + f.PausedTotal(now))
	f.Status = StatusOvertime
	f.LastChange = boundary
	return f, []Event{{Kind: EventAnnounced, At: boundary}}
}
```

- [x] **Step 4: Run test to verify it passes**

Run: `go test ./internal/domain/timer/ -v`
Expected: PASS

- [x] **Step 5: Commit with caveman-commit**

Message: `feat(domain): derived announcement into overtime`
Sequence: mktemp, Read, Write, `jj describe --stdin < path && rm path && jj new`

---

### Task 4: start command (idle-only)

**Files:**

- Modify: `internal/domain/timer/machine.go`
- Test: `internal/domain/timer/machine_test.go`

`start` is valid only from idle (issue 33: "start from any non-idle state
is rejected") and carries the client-announced duration. Duration must be
positive; a zero or negative announcement is a validation error, decided at
the domain level rather than the HTTP layer so no caller gets it wrong.

- [x] **Step 1: Write the failing test**

```go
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
```

- [x] **Step 2: Run test to verify it fails**

Run: `go test ./internal/domain/timer/ -run TestApplyStart -v`
Expected: FAIL

- [x] **Step 3: Write minimal implementation**

```go
// Command errors the machine issues. Domain issues typed errors; the
// app layer maps them to HTTP codes (400 for validation, rejection
// shapes decided in 03).
var (
	ErrNotIdle     = errors.New("timer: start requires idle")
	ErrNonPositive = errors.New("timer: duration must be positive")
	ErrNotActive   = errors.New("timer: command requires an active phase")
)

// Start announces a new pomodoro phase of the given duration.
type Start struct {
	Duration time.Duration
}

// Apply is the single command entry point of the machine.
func Apply(f Facts, cmd any, now time.Time) (Facts, []Event, error) {
	switch c := cmd.(type) {
	case Start:
		if f.Status != StatusIdle {
			return f, nil, ErrNotIdle
		}
		if c.Duration <= 0 {
			return f, nil, ErrNonPositive
		}
		f.Status = StatusRunning
		f.StartedAt = now
		f.Duration = c.Duration
		f.Pauses = nil
		f.LastChange = now
		return f, []Event{{Kind: EventStarted, At: now}}, nil
	default:
		return f, nil, fmt.Errorf("timer: unknown command %T", cmd)
	}
}
```

- [x] **Step 4: Run test to verify it passes**

Run: `go test ./internal/domain/timer/ -v`
Expected: PASS

- [x] **Step 5: Commit with caveman-commit**

Message: `feat(domain): start command, idle-only`
Sequence: mktemp, Read, Write, `jj describe --stdin < path && rm path && jj new`

---

### Task 5: pause and resume commands with interval bookkeeping

**Files:**

- Modify: `internal/domain/timer/machine.go`
- Test: `internal/domain/timer/machine_test.go`

Pause halts the clock; resume reopens it. Both are idempotent (issue 33,
"no-op reconnection"): pausing an already-paused phase and resuming a
flowing phase are no-ops that return current facts without events. Pausing
in overtime is legal; the deadline simply cannot advance while paused.

- [x] **Step 1: Write the failing test**

```go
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
		// Pausing inside overtime then resuming returns the phase to
		// overtime status (it was overtime-resumed).
		overtime := Facts{Status: StatusOvertime, StartedAt: start, Duration: 25 * time.Minute,
			LastChange: start.Add(26 * time.Minute)}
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
```

- [x] **Step 2: Run test to verify it fails**

Run: `go test ./internal/domain/timer/ -run TestApplyPauseResume -v`
Expected: FAIL

- [x] **Step 3: Write minimal implementation**

```go
// Pause halts the clock of an active phase.
type Pause struct{}

// Resume reopens a paused phase; it returns the phase to the region it was
// paused in (running back to running, overtime back to overtime).
type Resume struct{}

func pauseTarget(f Facts) Status {
	if f.Status == StatusOvertime || f.Status == StatusOvertimePaused {
		return StatusOvertimePaused
	}
	return StatusPaused
}

func resumeTarget(f Facts) Status {
	if f.Status == StatusOvertimePaused {
		return StatusOvertime
	}
	return StatusRunning
}

func isActive(f Facts) bool {
	return f.Status != StatusIdle
}
```

Replace the `default:` branch tail of `Apply` and add the cases:

```go
	case Pause:
		if !isActive(f) {
			return f, nil, ErrNotActive
		}
		if f.Status == StatusPaused || f.Status == StatusOvertimePaused {
			return f, nil, nil
		}
		f.Status = pauseTarget(f)
		f.Pauses = append(f.Pauses, PauseInterval{PausedAt: now})
		f.LastChange = now
		return f, []Event{{Kind: EventPaused, At: now}}, nil
	case Resume:
		if !isActive(f) {
			return f, nil, ErrNotActive
		}
		if f.Status != StatusPaused && f.Status != StatusOvertimePaused {
			return f, nil, nil
		}
		last := len(f.Pauses) - 1
		f.Pauses[last].ResumedAt = now
		f.Status = resumeTarget(f)
		f.LastChange = now
		return f, []Event{{Kind: EventResumed, At: now}}, nil
```

Declare nothing new in Task 5: `ErrNotActive` is already declared in the
Task 4 var block.

- [x] **Step 4: Run test to verify it passes**

Run: `go test ./internal/domain/timer/ -v`
Expected: PASS

- [x] **Step 5: Commit with caveman-commit**

Message: `feat(domain): idempotent pause-resume intervals`
Sequence: mktemp, Read, Write, `jj describe --stdin < path && rm path && jj new`

---

### Task 6: stop and cancel, any active state

**Files:**

- Modify: `internal/domain/timer/machine.go`
- Test: `internal/domain/timer/machine_test.go`

Stop is the tallied stop-now command (valid from any active state,
including paused and overtime — this is the `reset (tallied) + start` flow
of previous clients); cancel is the untallied leave. Both clear to idle.
Cancel still emits an event so 02 can log the untallied fact (issue 33,
"cancel logged").

- [x] **Step 1: Write the failing test**

```go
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
		ot := Facts{Status: StatusOvertime, StartedAt: start, Duration: 25 * time.Minute, LastChange: start.Add(25 * time.Minute)}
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
```

- [x] **Step 2: Run test to verify it fails**

Run: `go test ./internal/domain/timer/ -run TestApplyStopCancel -v`
Expected: FAIL

- [x] **Step 3: Write minimal implementation**

```go
// Stop ends the active phase now and tallies it, no matter how short its
// effective elapsed time was (tallied short sessions are supported).
type Stop struct{}

// Cancel leaves the active phase without tallying it. Still an event: a
// phase that was started and canceled is something that happened.
type Cancel struct{}
```

Apply cases:

```go
	case Stop:
		if !isActive(f) {
			return f, nil, ErrNotActive
		}
		f.Status = StatusIdle
		f.Pauses = nil
		f.LastChange = now
		return f, []Event{{Kind: EventStopped, At: now}}, nil
	case Cancel:
		if !isActive(f) {
			return f, nil, ErrNotActive
		}
		f.Status = StatusIdle
		f.Pauses = nil
		f.LastChange = now
		return f, []Event{{Kind: EventCancelled, At: now}}, nil
```

Note the facts zeroing: idle facts keep `StartedAt`/`Duration` of the last
phase for display purposes (03 will decide what the snapshot shows), but
pauses are cleared because no interval may outlive its phase.

- [x] **Step 4: Run test to verify it passes**

Run: `go test ./internal/domain/timer/ -v`
Expected: PASS

- [x] **Step 5: Commit with caveman-commit**

Message: `feat(domain): tallied stop and untallied cancel`
Sequence: mktemp, Read, Write, `jj describe --stdin < path && rm path && jj new`

---

### Task 7: fact-tuple payload for log mirroring

**Files:**

- Create: `internal/domain/timer/payload.go`
- Test: `internal/domain/timer/payload_test.go`

02 mirrors truth changes into `log_entries` with the payload contract
settled in issue 33 ("fact tuple payload"): `started_at`, `announced_end`,
`actual_end` (nil until a stop or cancel), `duration_ms` (millis — the
payload is JSON, so represent the duration exactly rather than as a
fuzzy `seconds` int), `tallied`. Build it from facts plus the emitted
event so the log entry is self-contained and needs no sessions row
to interpret.

- [x] **Step 1: Write the failing test**

```go
func TestPayload(t *testing.T) {
	start := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	dur := 25 * time.Minute

	t.Run("start payload has no actual end", func(t *testing.T) {
		f := Facts{Status: StatusRunning, StartedAt: start, Duration: dur, LastChange: start}
		p := Payload(f, Event{Kind: EventStarted, At: start})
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
		p := Payload(f, ev[0])
		if !p.Tallied || p.ActualEnd == nil || !p.ActualEnd.Equal(start.Add(10*time.Minute)) {
			t.Fatalf("payload = %+v", p)
		}
	})

	t.Run("cancel payload untallied", func(t *testing.T) {
		running := Facts{Status: StatusRunning, StartedAt: start, Duration: dur, LastChange: start}
		f, ev, _ := Apply(running, Cancel{}, start.Add(3*time.Minute))
		p := Payload(f, ev[0])
		if p.Tallied {
			t.Fatalf("payload = %+v", p)
		}
	})

	t.Run("announced payload untallied yet with true boundary", func(t *testing.T) {
		f := Facts{Status: StatusRunning, StartedAt: start, Duration: dur, LastChange: start}
		d, events := Derive(f, start.Add(dur).Add(2*time.Minute))
		p := Payload(d, events[0])
		if p.Tallied || p.ActualEnd != nil || !p.AnnouncedEnd.Equal(start.Add(dur)) {
			t.Fatalf("payload = %+v", p)
		}
	})
}
```

- [x] **Step 2: Run test to verify it fails**

Run: `go test ./internal/domain/timer/ -run TestPayload -v`
Expected: FAIL

- [x] **Step 3: Write minimal implementation**

```go
package timer

import "time"

// Payload is the fact tuple mirrored into log_entries for every truth
// change. Self-contained by design: interpreters never need the sessions
// row (issue 33, Q3.4).
type Payload struct {
	StartedAt    time.Time  `json:"started_at"`
	AnnouncedEnd time.Time  `json:"announced_end"`
	DurationMS   uint64     `json:"duration_ms"`
	Tallied      bool       `json:"tallied"`
	ActualEnd    *time.Time `json:"actual_end,omitempty"`
}

// Payload builds the fact tuple for a truth-change event against the
// resulting facts. Tallied is true only for stopped phases.
func Payload(f Facts, ev Event) Payload {
	p := Payload{
		StartedAt:    f.StartedAt,
		AnnouncedEnd: f.StartedAt.Add(f.Duration),
		DurationMS:   uint64(f.Duration.Milliseconds()),
		Tallied:      ev.Kind == EventStopped,
	}
	if ev.Kind == EventStopped || ev.Kind == EventCancelled {
		at := ev.At
		p.ActualEnd = &at
	}
	return p
}
```

- [x] **Step 4: Run test to verify it passes**

Run: `go test ./internal/domain/timer/ -v`
Expected: PASS

- [x] **Step 5: Commit with caveman-commit**

Message: `feat(domain): fact tuple payload for mirrors`
Sequence: mktemp, Read, Write, `jj describe --stdin < path && rm path && jj new`

---

### Task 8: package vet and full suite

**Files:** (none modified)

- [x] **Step 1: Run the full test suite and vet**

Run: `go build ./... && go test ./... && go vet ./...`
Expected: all green. The domain package must not import anything outside
the standard library — verify with
`go list -deps ./internal/domain/timer | grep -v '^internal/' | grep github || echo clean`
Expected: `clean` (stdlib only, per the domain rule in `AGENTS.md`).

- [x] **Step 2: Fix and rerun if anything fails**

No placeholder fixes; every failure gets a real fix now.

- [x] **Step 3: Commit with caveman-commit (only if fixes were needed)**

Message: `fix(domain): timer machine review fallout`
Sequence: mktemp, Read, Write, `jj describe --stdin < path && rm path && jj new`
