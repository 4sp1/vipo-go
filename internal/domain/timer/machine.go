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
