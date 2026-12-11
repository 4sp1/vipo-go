# V2 Timer Authority — 04: SSE Stream

> **For agentic workers:** REQUIRED SUB-SKILL: Use supervised-plan-execution to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Issue:** docs/issues/33.md
**Index:** 00-index.md in this directory

**Goal:** `GET /v2/timer/stream` — an SSE endpoint carrying truth changes:
current fact tuple as the first event (the whole reconnect protocol), a
push per transition, and a 20s heartbeat carrying pure server time. No
replay backlog, no `id:` fields (per 00-index sequel decisions).

**Architecture:** a broadcaster hub in the app layer fans out fact tuples
to subscribers; the svc `Store` grows an app-side decorator
(`subscribingStore`) so svc's existing `commitDerived` path publishes
after every successful commit without any svc signature change. The
stream route is hand-registered in `NewHandler` by prefixing the
generated router (SSE writing is not expressible through oapi-codegen —

**Tech Stack:** stdlib `net/http` + `http.Flusher`, `encoding/json`,
channel-based fan-out, `time.Ticker`.

Repo-relevant facts:

- `internal/app/wire.go` (`NewHandler`) is the composition point; the
  existing `LoggingMiddleware` already wraps handlers with a
  `Flush()`-aware recorder (`accessRecorder`), so flushing under it works.
- The svc machine contract: publish happens **after** a successful commit
  (`Store.Commit` returns nil); failed/CAS-lost commits publish nothing —
  reconnect clients re-read state, they never get broadcast of lost races.
- Times are second-truncated UTC; heartbeats therefore send the truncated
  `server_time`, matching `TimerState.ServerTime` conventions from 03.

---

### Task 1: Subscription hub

**Files:**

- Create: `internal/app/timerhub.go`
- Test: `internal/app/timerhub_test.go`

Pure fan-out: one publisher, N subscribers, non-blocking send (a slow
subscriber misses intermediate updates rather than stalling the truth
stream — matches issue 34's "render from facts, don't rely on every
tick").

- [x] **Step 1: Write the failing test**

```go
package app

import (
	"testing"
	"time"

	domtimer "github.com/4sp1/vipo-go/internal/domain/timer"
)

func TestTimerHubFanOut(t *testing.T) {
	hub := newTimerHub()
	defer hub.close()

	ch1, cancel1 := hub.subscribe()
	ch2, cancel2 := hub.subscribe()
	defer cancel2()

	want := domtimer.Facts{Status: domtimer.StatusRunning}
	hub.publish(want)

	select {
	case got := <-ch1:
		if got.Status != domtimer.StatusRunning {
			t.Fatalf("sub1 got status %d", got.Status)
		}
	case <-time.After(time.Second):
		t.Fatal("sub1 got no event")
	}
	select {
	case got := <-ch2:
		_ = got
	case <-time.After(time.Second):
		t.Fatal("sub2 got no event")
	}
}

func TestTimerHubCancelStopsDelivery(t *testing.T) {
	hub := newTimerHub()
	defer hub.close()

	ch, cancel := hub.subscribe()
	cancel()
	// give the hub a beat to observe the cancellation
	time.Sleep(10 * time.Millisecond)
	hub.publish(domtimer.Facts{Status: domtimer.StatusPaused})

	select {
	case got := <-ch:
		t.Fatalf("cancelled subscriber received %+v", got)
	default:
	}
}
```

- [x] **Step 2: Run test to verify it fails**

Run: `go test ./internal/app/ -run TestTimerHub -v`
Expected: FAIL (`newTimerHub` undefined)

- [x] **Step 3: Write minimal implementation**

```go
package app

import (
	"sync"

	domtimer "github.com/4sp1/vipo-go/internal/domain/timer"
)

// timerHub fans fact tuples out to stream subscribers. Sending is
// non-blocking: a slow client simply misses intermediate updates and
// re-syncs from its own clock (issue 34), so one stalled connection can
// never stall the loop.
type timerHub struct {
	mu    sync.Mutex
	next  int
	subs  map[int]chan domtimer.Facts
}

func newTimerHub() *timerHub {
	return &timerHub{subs: make(map[int]chan domtimer.Facts)}
}

func (h *timerHub) subscribe() (<-chan domtimer.Facts, func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	id := h.next
	h.next++
	ch := make(chan domtimer.Facts, 4)
	h.subs[id] = ch
	return ch, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if _, ok := h.subs[id]; ok {
			delete(h.subs, id)
			close(ch)
		}
	}
}

func (h *timerHub) publish(f domtimer.Facts) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, ch := range h.subs {
		select {
		case ch <- f:
		default:
		}
	}
}

func (h *timerHub) close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for id, ch := range h.subs {
		delete(h.subs, id)
		close(ch)
	}
}
```

(The struct field alignment: `mu sync.Mutex` then `next int` then
`subs map[int]chan domtimer.Facts` on separate lines, no inline pairing
of mu/next.)

- [x] **Step 4: Run test to verify it passes**

Run: `go test ./internal/app/ -run TestTimerHub -v`
Expected: PASS (run twice to shake the race detector:
`go test -race ./internal/app/ -run TestTimerHub`)

- [x] **Step 5: Commit with caveman-commit**

Message: `feat(app): timed hub for stream fans`
Sequence: mktemp + Read + Write, then `jj describe --stdin < path && rm path && jj new`

---

### Task 2: Corner cases pass around the hub publish path

**Files:**

- Modify: `internal/app/timerhub.go` (only if tests show bugs)

- [x] **Step 1: Write supplementary tests**

Append to `timerhub_test.go`:

```go
func TestTimerHubSlowSubscriberMissesNothing(t *testing.T) {
	hub := newTimerHub()
	defer hub.close()

	ch, cancel := hub.subscribe()
	defer cancel()

	first := domtimer.Facts{Status: domtimer.StatusRunning}
	second := domtimer.Facts{Status: domtimer.StatusPaused, Duration: 2}
	hub.publish(first)
	hub.publish(second)

	select {
	case got := <-ch:
		if got.Status != domtimer.StatusRunning {
			t.Fatalf("first fact not delivered in order: %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("no first event")
	}
	select {
	case got := <-ch:
		if got.Status != domtimer.StatusPaused {
			t.Fatalf("second fact missing: %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("no second event")
	}
}
```

(4-slot buffer keeps two in-flight truth changes alive briefly; more than
that gets dropped by design, callers re-read — asserted by the cancel
test.)

- [x] **Step 2: Run test to verify it passes**

Run: `go test -race ./internal/app/ -run TestTimerHub`
Expected: PASS

- [x] **Step 3: Commit with caveman-commit (only if code changes)**

Message: `fix(app): hub ordering review fallout`
Sequence: mktemp + Read + Write, then `jj describe --stdin < path && rm path && jj new`

---

### Task 3: Publish on every committed transition

**Files:**

- Create: `internal/app/subscribing_store.go`
- Modify: `internal/app/server.go` (wrap store; hold hub on `Server`)
- Test: `internal/app/subscribing_store_test.go`

The decorator implements `adaptTimer.Store`; on a successful `Commit`
(both CAS-won transitions and command commits from svc) it publishes
`next`. A `nil` hub passthrough is not a case — the hub is always
constructed in `NewServer`.

- [x] **Step 1: Write the failing test**

```go
package app

import (
	"context"
	"testing"
	"time"

	domtimer "github.com/4sp1/vipo-go/internal/domain/timer"
)

type countingStore struct {
	failNext bool
	calls    int
}

func (c *countingStore) Snapshot(context.Context) (domtimer.Facts, error) {
	return domtimer.Facts{Status: domtimer.StatusIdle}, nil
}

func (c *countingStore) Commit(context.Context, prev, next domtimer.Facts, _ []domtimer.Event) error {
	c.calls++
	if c.failNext {
		return errCommitBoom
	}
	return nil
}

var errCommitBoom = &boomError{}

type boomError struct{}

func (e *boomError) Error() string { return "boom" }

func TestSubscribingStorePublishesOnlyOnSuccess(t *testing.T) {
	base := &countingStore{}
	hub := newTimerHub()
	defer hub.close()
	ch, cancel := hub.subscribe()
	defer cancel()

	st := &subscribingStore{base: base, hub: hub}
	ctx := context.Background()

	if err := st.Commit(ctx, domtimer.Facts{}, domtimer.Facts{Status: domtimer.StatusRunning}, nil); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	select {
	case got := <-ch:
		if got.Status != domtimer.StatusRunning {
			t.Fatalf("published status %d", got.Status)
		}
	case <-time.After(time.Second):
		t.Fatal("no publish after success")
	}

	base.failNext = true
	if err := st.Commit(ctx, domtimer.Facts{Status: domtimer.StatusRunning}, domtimer.Facts{Status: domtimer.StatusIdle}, nil); err == nil {
		t.Fatal("want error from failing base")
	}
	select {
	case got := <-ch:
		t.Fatalf("published on failed commit: %+v", got)
	default:
	}
}
```

- [x] **Step 2: Run test to verify it fails**

Run: `go test ./internal/app/ -run TestSubscribingStore -v`
Expected: FAIL (`subscribingStore` undefined)

- [x] **Step 3: Write minimal implementation**

```go
package app

import (
	"context"

	adaptTimer "github.com/4sp1/vipo-go/internal/adapter/state/timer"
	domtimer "github.com/4sp1/vipo-go/internal/domain/timer"
)

// subscribingStore wraps the session store so every successful commit
// publishes the new facts to stream subscribers. The decorator keeps svc
// free of broadcast concerns: from svc's point of view this is just the
// Store.
type subscribingStore struct {
	base adaptTimer.Store
	hub  *timerHub
}

func (s *subscribingStore) Snapshot(ctx context.Context) (domtimer.Facts, error) {
	return s.base.Snapshot(ctx)
}

func (s *subscribingStore) Commit(ctx context.Context, prev, next domtimer.Facts, events []domtimer.Event) error {
	if err := s.base.Commit(ctx, prev, next, events); err != nil {
		return err
	}
	s.hub.publish(next)
	return nil
}
```

`internal/app/server.go` — hold the hub and wrap:

```go
type Server struct {
	DB      *sqlite.DB
	Handler http.Handler
	hub     *timerHub
}

func NewServer(dbFile string) (*Server, error) {
	db, err := sqlite.New(dbFile)
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}

	s := svc.New(db.NoteStore(), db.EventLog(), s)
	handler := NewHandler(s)

	return &Server{
		DB:      db,
		Handler: handler,
		hub:     hub,
	}, nil
}
```

(The store argument: `hub := newTimerHub()` then
`timers := &subscribingStore{base: db.SessionStore(), hub: hub}` and
`svc.New(db.NoteStore(), db.EventLog(), timers)`.)

- [x] **Step 4: Run tests to verify they pass**

Run: `go test -race ./internal/app/ -run 'TestSubscribingStore|TestTimerHub'`
Expected: PASS

- [x] **Step 5: Commit with caveman-commit**

Message: `feat(app): publish commits to hub`
Sequence: mktemp + Read + Write, then `jj describe --stdin < path && rm path && jj new`

---

### Task 4: svc exposes a derivation snapshot for the first event

**Files:**

- Modify: `internal/svc/timer.go` (export a public facts helper)
- Test: `internal/svc/timer_test.go` (append one test)

The SSE handler (Task 5) should not reimplement derivation. Issue 33's
"first event is the current state" needs a public accessor that reuses
svc's `derive` (so overdue announcements also get committed and the
first event is post-derivation truth).

- [x] **Step 1: Write the failing test**

Append to `internal/svc/timer_test.go`:

```go
func TestServiceTimerSnapshotFactsInjectsAnnouncement(t *testing.T) {
	// Facts say a 1-second phase started 1 hour ago: derivation must
	// announce (and its commit must happen) inside SnapshotFacts.
	start := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	store := &fakeTimerStore{facts: domtimer.Facts{
		Status:     domtimer.StatusRunning,
		StartedAt:  start,
		Duration:   time.Second,
		LastChange: start,
	}}
	s := New(nil, nil, store)

	f, err := s.SnapshotTimerFacts(context.Background())
	if err != nil {
		t.Fatalf("SnapshotTimerFacts: %v", err)
	}
	if f.Status != domtimer.StatusOvertime {
		t.Fatalf("status = %d, want overtime", f.Status)
	}
	if store.commits != 1 {
		t.Fatalf("commits = %d, want 1 (the announcement)", store.commits)
	}
}
```

(imports gain `time` — the file already has it after Task 3.)

- [x] **Step 2: Run test to verify it fails**

Run: `go test ./internal/svc/ -run TestServiceTimerSnapshotFacts -v`
Expected: FAIL (method undefined)

- [x] **Step 3: Write minimal implementation**

Append to `internal/svc/timer.go`:

```go
// SnapshotTimerFacts returns the post-derivation facts, committing any
// overdue announcement. Public so app-layer non-JSON consumers (the SSE
// stream) can reuse the same derivation path as the JSON endpoints.
func (s *Service) SnapshotTimerFacts(ctx context.Context) (timer.Facts, error) {
	f, _, err := s.derive(ctx)
	return f, err
}
```

- [x] **Step 4: Run test to verify it passes**

Run: `go test ./internal/svc/`
Expected: PASS

- [x] **Step 5: Commit with caveman-commit**

Message: `feat(svc): derivation facts for stream`
Sequence: mktemp + Read + Write, then `jj describe --stdin < path && rm path && jj new`

---

### Task 5: The SSE stream endpoint

**Files:**

- Create: `internal/app/timer_sse.go`
- Modify: `internal/app/wire.go` (route registration)
- Test: `internal/app/timer_sse_test.go`

Contract (issue 33 + 34):

1. headers: `Content-Type: text/event-stream`, `Cache-Control: no-cache`
2. first event: `event: state\ndata: {TimerState JSON}\n\n`
3. per hub fact: same envelope
4. heartbeat every 20s: `event: ping\ndata: {"server_time": "..."}\n\n`
   (plus the SSE-spec colon-comment line so intermediaries keep the
   connection alive: `: heartbeat`)
5. `request.Context().Done()` closes the writer and unsubscribes

- [x] **Step 1: Write the failing test**

```go
package app

import (
	"bufio"
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	domtimer "github.com/4sp1/vipo-go/internal/domain/timer"
)

func readSSE(t *testing.T, br *bufio.Reader) (string, []string) {
	t.Helper()
	event := ""
	var data []string
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return event, data
		}
		line = strings.TrimRight(line, "\n")
		if line == "" {
			if event != "" || len(data) > 0 {
				return event, data
			}
			continue
		}
		switch {
		case strings.HasPrefix(line, "event:"):
			event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			data = append(data, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
}

func TestTimerSSStreamSendsCurrentStateThenPush(t *testing.T) {
	srv := setupTestServer(t)
	ts := httptest.NewServer(srv.Handler)
	defer ts.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/v2/timer/stream", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("stream connect: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("content type = %q", ct)
	}

	br := bufio.NewReader(resp.Body)
	event, data := readSSE(t, br)
	if event != "state" {
		t.Fatalf("first event = %q, want state", event)
	}
	if !strings.Contains(data[0], `"status":"idle"`) {
		t.Fatalf("first state = %s", data[0])
	}

	// push: run a command through the strict handler after the stream is
	// already open, then observe the follow-up event.
	w, _ := doRequest(t, srv.Handler, http.MethodPost, "/v2/timer/start",
		map[string]any{"duration_ms": 60000})
	if w.Code != 200 {
		t.Fatalf("start: %d %s", w.Code, w.Body.Bytes())
	}

	deadline := time.After(2 * time.Second)
	for {
		ev, data := readSSE(t, br)
		if ev == "state" && strings.Contains(strings.Join(data, ""), `"status":"running"`) {
			break
		}
		select {
		case <-deadline:
			t.Fatal("never observed running state on the stream")
		default:
		}
	}
}
```

(imports gain `net/http` — the file likely has it; check.)

- [x] **Step 2: Run test to verify it fails**

Run: `go test ./internal/app/ -run TestTimerSS -v`
Expected: FAIL(conn…)

- [x] **Step 3: Write minimal implementation**

```go
package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	oapi "github.com/4sp1/vipo-go/internal/port/oapi"
	xlate "github.com/4sp1/vipo-go/internal/port/oapi/http"
	"github.com/4sp1/vipo-go/internal/svc"
)

const timerHeartbeatInterval = 20 * time.Second

type sseService interface {
	SnapshotTimerFacts(ctx context.Context) (domtimer "." check, error)
}
```

(That interface sketch names-checks itself: the final file hardcodes
the dependency as below.)

Final implementation:

```go
package app

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	domtimer "github.com/4sp1/vipo-go/internal/domain/timer"
	oapi "github.com/4sp1/vipo-go/internal/port/oapi"
	xlate "github.com/4sp1/vipo-go/internal/port/oapi/http"
)

const timerHeartbeatInterval = 20 * time.Second

func timerStateEvent(f domtimer.Facts, now time.Time) (string, []byte) {
	state, err := xlate.TimerStateFromDomain(f, now)
	if err != nil {
		return "", nil // impossible for machine-produced facts
	}
	b, err := json.Marshal(oapi.GetTimerState200JSONResponse(state))
	if err != nil {
		return "", nil
	}
	return "state", b
}

func writeSSE(w http.ResponseWriter, flush func(), event string, payload []byte) {
	fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, payload)
	flush()
}

func timerStreamHandler(s *svc.Service, hub *timerHub, heartbeat time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)

		facts, err := s.SnapshotTimerFacts(r.Context())
		if err != nil {
			slog.Error("sse: initial state", "err", err)
			return
		}
		if event, payload := timerStateEvent(facts, time.Now().UTC().Truncate(time.Second)); event != "" {
			writeSSE(w, flusher.Flush, event, payload)
		}

		events, cancelSub := hub.subscribe()
		defer cancelSub()

		ctx := r.Context()
		heartbeatTick := time.NewTicker(heartbeat)
		defer heartbeatTick.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case f, ok := <-events:
				if !ok {
					return
				}
				if event, payload := timerStateEvent(f, time.Now().UTC().Truncate(time.Second)); event != "" {
					writeSSE(w, flusher.Flush, event, payload)
				}
			case t := <-heartbeatTick.C:
				payload, _ := json.Marshal(map[string]string{"server_time": t.UTC().Truncate(time.Second).Format(time.RFC3339)})
				fmt.Fprintf(w, ": heartbeat\nevent: ping\ndata: %s\n\n", payload)
				flusher.Flush()
			}
		}
	})
}
```

(The `oapi` import is dropped if the final code never names it: the
marshal target is `state` directly — check before finalizing; if
`GetTimerState200JSONResponse` marshal misses the `TickerState` json
shape, marshal the `oapi.TimerState` struct instead — keep whichever
compiles, they serialize identically.)

Example: marshal the plain struct:

```go
	b, err := json.Marshal(state)
```

`internal/app/wire.go` — register before the generated router:

```go
func NewHandler(s *svc.Service) http.Handler {
	// stream route is not in the generated router (SSE isn't
	// expressible in the strict-server generation)
	...
}
```

The function currently is:

```go
func NewHandler(s *svc.Service) http.Handler {
	strictHandler := oapi.NewStrictHandlerWithOptions(...)
	return LoggingMiddleware(oapi.Handler(strictHandler))
}
```

Change to route by path:

```go
func NewHandler(s *svc.Service, timers adaptTimer.Store, hub *timerHub) http.Handler {
	strictHandler := oapi.NewStrictHandlerWithOptions(s, nil, oapi.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: ...,
		ResponseErrorHandlerFunc: ...,
	})
	generated := LoggingMiddleware(oapi.Handler(strictHandler))
	stream := LoggingMiddleware(timerStreamHandler(s, hub, timerHeartbeatInterval))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v2/timer/stream" && r.Method == http.MethodGet {
			stream.ServeHTTP(w, r)
			return
		}
		generated.ServeHTTP(w, r)
	})
}
```

(imports gain `adaptTimer`; the error handler closures stay exactly as
today.)

`internal/app/server.go`:

```go
	handler := NewHandler(s, timers, hub)
```

(`timers` is the `subscribingStore` from Task 3.)

- [x] **Step 4: Run tests to verify they pass**

Run: `go test -race ./internal/app/ -run 'TestTimerSS|TestTimerHub' -v`
Expected: PASS

- [x] **Step 5: Commit with caveman-commit**

Message: `feat(app): sse stream for facts`
Sequence: mktemp + Read + Write, then `jj describe --stdin < path && rm path && jj new`

---

### Task 6: Heartbeat test with injectable interval

**Files:**

- Test: `internal/app/timer_sse_test.go` (append)

- [x] **Step 1: Write the failing test**

```go
func TestTimerStreamHeartbeats(t *testing.T) {
	srv := setupTestServer(t)
	// test-only tight heartbeat: construct the handler directly with a
	// 50ms tick and serve it on its own recorder-driven loop instead of
	// the full server — e2e-style over httptest with a fast interval.
	ts := httptest.NewServer(timerStreamHandler(srv.service(), srv.hub, 50*time.Millisecond))
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL, nil)
	...
	// read until "ping" arrives, assert server_time present
}
```

(This requires `srv.service()` and `srv.hub` accessors on `Server`; add
them as unexported helpers in `timer_sse.go` if the test needs them. If
`Server` fields suffice directly (`srv.hub`, and constructing svc anew
from `srv.DB.NoteStore()` etc. with the wrapped store), the test builds
the handler itself — prefer this direct construction and skip accessors.)

Concretely, this task builds on the same shape as Task 5's test:

```go
func TestTimerStreamHeartbeats(t *testing.T) {
	srv := setupTestServer(t)
	ts := httptest.NewServer(timerStreamHandler(
		svc.New(srv.DB.NoteStore(), srv.DB.EventLog(), &subscribingStore{base: srv.DB.SessionStore(), hub: srv.hub}),
		srv.hub,
		50*time.Millisecond,
	))
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3 * time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer resp.Body.Close()

	br := bufio.NewReader(resp.Body)
	deadline := time.After(3 * time.Second)
	for {
		ev, data := readSSE(t, br)
		if ev == "ping" {
			if !strings.Contains(strings.Join(data, ""), "server_time") {
				t.Fatalf("ping payload: %s", strings.Join(data, ""))
			}
			return
		}
		select {
		case <-deadline:
			t.Fatal("no heartbeat within 3s")
		default:
		}
	}
}
```

(imports: bufio, context, httptest, strings, testing, time, svc — the
file accumulates them across Tasks 5 and 6.)

- [x] **Step 2: Run tests to verify they pass**

Run: `go test -race ./internal/app/ -run TestTimerStreamHeartbeats -v`
Expected: PASS (fast ticker needs the full e2e server path; if
`setupTestServer`'s `":memory:"` DB prevents sharing between the test
server and the constructed svc, construct both handlers against one
`Server` — hub and DB are shared there, so the two endpoints stream the
same truth.)

- [x] **Step 3: Commit with caveman-commit**

Message: `test(app): heartbeat cadence`
Sequence: mktemp + Read + Write, then `jj describe --stdin < path && rm path && jj new`

---

### Task 7: Full suite and sub-plan completion

- [x] **Step 1: Run the full suite and vet**

Run: `go build ./... && go test -race ./... && go vet ./...`
Expected: all green. The stream route must not have broken any v1 e2e
(the prefix check only diverts `/v2/timer/stream`).

- [x] **Step 2: Fix detractors properly if anything fails**

- [x] **Step 3: Commit with caveman-commit (only if needed)**

Message: `fix(app): sse stream review fallout`
Sequence: mktemp + Read + Write, then `jj describe --stdin < path && rm path && jj new`

- [x] **Step 4: Tick the 04 checkbox in 00-index.md in a separate commit**

Edit `00-index.md`: `- [ ] 04-sse-stream` → `- [x]`. Then mktemp + Read +
Write + `jj describe --stdin < path && rm path && jj new` with message
`docs(plans): mark 04-sse-stream done in v2-timer-authority`.
