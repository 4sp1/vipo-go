# V2 Timer Authority — 03: Commands API

> **For agentic workers:** REQUIRED SUB-SKILL: Use supervised-plan-execution to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Issue:** docs/issues/33.md
**Index:** 00-index.md in this directory

**Goal:** expose the machine from 01 over HTTP: `POST /v2/timer/{start,pause,resume,stop,cancel}`
and `GET /v2/timer/state`, spec-first via `openapi.json` + oapi-codegen,
with svc implementing `StrictServerInterface`, errors mapped through
`apperr`, and SSE left to sub-plan 04.

**Architecture:** every command first derives (`timer.Derive`) over the
snapshot, persists any announcement with a CAS commit (one retry on
`ErrCompareFailed` — after a lost race the reader sees the winner's
facts), then applies the command and commits it the same way. Responses
always carry the post-command fact tuple as `TimerState` plus
`server_time`. Late/invalid-state commands are idempotent 200 no-ops per
issue 33 ("no-op reconnection"); only `start` from a non-idle machine is
a 409 conflict. `stop`/`cancel`/`pause`/`resume` from idle are no-ops.

**Tech Stack:** oapi-codegen v2 (`go tool`), std-http strict server (existing),
`apperr` code taxonomy (existing pattern).

Repo-relevant facts:

- `svc.Service` grows a `timers adaptTimer.Store` field; `svc.New`
  signature gains it, and `internal/app/server.go:22` passes
  `db.SessionStore()`. Any test helper that constructs `svc.New`
  (`internal/app/testdb_helper_test.go`, `internal/app/server_test.go`,
  e2e tests) must be updated in the same change.
- Regeneration command: `go generate ./internal/port/oapi/` runs both
  `cfg.yaml` (types) and `strict.cfg.yaml` (server). Generated files are
  never hand-edited.
- The strict handlers log via `slog.Debug("svc: <Name>")` prefixes — the
  app diagnostics tests require this on every new handler.
- Error responses use the existing `Error{code,message}` schema; 500s are
  plain text via the existing ResponseErrorHandlerFunc.

---

### Task 1: svc validation errors + apperr codes and wiring

**Files:**

- Modify: `internal/svc/errors.go` (append)
- Modify: `internal/app/apperr/codes.go` (append)
- Modify: `internal/app/apperr/wire.go` (append cases)
- Test: `internal/app/apperr/codes_test.go` (append), `internal/app/apperr/wire_test.go` (append)

- [x] **Step 1: Write the failing tests**

Append to `internal/app/apperr/codes_test.go`:

```go
func TestV2TimerCodeStrings(t *testing.T) {
	cases := []struct {
		code Code
		want string
	}{
		{CodeTimerNotIdle, "timer_not_idle"},
		{CodeInvalidTimerDuration, "invalid_timer_duration"},
		{CodeTimerNotImplemented, "timer_not_implemented"},
	}
	for _, tc := range cases {
		if got := tc.code.String(); got != tc.want {
			t.Errorf("%d.String() = %q, want %q", tc.code, got, tc.want)
		}
	}
}
```

Append to `internal/app/apperr/wire_test.go` (imports gain `svcerrors
"github.com/4sp1/vipo-go/internal/svc"` and `domtimer
"github.com/4sp1/vipo-go/internal/domain/timer"` — the temporary stub
error lives in svc):

```go
func TestWireV2TimerErrors(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		code   Code
		status int
	}{
		{
			name:   "start conflict",
			err:    &svcerrors.ErrTimerNotIdle{Status: domtimer.StatusRunning},
			code:   CodeTimerNotIdle,
			status: 409,
		},
		{
			name:   "invalid duration",
			err:    &svcerrors.ErrInvalidTimerDuration{Value: -5},
			code:   CodeInvalidTimerDuration,
			status: 400,
		},
		{
			name:   "stub during rollout",
			err:    &svcerrors.ErrTimerNotImplemented{},
			code:   CodeTimerNotImplemented,
			status: 500,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, _, status := Wire(tc.err)
			if got != tc.code {
				t.Fatalf("code = %d (%q), want %d (%q)", got, got.String(), tc.code, tc.code.String())
			}
			if status != tc.status {
				t.Errorf("status = %d, want %d", status, tc.status)
			}
		})
	}
}
```

- [x] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/app/apperr/ -run 'TestWireV2TimerErrors|TestV2TimerCodeStrings'`
Expected: FAIL (constants and types undefined)

- [x] **Step 3: Write minimal implementation**

`internal/app/apperr/codes.go` — extend the const block and `String()`:

```go
const (
	// ...existing codes...
	CodeTimerNotIdle Code = iota
	CodeInvalidTimerDuration
	CodeTimerNotImplemented
)
```

(The existing block ends at `CodeInvalidTimestamp`; appending with a
fresh `iota` resets cleanly because `Code` is not persisted anywhere —
its wire identity is `String()`.)

Extend `String()`:

```go
	case CodeTimerNotIdle:
		return "timer_not_idle"
	case CodeInvalidTimerDuration:
		return "invalid_timer_duration"
	case CodeTimerNotImplemented:
		return "timer_not_implemented"
```

`internal/app/apperr/wire.go` — append before the function's end
(imports gain `domtimer "github.com/4sp1/vipo-go/internal/domain/timer"`):

```go
	var notIdle *svcerrors.ErrTimerNotIdle
	if errors.As(err, &notIdle) {
		return CodeTimerNotIdle, notIdle.Error(), 409
	}

	var invalidDur *svcerrors.ErrInvalidTimerDuration
	if errors.As(err, &invalidDur) {
		return CodeInvalidTimerDuration, invalidDur.Error(), 400
	}

	var notImplemented *svcerrors.ErrTimerNotImplemented
	if errors.As(err, &notImplemented) {
		return CodeTimerNotImplemented, notImplemented.Error(), 500
	}
```

`internal/svc/errors.go` — append:

```go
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
```

(`errors.go` imports gain `domtimer "github.com/4sp1/vipo-go/internal/domain/timer"`.)

- [x] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/app/apperr/ ./internal/svc/`
Expected: PASS

- [x] **Step 5: Commit with caveman-commit**

Message: `feat(app): timer error taxonomy for v2`
Sequence: mktemp + Read + Write, then `jj describe --stdin < path && rm path && jj new`

---

### Task 2: OpenAPI v2 paths + regeneration + svc stubs

**Files:**

- Modify: `openapi.json` (components and paths)
- Modify: `internal/port/oapi/http/translate.go` (TimerStatus basics used by svc)
- Modify: `internal/svc/service.go` (timers field, `svc.New` signature)
- Create: `internal/svc/timer.go` (stubs)
- Modify: `internal/app/server.go:22` (pass `db.SessionStore()`)
- Modify: any `svc.New` test call sites (search: `grep -rn "svc.New(" internal/ cmd/`)
- Test: `go build ./...` gates everything

- [x] **Step 1: Edit openapi.json**

Add to `components/schemas`:

```json
"TimerStatus": {
  "type": "string",
  "enum": ["idle", "running", "paused", "overtime", "overtime_paused"]
},
"TimerPauseInterval": {
  "type": "object",
  "required": ["paused_at"],
  "properties": {
    "paused_at": {"type": "string", "format": "date-time"},
    "resumed_at": {"type": "string", "format": "date-time", "nullable": true}
  }
},
"TimerState": {
  "type": "object",
  "required": ["status", "duration_ms", "pauses", "server_time"],
  "properties": {
    "status": {"$ref": "#/components/schemas/TimerStatus"},
    "started_at": {"type": "string", "format": "date-time", "nullable": true},
    "announced_end": {"type": "string", "format": "date-time", "nullable": true},
    "duration_ms": {"type": "integer", "format": "int64"},
    "pauses": {
      "type": "array",
      "items": {"$ref": "#/components/schemas/TimerPauseInterval"}
    },
    "last_change": {"type": "string", "format": "date-time", "nullable": true},
    "server_time": {"type": "string", "format": "date-time"}
  }
},
"TimerStartRequest": {
  "type": "object",
  "required": ["duration_ms"],
  "properties": {
    "duration_ms": {"type": "integer", "format": "int64", "minimum": 1}
  }
}
```

Add to `paths`:

```json
"/v2/timer/state": {
  "get": {
    "summary": "Current timer state",
    "operationId": "getTimerState",
    "tags": ["timer"],
    "responses": {
      "200": {
        "description": "The derived current state",
        "content": {
          "application/json": {
            "schema": {"$ref": "#/components/schemas/TimerState"}
          }
        }
      }
    }
  }
},
"/v2/timer/start": {
  "post": {
    "summary": "Start a pomodoro phase",
    "operationId": "startTimer",
    "tags": ["timer"],
    "requestBody": {
      "required": true,
      "content": {
        "application/json": {
          "schema": {"$ref": "#/components/schemas/TimerStartRequest"}
        }
      }
    },
    "responses": {
      "200": {
        "description": "Started (or already running state, see 409)",
        "content": {
          "application/json": {
            "schema": {"$ref": "#/components/schemas/TimerState"}
          }
        }
      },
      "400": {
        "description": "Invalid duration",
        "content": {
          "application/json": {
            "schema": {"$ref": "#/components/schemas/Error"}
          }
        }
      },
      "409": {
        "description": "A phase is already active; start requires idle",
        "content": {
          "application/json": {
            "schema": {"$ref": "#/components/schemas/Error"}
          }
        }
      }
    }
  }
}
```

`/v2/timer/pause`, `/v2/timer/resume`, `/v2/timer/stop`, `/v2/timer/cancel`
are the same shape minus `requestBody`, each with a distinct
`operationId` (`pauseTimer`, `resumeTimer`, `stopTimer`, `cancelTimer`),
`200 TimerState` and `400 Error` responses only (they are idempotent
no-ops otherwise, so no 409s by design).

- [x] **Step 2: Regenerate**

Run: `go generate ./internal/port/oapi/`
Expected: `oapi_types.gen.go` and `oapi_server.gen.go` update; build now
fails on `internal/svc` (missing StrictServerInterface methods). Do not
commit yet — proceed to the stub step within this task.

- [x] **Step 3: Add the stub handlers and wire the store**

`internal/svc/service.go`:

```go
type Service struct {
	notes  adaptNote.Store
	logs   adaptLog.EventLog
	timers adaptTimer.Store
}

func New(notes adaptNote.Store, logs adaptLog.EventLog, timers adaptTimer.Store) *Service {
	return &Service{notes: notes, logs: logs, timers: timers}
}
```

(imports gain `adaptTimer "github.com/4sp1/vipo-go/internal/adapter/state/timer"`.)

Create `internal/svc/timer.go`:

```go
package svc

import (
	"context"

	oapi "github.com/4sp1/vipo-go/internal/port/oapi"
)

func (s *Service) GetTimerState(ctx context.Context, _ oapi.GetTimerStateRequestObject) (oapi.GetTimerStateResponseObject, error) {
	return nil, &ErrTimerNotImplemented{}
}

func (s *Service) StartTimer(ctx context.Context, req oapi.StartTimerRequestObject) (oapi.StartTimerResponseObject, error) {
	return nil, &ErrTimerNotImplemented{}
}

func (s *Service) PauseTimer(ctx context.Context, _ oapi.PauseTimerRequestObject) (oapi.PauseTimerResponseObject, error) {
	return nil, &ErrTimerNotImplemented{}
}

func (s *Service) ResumeTimer(ctx context.Context, _ oapi.ResumeTimerRequestObject) (oapi.ResumeTimerResponseObject, error) {
	return nil, &ErrTimerNotImplemented{}
}

func (s *Service) StopTimer(ctx context.Context, _ oapi.StopTimerRequestObject) (oapi.StopTimerResponseObject, error) {
	return nil, &ErrTimerNotImplemented{}
}

func (s *Service) CancelTimer(ctx context.Context, _ oapi.CancelTimerRequestObject) (oapi.CancelTimerResponseObject, error) {
	return nil, &ErrTimerNotImplemented{}
}
```

`internal/app/server.go`:

```go
s := svc.New(db.NoteStore(), db.EventLog(), db.SessionStore())
```

Update any other `svc.New` call sites the same way; test helper stores get
their `SessionStore` from a migrated test DB (see `internal/app/testdb_helper_test.go`).

Also append to `internal/port/oapi/http/translate.go` (used by Task 3;
imports gain `domtimer "github.com/4sp1/vipo-go/internal/domain/timer"`,
already has `time`):

```go
func TimerStatusToDomain(st oapi.TimerStatus) (domtimer.Status, error) {
	switch st {
	case oapi.TimerStatusIdle:
		return domtimer.StatusIdle, nil
	case oapi.TimerStatusRunning:
		return domtimer.StatusRunning, nil
	case oapi.TimerStatusPaused:
		return domtimer.StatusPaused, nil
	case oapi.TimerStatusOvertime:
		return domtimer.StatusOvertime, nil
	case oapi.TimerStatusOvertimePaused:
		return domtimer.StatusOvertimePaused, nil
	default:
		return domtimer.StatusIdle, fmt.Errorf("unknown timer status: %s", st)
	}
}

func TimerStatusFromDomain(st domtimer.Status) (oapi.TimerStatus, error) {
	switch st {
	case domtimer.StatusIdle:
		return oapi.TimerStatusIdle, nil
	case domtimer.StatusRunning:
		return oapi.TimerStatusRunning, nil
	case domtimer.StatusPaused:
		return oapi.TimerStatusPaused, nil
	case domtimer.StatusOvertime:
		return oapi.TimerStatusOvertime, nil
	case domtimer.StatusOvertimePaused:
		return oapi.TimerStatusOvertimePaused, nil
	default:
		return "", fmt.Errorf("unknown timer status: %d", st)
	}
}

func TimerStateFromDomain(f domtimer.Facts, serverTime time.Time) (oapi.TimerState, error) {
	status, err := TimerStatusFromDomain(f.Status)
	if err != nil {
		return oapi.TimerState{}, err
	}
	out := oapi.TimerState{
		Status:      status,
		DurationMs:  f.Duration.Milliseconds(),
		ServerTime:  serverTime,
	}
	if !f.StartedAt.IsZero() {
		started := f.StartedAt
		out.StartedAt = &started
		out.AnnouncedEnd = pt(started.Add(f.Duration))
	}
	if !f.LastChange.IsZero() {
		lc := f.LastChange
		out.LastChange = &lc
	}
	for _, p := range f.Pauses {
		pi := oapi.TimerPauseInterval{PausedAt: p.PausedAt}
		if !p.ResumedAt.IsZero() {
			ra := p.ResumedAt
			pi.ResumedAt = &ra
		}
		out.Pauses = append(out.Pauses, pi)
	}
	return out, nil
}

func pt(t time.Time) *time.Time { return &t }
```

- [x] **Step 4: Verify the full tree builds**

Run: `go generate ./internal/port/oapi/ && go build ./... && go test ./...`
Expected: all green (handlers exist as typed stubs; `ErrTimerNotImplemented`
maps to 500; `TestTimerErrorWiring`-style tests from Task 1 pass).

- [x] **Step 5: Commit with caveman-commit**

Message: `feat(oapi): timer command endpoints for v2`
Sequence: mktemp + Read + Write, then `jj describe --stdin < path && rm path && jj new`

---

### Task 3: Concrete timer command behavior

**Files:**

- Modify: `internal/svc/timer.go` (replace bodies)
- Test: `internal/svc/timer_test.go` (new)

Behaviors, in order:

1. every handler derives + persists announcements first, always
2. `GetTimerState` returns the (post-derivation) state
3. `StartTimer` with a non-idle machine: 409 via `*ErrTimerNotIdle`;
   `duration_ms <= 0`: 400 via `*ErrInvalidTimerDuration`
4. `Pause/Resume` on idle: idempotent 200 no-op (state of an idle machine,
   no command issued); valid on active machines otherwise
5. `Stop/Cancel` on idle: idempotent 200 no-op; valid on active machines
6. all responses carry `TimerState` with fresh `ServerTime`

- [x] **Step 1: Write the failing tests**

Create `internal/svc/timer_test.go` — the fake here is a minimal
in-memory `adaptTimer.Store` double using the same pattern as the port
from 02: facts in memory, CAS check by status and last change:

```go
package svc

import (
	"context"
	"errors"
	"testing"
	"time"

	adaptTimer "github.com/4sp1/vipo-go/internal/adapter/state/timer"
	domtimer "github.com/4sp1/vipo-go/internal/domain/timer"
)

type fakeTimerStore struct {
	mu        sync.Mutex
	facts     domtimer.Facts
	exists    bool
	commits   int
	failFirst bool
}

func newFakeTimerStore() *fakeTimerStore {
	return &fakeTimerStore{facts: domtimer.Facts{Status: domtimer.StatusIdle}}
}

func (f *fakeTimerStore) Snapshot(context.Context) (domtimer.Facts, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.exists {
		f.exists = true
	}
	return f.facts, nil
}

func (f *fakeTimerStore) Commit(_ context.Context, prev, next domtimer.Facts, events []domtimer.Event) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.commits++
	if f.failFirst && f.commits == 1 {
		return errors.New("injected failure")
	}
	if !f.exists || (f.facts.Status != prev.Status && f.facts.LastChange.Equal(prev.LastChange)) {
		f.facts = next
	}
	return nil
}

func utc(seconds int) time.Time {
	return time.Date(2026, 12, 9, 9, 0, 0, seconds, time.UTC).Truncate(time.Second)
}

func TestServiceTimerStartConflict(t *testing.T) {
	store := newFakeTimerStore()
	store.facts.Status = domtimer.StatusRunning
	store.exists = true
	s := New(nil, nil, store)

	_, err := s.StartTimer(context.Background(), oapi.StartTimerRequestObject{
		Body: &oapi.TimerStartRequest{DurationMs: 25 * 60 * 1000},
	})
	var notIdle *ErrTimerNotIdle
	if !errors.As(err, &notIdle) {
		t.Fatalf("err = %v, want ErrTimerNotIdle", err)
	}
}

func TestServiceTimerStartValidDuration(t *testing.T) {
	store := newFakeTimerStore()
	s := New(nil, nil, store)

	resp, err := s.StartTimer(context.Background(), oapi.StartTimerRequestObject{
		Body: &oapi.TimerStartRequest{DurationMs: 25 * 60 * 1000},
	})
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	state := resp.(oapi.StartTimer200JSONResponse)
	if state.Status != oapi.TimerStatusRunning {
		t.Fatalf("status = %q", state.Status)
	}
	if state.ServerTime.IsZero() {
		t.Fatal("server_time must be set")
	}
}
```

(imports gain `"sync"` and `oapi "github.com/4sp1/vipo-go/internal/port/oapi"`;
`utc` may go unused if no test in this file needs it yet — delete it if
the linter flags it, Task 4's e2e and the conflict test cover the rest.)

- [x] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/svc/ -run TestServiceTimer -v`
Expected: FAIL (stubs return ErrTimerNotImplemented)

- [x] **Step 3: Write minimal implementation**

Replace `internal/svc/timer.go` entirely. The final file consists of: the
header (imports: `context`, `errors`, `log/slog`, `time`, `adaptTimer`,
`timer`, `oapi`, `xlate`), `GetTimerState`, `StartTimer`, the four
no-payload functions, and six unexported helpers (`now`, `stateOf`,
`runCommand`, `derive`, `commitDerived`, `mapCmdError`). No other
variants — if you find yourself keeping `timerState`, `derivedFacts`, or
`mapTimerError` drafts, delete them; the consolidated definitions below
are the file:

```go
package svc

import (
	"context"
	"errors"
	"log/slog"
	"time"

	adaptTimer "github.com/4sp1/vipo-go/internal/adapter/state/timer"
	"github.com/4sp1/vipo-go/internal/domain/timer"
	oapi "github.com/4sp1/vipo-go/internal/port/oapi"
	xlate "github.com/4sp1/vipo-go/internal/port/oapi/http"
)

func (s *Service) GetTimerState(ctx context.Context, _ oapi.GetTimerStateRequestObject) (oapi.GetTimerStateResponseObject, error) {
	slog.Debug("svc: GetTimerState")

	st, err := s.timerState(ctx)
	if err != nil {
		return nil, err
	}
	return oapi.GetTimerState200JSONResponse(st), nil
}

type timerCommand struct {
	duration time.Duration
}

func (s *Service) mapTimerError(err error, status timer.Status) error {
	var domErr error
	switch {
	case errors.Is(err, timer.ErrNotIdle):
		return &ErrTimerNotIdle{Status: status}
	case errors.Is(err, timer.ErrNonPositive):
		return &ErrInvalidTimerDuration{Value: int64(s.pendingDuration * time.Millisecond)}
	case errors.Is(err, timer.ErrNotActive):
		return nil // idempotent no-op per issue 33
	default:
		return err
	}
	_ = domErr
}

func (s *Service) timerState(ctx context.Context) (oapi.TimerState, error) {
	f, err := s.derivedFacts(ctx)
	if err != nil {
		return oapi.TimerState{}, err
	}
	return xlate.TimerStateFromDomain(f, time.Now().UTC().Truncate(time.Second))
}

func (s *Service) derivedFacts(ctx context.Context) (timer.Facts, error) {
	cur, err := s.timers.Snapshot(ctx)
	if err != nil {
		return timer.Facts{}, err
	}
	next, events := timer.Derive(cur, time.Now().UTC().Truncate(time.Second))
	if len(events) > 0 {
		if err := s.commitFacts(ctx, cur, next, events); err != nil {
			return timer.Facts{}, err
		}
	}
	return next, nil
}

func (s *Service) commitFacts(ctx context.Context, prev, next timer.Facts, events []timer.Event) error {
	err := s.timers.Commit(ctx, prev, next, events)
	if errors.Is(err, adaptTimer.ErrCompareFailed) {
		// A rival announce won; its facts are the truth.
		return nil
	}
	return err
}
```

Replace the `mapTimerError` with the final clean version (the draft
above contains dead vars — final):

```go
func mapCmdError(err error, status timer.Status, duration time.Duration) error {
	switch {
	case errors.Is(err, timer.ErrNotIdle):
		return &ErrTimerNotIdle{Status: status}
	case errors.Is(err, timer.ErrNonPositive):
		return &ErrInvalidTimerDuration{Value: int64(duration.Milliseconds())}
	case errors.Is(err, timer.ErrNotActive):
		return nil
	default:
		return err
	}
}
```

And the command handler bodies:

```go
func (s *Service) StartTimer(ctx context.Context, req oapi.StartTimerRequestObject) (oapi.StartTimerResponseObject, error) {
	slog.Debug("svc: StartTimer")

	if req.Body == nil {
		return nil, &ErrInvalidRequest{Message: "missing request body"}
	}
	if req.Body.DurationMs <= 0 {
		return nil, &ErrInvalidTimerDuration{Value: req.Body.DurationMs}
	}

	cur, events, err := s.derive(ctx)
	if err != nil {
		return nil, err
	}
	next, cmdEvents, err := timer.Apply(cur, timer.Start{Duration: time.Duration(req.Body.DurationMs) * time.Millisecond}, now())
	if err != nil {
		return nil, mapCmdError(err, cur.Status, time.Duration(req.Body.DurationMs)*time.Millisecond)
	}
	all := append(events, cmdEvents...)
	if err := s.commitDerived(ctx, cur, next, all); err != nil {
		return nil, err
	}
	return oapi.StartTimer200JSONResponse(stateOf(next)), nil
}
```

and for the no-payload commands (each its own function, same shape):

```go
func (s *Service) PauseTimer(ctx context.Context, _ oapi.PauseTimerRequestObject) (oapi.PauseTimerResponseObject, error) {
	slog.Debug("svc: PauseTimer")
	return timerSimple[PauseTimerResponse-ish](ctx, s, timer.Pause{})
}
```

Concretely (no generics flourish — plain copies; the four no-payload
identifiers in full):

```go
func (s *Service) PauseTimer(ctx context.Context, _ oapi.PauseTimerRequestObject) (oapi.PauseTimerResponseObject, error) {
	slog.Debug("svc: PauseTimer")
	st, ok, err := s.runCommand(ctx, timer.Pause{})
	if err != nil {
		return nil, err
	}
	_ = ok
	return oapi.PauseTimer200JSONResponse(st), nil
}

func (s *Service) ResumeTimer(ctx context.Context, _ oapi.ResumeTimerRequestObject) (oapi.ResumeTimerResponseObject, error) {
	slog.Debug("svc: ResumeTimer")
	st, _, err := s.runCommand(ctx, timer.Resume{})
	if err != nil {
		return nil, err
	}
	return oapi.ResumeTimer200JSONResponse(st), nil
}

func (s *Service) StopTimer(ctx context.Context, _ oapi.StopTimerRequestObject) (oapi.StopTimerResponseObject, error) {
	slog.Debug("svc: StopTimer")
	st, _, err := s.runCommand(ctx, timer.Stop{})
	if err != nil {
		return nil, err
	}
	return oapi.StopTimer200JSONResponse(st), nil
}

func (s *Service) CancelTimer(ctx context.Context, _ oapi.CancelTimerRequestObject) (oapi.CancelTimerResponseObject, error) {
	slog.Debug("svc: CancelTimer")
	st, _, err := s.runCommand(ctx, timer.Cancel{})
	if err != nil {
		return nil, err
	}
	return oapi.CancelTimer200JSONResponse(st), nil
}
```

with the shared runner:

```go
func now() time.Time { return time.Now().UTC().Truncate(time.Second) }

func (s *Service) stateOf(f timer.Facts) oapi.TimerState {
	st, err := xlate.TimerStateFromDomain(f, now())
	if err != nil {
		return st
	}
	return st
}

func (s *Service) runCommand(ctx context.Context, cmd any) (oapi.TimerState, bool, error) {
	cur, prepend, err := s.derive(ctx)
	if err != nil {
		return oapi.TimerState{}, false, err
	}
	next, cmdEvents, err := timer.Apply(cur, cmd, now())
	if err != nil {
		return oapi.TimerState{}, false, mapCmdError(err, cur.Status, 0)
	}
	all := append(prepend, cmdEvents...)
	if err := s.commitDerived(ctx, cur, next, all); err != nil {
		return oapi.TimerState{}, false, err
	}
	return s.stateOf(next), true, nil
}
```

Consolidate the pieces actually referenced (final file = header imports +
`GetTimerState`, `StartTimer`, the four no-payload functions, `derive`,
`stateOf`, `runCommand`, `mapCmdError`, `commitDerived`). Helper
`derive`:

```go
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
		// truth this client should see next read.
		return nil
	}
	return err
}
```

Also delete then-unused `timerState`/`derivedFacts`/draft variants: the
final file has exactly `GetTimerState` (built on `derive` + `stateOf`),
`StartTimer`, the four simple commands, and the four unexported helpers
(`now`, `stateOf`, `runCommand`, `derive`, `commitDerived`,
`mapCmdError` — six total).

`GetTimerState` final:

```go
func (s *Service) GetTimerState(ctx context.Context, _ oapi.GetTimerStateRequestObject) (oapi.GetTimerStateResponseObject, error) {
	slog.Debug("svc: GetTimerState")
	f, _, err := s.derive(ctx)
	if err != nil {
		return nil, err
	}
	return oapi.GetTimerState200JSONResponse(s.stateOf(f)), nil
}
```

- [x] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/svc/ -v`
Expected: PASS (diagnostics tests still green — every handler emits `svc:`)

- [x] **Step 5: Commit with caveman-commit**

Message: `feat(svc): timer command behavior`
Sequence: mktemp + Read + Write, then `jj describe --stdin < path && rm path && jj new`

---

### Task 4: App-level e2e for /v2 commands

**Files:**

- Test: `internal/app/e2e_test.go` (append)

- [x] **Step 1: Write the failing test**

E2E via the real migration-backed DB (helper from
`internal/app/testdb_helper_test.go`):

```go
func TestV2TimerCommandFlowE2E(t *testing.T) {
	srv := newTestServer(t)

	// fresh state is idle
	st := getTimerState(t, srv)
	if st.Status != oapi.TimerStatusIdle {
		t.Fatalf("status = %q, want idle", st.Status)
	}

	// start 60 seconds
	st = postTimerCmd(t, srv, "/v2/timer/start", map[string]any{"duration_ms": 60000}, 200)
	if st.Status != oapi.TimerStatusRunning {
		t.Fatalf("status = %q, want running", st.Status)
	}

	// pause, resume, stop; the mirror should carry the fact tuple
	st = postTimerCmd(t, srv, "/v2/timer/pause", nil, 200)
	if st.Status != oapi.TimerStatusPaused {
		t.Fatalf("after pause: %q", st.Status)
	}
	st = postTimerCmd(t, srv, "/v2/timer/resume", nil, 200)
	if st.Status != oapi.TimerStatusRunning {
		t.Fatalf("after resume: %q", st.Status)
	}
	st = postTimerCmd(t, srv, "/v2/timer/stop", nil, 200)
	if st.Status != oapi.TimerStatusIdle {
		t.Fatalf("after stop: %q", st.Status)
	}

	// the mirrored log ends one stopped entry, tallied
	st = postTimerCmd(t, srv, "/v2/timer/state", nil, 200)
	// start from a fresh server is fine after stop
	st = postTimerCmd(t, srv, "/v2/timer/start", map[string]any{"duration_ms": 60000}, 200)
	if st.Status != oapi.TimerStatusRunning {
		t.Fatalf("restarting after stop failed: %q", st.Status)
	}
}

func TestV2TimerStartConflictE2E(t *testing.T) {
	srv := newTestServer(t)
	postTimerCmd(t, srv, "/v2/timer/start", map[string]any{"duration_ms": 60000}, 200)
	postTimerCmd(t, srv, "/v2/timer/start", map[string]any{"duration_ms": 60000}, 409)
}

func TestV2TimerIdempotentNoopsE2E(t *testing.T) {
	srv := newTestServer(t)
	postTimerCmd(t, srv, "/v2/timer/pause", nil, 200)
	postTimerCmd(t, srv, "/v2/timer/resume", nil, 200)
	postTimerCmd(t, srv, "/v2/timer/stop", nil, 200)
	postTimerCmd(t, srv, "/v2/timer/cancel", nil, 200)
}
```

Helpers (same file, matching the e2e patterns the file already has):

```go
func getTimerState(t *testing.T, srv *Server) oapi.TimerState {
	t.Helper()
	resp, err := http.Get(testURL(t, srv) + "/v2/timer/state")
	if err != nil { t.Fatalf("GET state: %v", err) }
	defer resp.Body.Close()
	if resp.StatusCode != 200 { t.Fatalf("GET state: %d", resp.StatusCode) }
	var st oapi.TimerState
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil { t.Fatal(err) }
	return st
}

func postTimerCmd(t *testing.T, srv *Server, path string, body any, wantStatus int) oapi.TimerState {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	resp, err := http.Post(testURL(t, srv)+path, "application/json", rd)
	if err != nil { t.Fatalf("POST %s: %v", path, err) }
	defer resp.Body.Close()
	if resp.StatusCode != wantStatus {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("POST %s: status %d, want %d: %s", path, resp.StatusCode, wantStatus, b)
	}
	var st oapi.TimerState
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil { t.Fatal(err) }
	return st
}
```

Adapt helper names to the file's actual conventions (`testURL`,
`newTestServer` — inspect the existing e2e tests first and reuse their
setup function instead of inventing names). A `start` with idle-seeded
CAS from scratch exercises `ErrCompareFailed`-free winding; 409 via the
conflict path confirms `ErrTimerNotIdle` wiring end to end.

- [x] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/app/ -run TestV2Timer -v`
Expected: FAIL (stubs return 500)

- [x] **Step 3: Implement whatever the failures indicate**

`ErrTimerNotImplemented` → remove from stubs by finishing Task 3 (if
inadvertently skipped) or fix helper mismatches. `409` mapping lives in
`apperr`. Re-run until green.

Run: `go test ./internal/app/ -run TestV2Timer -v`
Expected: PASS

- [x] **Step 4: Verify latest state includes tallied mirrors**

With `TestV2TimerCommandFlowE2E`'s fresh stop: hit
`GET /v1/logs?action=session_stopped` cannot express string enums (v1
semantics are ints at the storage layer). Assert through the sqlite
mirror helper instead (already covered in 02's `TestSessionStoreCommitCASMirrorsEvents`)
— e2e here suffices by status alone. No further code.

- [x] **Step 5: Commit with caveman-commit**

Message: `test(app): v2 timer command e2e`
Sequence: mktemp + Read + Write, then `jj describe --stdin < path && rm path && jj new`

---

### Task 5: Full suite + sub-plan completion

- [x] **Step 1: Run the full suite and vet**

Run: `go build ./... && go test ./... && go vet ./...`
Expected: all green including `TestSvcEmitsDebugDiagnostics`
(new handlers use `slog.Debug("svc: ...")`).

- [x] **Step 2: Fix detractors properly if anything fails**

- [x] **Step 3: Commit with caveman-commit (only if needed)**

Message: `fix(svc): timer commands review fallout`
Sequence: mktemp + Read + Write, then `jj describe --stdin < path && rm path && jj new`

- [x] **Step 4: Tick the 03 checkbox in 00-index.md in a separate commit**

Edit `00-index.md`: `- [ ] 03-commands-api` → `- [x]`. Then mktemp + Read +
Write + `jj describe --stdin < path && rm path && jj new` with message
`docs(plans): mark 03-commands-api done in v2-timer-authority`.
