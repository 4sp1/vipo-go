package svc

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	adaptTimer "github.com/4sp1/vipo-go/internal/adapter/state/timer"
	"github.com/4sp1/vipo-go/internal/domain/timer"
	oapi "github.com/4sp1/vipo-go/internal/port/oapi"
	xlate "github.com/4sp1/vipo-go/internal/port/oapi/http"
)

func now() time.Time { return time.Now().UTC().Truncate(time.Second) }

func (s *Service) stateOf(f timer.Facts) oapi.TimerState {
	st, err := xlate.TimerStateFromDomain(f, now())
	if err != nil {
		return st
	}
	return st
}

func (s *Service) derive(ctx context.Context) (timer.Facts, []timer.Event, error) {
	cur, err := s.timers.Snapshot(ctx)
	if err != nil {
		return timer.Facts{}, nil, err
	}
	next, events := timer.Derive(cur, now())
	if len(events) > 0 {
		if err := s.commitDerived(ctx, cur, next, events); err != nil {
			return timer.Facts{}, nil, err
		}
	}
	return next, nil, nil
}

func (s *Service) commitDerived(ctx context.Context, prev, next timer.Facts, events []timer.Event) error {
	err := s.timers.Commit(ctx, prev, next, events)
	if errors.Is(err, adaptTimer.ErrCompareFailed) {
		// A rival transition won; its (already-committed) facts are the
		// truth this client should see on the next read.
		return nil
	}
	return err
}

func mapCmdError(err error, status timer.Status) error {
	switch {
	case errors.Is(err, timer.ErrNotIdle):
		return &ErrTimerNotIdle{Status: status}
	case errors.Is(err, timer.ErrNonPositive):
		return &ErrInvalidTimerDuration{Value: 0}
	case errors.Is(err, timer.ErrNotActive):
		return nil
	default:
		return err
	}
}

func (s *Service) runCommand(ctx context.Context, cmd any) (oapi.TimerState, error) {
	cur, _, err := s.derive(ctx)
	if err != nil {
		return oapi.TimerState{}, err
	}
	next, cmdEvents, err := timer.Apply(cur, cmd, now())
	if err != nil {
		if mapCmdError(err, cur.Status) == nil {
			return s.stateOf(cur), nil
		}
		return oapi.TimerState{}, mapCmdError(err, cur.Status)
	}
	if err := s.commitDerived(ctx, cur, next, cmdEvents); err != nil {
		return oapi.TimerState{}, err
	}
	return s.stateOf(next), nil
}

func (s *Service) GetTimerState(ctx context.Context, _ oapi.GetTimerStateRequestObject) (oapi.GetTimerStateResponseObject, error) {
	slog.Debug("svc: GetTimerState")

	f, _, err := s.derive(ctx)
	if err != nil {
		return nil, err
	}
	return oapi.GetTimerState200JSONResponse(s.stateOf(f)), nil
}

func (s *Service) StartTimer(ctx context.Context, req oapi.StartTimerRequestObject) (oapi.StartTimerResponseObject, error) {
	slog.Debug("svc: StartTimer")

	if req.Body == nil {
		return nil, &ErrInvalidRequest{Message: "missing request body"}
	}
	if req.Body.DurationMs <= 0 {
		return nil, &ErrInvalidTimerDuration{Value: req.Body.DurationMs}
	}
	if s.timers == nil {
		return nil, fmt.Errorf("timer store unavailable")
	}

	cur, _, err := s.derive(ctx)
	if err != nil {
		return nil, err
	}
	duration := time.Duration(req.Body.DurationMs) * time.Millisecond
	next, cmdEvents, err := timer.Apply(cur, timer.Start{Duration: duration}, now())
	if err != nil {
		return nil, mapCmdError(err, cur.Status)
	}
	if err := s.commitDerived(ctx, cur, next, cmdEvents); err != nil {
		return nil, err
	}
	return oapi.StartTimer200JSONResponse(s.stateOf(next)), nil
}

func (s *Service) PauseTimer(ctx context.Context, _ oapi.PauseTimerRequestObject) (oapi.PauseTimerResponseObject, error) {
	slog.Debug("svc: PauseTimer")

	st, err := s.runCommand(ctx, timer.Pause{})
	if err != nil {
		return nil, err
	}
	return oapi.PauseTimer200JSONResponse(st), nil
}

func (s *Service) ResumeTimer(ctx context.Context, _ oapi.ResumeTimerRequestObject) (oapi.ResumeTimerResponseObject, error) {
	slog.Debug("svc: ResumeTimer")

	st, err := s.runCommand(ctx, timer.Resume{})
	if err != nil {
		return nil, err
	}
	return oapi.ResumeTimer200JSONResponse(st), nil
}

func (s *Service) StopTimer(ctx context.Context, _ oapi.StopTimerRequestObject) (oapi.StopTimerResponseObject, error) {
	slog.Debug("svc: StopTimer")

	st, err := s.runCommand(ctx, timer.Stop{})
	if err != nil {
		return nil, err
	}
	return oapi.StopTimer200JSONResponse(st), nil
}

func (s *Service) CancelTimer(ctx context.Context, _ oapi.CancelTimerRequestObject) (oapi.CancelTimerResponseObject, error) {
	slog.Debug("svc: CancelTimer")

	st, err := s.runCommand(ctx, timer.Cancel{})
	if err != nil {
		return nil, err
	}
	return oapi.CancelTimer200JSONResponse(st), nil
}

// SnapshotTimerFacts returns the post-derivation facts, committing any
// overdue announcement. Exported so app-layer non-JSON consumers (the
// SSE stream) reuse the same derivation path as the JSON endpoints.
func (s *Service) SnapshotTimerFacts(ctx context.Context) (timer.Facts, error) {
	f, _, err := s.derive(ctx)
	return f, err
}
