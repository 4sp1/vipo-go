package svc

import (
	"fmt"

	domtimer "github.com/4sp1/vipo-go/internal/domain/timer"
)

type ErrInvalidPomodoroState struct{ Value string }

func (e *ErrInvalidPomodoroState) Error() string {
	return fmt.Sprintf("invalid pomodoro_state: %s", e.Value)
}

type ErrInvalidLogAction struct{ Value string }

func (e *ErrInvalidLogAction) Error() string {
	return fmt.Sprintf("invalid action: %s", e.Value)
}

type ErrInvalidSession struct{ Value string }

func (e *ErrInvalidSession) Error() string {
	return fmt.Sprintf("invalid session: %s", e.Value)
}

type ErrInvalidLimit struct{ Value int }

func (e *ErrInvalidLimit) Error() string {
	return fmt.Sprintf("invalid limit: %d", e.Value)
}

type ErrInvalidOffset struct{ Value int }

func (e *ErrInvalidOffset) Error() string {
	return fmt.Sprintf("invalid offset: %d", e.Value)
}

type ErrInvalidRequest struct{ Message string }

func (e *ErrInvalidRequest) Error() string {
	if e.Message == "" {
		return "invalid request"
	}
	return e.Message
}

// ErrTimerNotIdle is the start command issued on an active loop.
type ErrTimerNotIdle struct{ Status domtimer.Status }

func (e *ErrTimerNotIdle) Error() string {
	return fmt.Sprintf("timer start requires idle, status is %d", e.Status)
}

// ErrInvalidTimerDuration is a non-positive requested duration.
type ErrInvalidTimerDuration struct{ Value int64 }

func (e *ErrInvalidTimerDuration) Error() string {
	return fmt.Sprintf("timer duration must be positive, got %d", e.Value)
}

// ErrTimerNotImplemented marks v2 handlers during rollout.
type ErrTimerNotImplemented struct{}

func (e *ErrTimerNotImplemented) Error() string { return "timer: not implemented" }
