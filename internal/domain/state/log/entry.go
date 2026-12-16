package log

import "time"

type ID int64

type Entry struct {
	ID        ID
	Action    Action
	Session   Session
	Payload   map[string]any
	Timestamp time.Time
}

type Action int

const (
	ActionUnknown Action = iota
	ActionStart
	ActionPause
	ActionReset
	ActionExpire
	ActionResume
	ActionSelect
)

type Session int

const (
	SessionUnknown Session = iota
	SessionWork
	SessionShortBreak
	SessionLongBreak
)

const (
	// Base 16: legacy DBs recorded other semantics on 7..12 (e.g. the
	// removed new_note action as 7), so v2 values start well past them.
	ActionSessionStarted Action = iota + 16
	ActionSessionPaused
	ActionSessionResumed
	ActionSessionStopped
	ActionSessionCancelled
	ActionSessionAnnounced
)
