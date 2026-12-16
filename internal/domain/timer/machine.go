package timer

import (
	"errors"
	"fmt"
	"time"
)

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

// Command errors the machine issues. The domain issues typed errors; the
// app layer maps them to HTTP codes (decided in sub-plan 03).
var (
	ErrNotIdle     = errors.New("timer: start requires idle")
	ErrNonPositive = errors.New("timer: duration must be positive")
	ErrNotActive   = errors.New("timer: command requires an active phase")
)

// Start announces a new pomodoro phase of the given duration.
type Start struct {
	Duration time.Duration
}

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

// Stop ends the active phase now and tallies it, no matter how short its
// effective elapsed time was (tallied short sessions are supported).
type Stop struct{}

// Cancel leaves the active phase without tallying it. Still an event: a
// phase that was started and canceled is something that happened.
type Cancel struct{}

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
	default:
		return f, nil, fmt.Errorf("timer: unknown command %T", cmd)
	}
}
