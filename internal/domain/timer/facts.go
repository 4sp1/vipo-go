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

// Facts is the immutable fact tuple of the loop. The persistence layer
// (issue 33 sub-plan 02) persists exactly this shape in the sessions row.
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
