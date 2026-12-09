# V2 Timer Authority — 02: Persistence

> **For agentic workers:** REQUIRED SUB-SKILL: Use supervised-plan-execution to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Issue:** docs/issues/33.md
**Index:** 00-index.md in this directory

**Goal:** persist the timer fact tuple from 01 in a single-row `sessions`
table, grow the log `Action` enum, and implement a `SessionStore` whose
compare-and-swap commit mirrors every truth change into `log_entries`
inside one transaction.

**Architecture:** the port lives in `internal/adapter/state/timer` (same
shape as `note.Store`), implemented in `internal/port/state/sqlite`. The
CAS key is the previous facts' status plus last-change; two callers
deriving the same overdue session get one winner and one
`ErrCompareFailed`, which the caller resolves by re-reading (it will see
the winner's facts — Domain `Derive` emits nothing new). Mirrors and the
sessions update share one SQL transaction so log and facts can't diverge.

**Tech Stack:** `glebarez/go-sqlite` (existing driver), goose v3 annotated
SQL files in `migrations/` (embedded), stdlib `database/sql`.

Repo-relevant facts the implementer must know:

- Times are stored as **Unix seconds** (`INTEGER`) — the domain payloads
  from sub-plan 01 carry whole-second times by contract (issue 34,
  "seconds resolution everywhere"), so no precision is lost. Durations
  are stored as **milliseconds**.
- Stores emit `slog.Debug("sqlite: <method>", ...)` diagnostics; the
  `internal/app` diagnostics tests fail if a new store method forgets.
- `*DB` exposes stores through accessors (`NoteStore()`, `EventLog()`);
  migrations run through the existing `DB.Migrate(ctx)` at startup.

---

### Task 1: Grow the log Action enum and its storage converter

**Files:**

- Modify: `internal/domain/state/log/entry.go`
- Modify: `internal/port/state/sqlite/converters.go`
- Test: `internal/port/state/sqlite/converters_test.go`

Six new contiguous values starting past any legacy DB content
(existing iota 0..6; raw 7 recorded the removed `new_note` action in
older files, so the v2 range starts at 16). The converter is the storage
boundary: unknown integers keep failing loudly, and the new values must
be accepted.

- [ ] **Step 1: Write the failing test**

Append to `internal/port/state/sqlite/converters_test.go` (add a new test
function next to the existing table tests; do not mutate them):

```go
func TestLogActionFromStorageSessionActions(t *testing.T) {
	cases := []struct {
		raw  int64
		want log.Action
	}{
		{16, log.ActionSessionStarted},
		{17, log.ActionSessionPaused},
		{18, log.ActionSessionResumed},
		{19, log.ActionSessionStopped},
		{20, log.ActionSessionCancelled},
		{21, log.ActionSessionAnnounced},
	}
	for _, tc := range cases {
		got, err := LogActionFromStorage(tc.raw)
		if err != nil {
			t.Errorf("raw %d: err = %v", tc.raw, err)
			continue
		}
		if got != tc.want {
			t.Errorf("raw %d: got %d, want %d", tc.raw, got, tc.want)
		}
	}
	if _, err := LogActionFromStorage(13); err == nil {
		t.Error("13 must stay rejected")
	}
	if _, err := LogActionFromStorage(22); err == nil {
		t.Error("22 must stay rejected")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/port/state/sqlite/ -run TestLogActionFromStorageSessionActions`
Expected: FAIL (constants undefined)

- [ ] **Step 3: Write minimal implementation**

In `internal/domain/state/log/entry.go`, keep the existing const block
untouched and append a second one:

```go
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
```

In `internal/port/state/sqlite/converters.go`, extend
`LogActionFromStorage`'s switch before `default:`:

```go
	case log.ActionSessionStarted:
		return log.ActionSessionStarted, nil
	case log.ActionSessionPaused:
		return log.ActionSessionPaused, nil
	case log.ActionSessionResumed:
		return log.ActionSessionResumed, nil
	case log.ActionSessionStopped:
		return log.ActionSessionStopped, nil
	case log.ActionSessionCancelled:
		return log.ActionSessionCancelled, nil
	case log.ActionSessionAnnounced:
		return log.ActionSessionAnnounced, nil
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/port/state/sqlite/ ./internal/domain/state/log/ ./internal/svc/`
Expected: PASS (enum only grows, existing consumers unaffected)

- [ ] **Step 5: Commit with caveman-commit**

Message: `feat(domain): session action enum for v2`
Sequence: mktemp + Read + Write, then
`jj describe --stdin < "<mktemp path>" && rm "<mktemp path>" && jj new`

---

### Task 2: sessions table migration

**Files:**

- Create: `migrations/20261209120000_create_sessions.sql`
- Test: `internal/port/state/sqlite/db_test.go` (add a new test)

One row enforced by `CHECK (id = 1)`, pre-seeded so the first `start`
sees idle facts instead of a missing row. `pauses` is JSON; it keeps the
row shape aligned with `timer.Facts` without a second table.

- [ ] **Step 1: Write the failing test**

Append to `internal/port/state/sqlite/db_test.go` (the file already holds
temp-file open patterns; add this standalone test — it exercises the real
`Migrate`, which the hand-rolled test tables don't):

```go
func TestMigrateCreatesPreseededSessionsRow(t *testing.T) {
	db, err := New(t.TempDir() + "/migrate.db")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer db.Close()
	if err := db.Migrate(context.Background()); err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	var id, status int
	var duration int64
	var pauses string
	err = db.db.QueryRow(
		"SELECT id, status, duration_ms, pauses FROM sessions WHERE id = 1",
	).Scan(&id, &status, &duration, &pauses)
	if err != nil {
		t.Fatalf("query sessions row: %v", err)
	}
	if id != 1 || status != 0 || duration != 0 || pauses != "[]" {
		t.Fatalf("seed = (%d %d %d %q), want (1 0 0 [])", id, status, duration, pauses)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/port/state/sqlite/ -run TestMigrateCreatesPreseededSessionsRow`
Expected: FAIL (no sessions table)

- [ ] **Step 3: Write minimal implementation**

Create `migrations/20261209120000_create_sessions.sql`:

```sql
-- +goose Up
CREATE TABLE sessions (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    status INTEGER NOT NULL DEFAULT 0,
    started_at INTEGER,
    duration_ms INTEGER NOT NULL DEFAULT 0,
    pauses TEXT NOT NULL DEFAULT '[]',
    last_change INTEGER
);
INSERT INTO sessions (id) VALUES (1);

-- +goose Down
DROP TABLE sessions;
```

`migrations/embed.go` uses `//go:embed *.sql`, so no code change is
needed; the existing `DB.Migrate` runs it.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/port/state/sqlite/`
Expected: PASS (including the existing migration tests)

- [ ] **Step 5: Commit with caveman-commit**

Message: `feat(migrations): single-row sessions table`
Sequence: mktemp + Read + Write, then `jj describe --stdin < path && rm path && jj new`

---

### Task 3: SessionStore port

**Files:**

- Create: `internal/adapter/state/timer/store.go`

Interface-only task, mirroring the shape of
`internal/adapter/state/note/store.go`. The domain package for the
machine from 01 is `internal/domain/timer` (not under `state/`).

- [ ] **Step 1: Write the implementation**

```go
package timer

import (
	"context"
	"errors"

	domtimer "github.com/4sp1/vipo-go/internal/domain/timer"
)

// Store is the port for the single-row sessions table. Snapshot returns
// the current facts (ErrNotFound when the row is missing). Commit CASes
// the row: the update matches only on the previous facts' status and
// last change; a stale commit fails with ErrCompareFailed instead of
// overwriting newer truth. Every event mirrors into log_entries within
// the same transaction.
type Store interface {
	Snapshot(ctx context.Context) (domtimer.Facts, error)
	Commit(ctx context.Context, prev, next domtimer.Facts, events []domtimer.Event) error
}

var (
	ErrNotFound      = errors.New("adapter: timer session not found")
	ErrCompareFailed = errors.New("adapter: timer session changed under us")
)
```

- [ ] **Step 2: Verify build**

Run: `go build ./...`
Expected: clean

- [ ] **Step 3: Commit with caveman-commit**

Message: `feat(adapter): session store port`
Sequence: mktemp + Read + Write, then `jj describe --stdin < path && rm path && jj new`

---

### Task 4: SessionStore Snapshot (read path)

**Files:**

- Create: `internal/port/state/sqlite/session_store.go`
- Modify: `internal/port/state/sqlite/db.go` (add `SessionStore()`)
- Test: `internal/port/state/sqlite/session_store_test.go`

The test DB runs real migrations — the idle seed comes from the
migration itself, so `Migrate` is the correct setup rather than a
hand-rolled table.

- [ ] **Step 1: Write the failing test**

Create `internal/port/state/sqlite/session_store_test.go`:

```go
package sqlite

import (
	"context"
	"testing"
	"time"

	domtimer "github.com/4sp1/vipo-go/internal/domain/timer"
)

func setupSessionTestDB(t *testing.T) *DB {
	t.Helper()
	db, err := New(t.TempDir() + "/sessions.db")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := db.Migrate(context.Background()); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestSessionStoreSnapshotIdleSeed(t *testing.T) {
	db := setupSessionTestDB(t)
	store := db.SessionStore()

	f, err := store.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if f.Status != domtimer.StatusIdle || f.Duration != 0 || len(f.Pauses) != 0 {
		t.Fatalf("facts = %+v, want idle zero facts", f)
	}
	if !f.StartedAt.IsZero() || !f.LastChange.IsZero() {
		t.Fatalf("started/last change = (%v %v), want zero", f.StartedAt, f.LastChange)
	}
}

func TestSessionStoreSnapshotRoundTrip(t *testing.T) {
	db := setupSessionTestDB(t)
	store := db.SessionStore()
	ctx := context.Background()

	start := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC).Truncate(time.Second)
	resume := start.Add(9 * time.Minute)
	want := domtimer.Facts{
		Status:    domtimer.StatusRunning,
		StartedAt: start,
		Duration:  25 * time.Minute,
		Pauses: []domtimer.PauseInterval{
			{PausedAt: start.Add(2 * time.Minute), ResumedAt: resume},
		},
		LastChange: resume,
	}
	if err := store.Commit(ctx, domtimer.Facts{StartedAt: start}, want, nil); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	got, err := store.Snapshot(ctx)
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if got.Status != want.Status || !got.StartedAt.Equal(want.StartedAt) || got.Duration != want.Duration {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if len(got.Pauses) != 1 || !got.Pauses[0].PausedAt.Equal(want.Pauses[0].PausedAt) ||
		!got.Pauses[0].ResumedAt.Equal(want.Pauses[0].ResumedAt) {
		t.Fatalf("pauses = %+v, want %+v", got.Pauses, want.Pauses)
	}
	if !got.LastChange.Equal(want.LastChange) {
		t.Fatalf("last change = %v, want %v", got.LastChange, want.LastChange)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/port/state/sqlite/ -run TestSessionStoreSnapshot -v`
Expected: FAIL (`SessionStore`/`Commit` undefined)

- [ ] **Step 3: Write minimal implementation**

`internal/port/state/sqlite/db.go`, after `EventLog()`:

```go
func (d *DB) SessionStore() *sessionStore {
	return &sessionStore{db: d.db}
}
```

Create `internal/port/state/sqlite/session_store.go` (final code):

```go
package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	domtimer "github.com/4sp1/vipo-go/internal/domain/timer"
)

type sessionStore struct {
	db *sql.DB
}

func (s *sessionStore) Snapshot(ctx context.Context) (domtimer.Facts, error) {
	slog.Debug("sqlite: SessionSnapshot")

	var f domtimer.Facts
	var statusRaw, durationMS int64
	var startedAt, lastChange sql.NullInt64
	var pausesRaw string
	err := s.db.QueryRowContext(ctx,
		"SELECT status, started_at, duration_ms, pauses, last_change FROM sessions WHERE id = 1",
	).Scan(&statusRaw, &startedAt, &durationMS, &pausesRaw, &lastChange)
	if err != nil {
		return domtimer.Facts{}, fmt.Errorf("query sessions row: %w", err)
	}

	f.Status = domtimer.Status(statusRaw)
	f.Duration = time.Duration(durationMS) * time.Millisecond
	if startedAt.Valid {
		f.StartedAt = time.Unix(startedAt.Int64, 0)
	}
	if lastChange.Valid {
		f.LastChange = time.Unix(lastChange.Int64, 0)
	}
	if pausesRaw != "" && pausesRaw != "[]" && pausesRaw != "null" {
		if err := json.Unmarshal([]byte(pausesRaw), &f.Pauses); err != nil {
			return domtimer.Facts{}, fmt.Errorf("unmarshal pauses: %w", err)
		}
	}
	return f, nil
}
```

(The domain alias is `domtimer` per this plan; commit of Task 5 will use
the matching `adaptTimer`/`domlog` imports.)

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/port/state/sqlite/ -run TestSessionStoreSnapshot -v`
Expected: PASS

- [ ] **Step 5: Commit with caveman-commit**

Message: `feat(sqlite): session snapshot read path`
Sequence: mktemp + Read + Write, then `jj describe --stdin < path && rm path && jj new`

---

### Task 5: SessionStore Commit (CAS + mirrored log entries)

**Files:**

- Modify: `internal/port/state/sqlite/session_store.go`
- Test: `internal/port/state/sqlite/session_store_test.go`

Update-CAS key: previous status plus previous last change. Events mirror
into `log_entries` in the same transaction, timestamped with the event's
logical time and the fact-tuple payload from 01:

| Event | Action | Mirrored session |
|---|---|---|
| `EventStarted` | `ActionSessionStarted` | `SessionWork` |
| `EventPaused` | `ActionSessionPaused` | `SessionWork` |
| `EventResumed` | `ActionSessionResumed` | `SessionWork` |
| `EventStopped` | `ActionSessionStopped` | `SessionWork` |
| `EventCancelled` | `ActionSessionCancelled` | `SessionWork` |
| `EventAnnounced` | `ActionSessionAnnounced` | `SessionWork` |

Mirroring always records `SessionWork`: v2 announces start commands
whatever phase flavor a client decides to treat internally (break phases
are ordinary starts by contract — issue 34), so the recorded column is
the loop phase, not a client UI label.

- [ ] **Step 1: Write the failing test**

Append to `internal/port/state/sqlite/session_store_test.go` (extend the
import block with `errors`, `adaptLog
"github.com/4sp1/vipo-go/internal/adapter/state/log"`, `adaptTimer
"github.com/4sp1/vipo-go/internal/adapter/state/timer"`, and `domlog
"github.com/4sp1/vipo-go/internal/domain/state/log"`; add the `ptrOf`
helper at the bottom):

```go
func TestSessionStoreCommitCASMirrorsEvents(t *testing.T) {
	db := setupSessionTestDB(t)
	store := db.SessionStore()
	logs := db.EventLog()
	ctx := context.Background()

	start := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC).Truncate(time.Second)
	idle := domtimer.Facts{StartedAt: start}
	next := domtimer.Facts{
		Status:     domtimer.StatusRunning,
		StartedAt:  start,
		Duration:   25 * time.Minute,
		LastChange: start,
	}
	events := []domtimer.Event{{Kind: domtimer.EventStarted, At: start}}

	if err := store.Commit(ctx, idle, next, events); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	got, err := store.Snapshot(ctx)
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if got.Status != domtimer.StatusRunning {
		t.Fatalf("status = %d", got.Status)
	}

	list, err := logs.ListEntries(ctx, adaptLog.ListParams{
		Action: ptrOf(domlog.ActionSessionStarted),
		Limit:  10,
	})
	if err != nil {
		t.Fatalf("ListEntries: %v", err)
	}
	if list.Total != 1 || len(list.Entries) != 1 {
		t.Fatalf("mirrored entries = (%d %d), want one", list.Total, len(list.Entries))
	}
	e := list.Entries[0]
	if !e.Timestamp.Equal(start) {
		t.Fatalf("mirror timestamp = %v, want logical %v", e.Timestamp, start)
	}
	if e.Payload["tallied"] != false {
		t.Fatalf("payload = %+v", e.Payload)
	}
	if _, ok := e.Payload["announced_end"]; !ok {
		t.Fatal("payload must be the fact tuple with announced_end")
	}
	if e.Session != domlog.SessionWork {
		t.Fatalf("mirror session = %d, want SessionWork", e.Session)
	}
}

func TestSessionStoreCommitCASRejectsStale(t *testing.T) {
	db := setupSessionTestDB(t)
	store := db.SessionStore()
	ctx := context.Background()

	start := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC).Truncate(time.Second)
	idle := domtimer.Facts{StartedAt: start}
	running := domtimer.Facts{
		Status:     domtimer.StatusRunning,
		StartedAt:  start,
		Duration:   25 * time.Minute,
		LastChange: start,
	}
	if err := store.Commit(ctx, idle, running, nil); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	stale := domtimer.Facts{StartedAt: start}
	err := store.Commit(ctx, stale,
		domtimer.Facts{Status: domtimer.StatusRunning, StartedAt: start, LastChange: start},
		nil)
	if !errors.Is(err, adaptTimer.ErrCompareFailed) {
		t.Fatalf("err = %v, want ErrCompareFailed", err)
	}
}
```

Plus the shared pointer helper (bottom of the file):

```go
func ptrOf[T any](v T) *T { return &v }
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/port/state/sqlite/ -run TestSessionStoreCommit -v`
Expected: FAIL (`Commit` undefined)

- [ ] **Step 3: Write minimal implementation**

Final imports for `internal/port/state/sqlite/session_store.go` after
this task (merge with the Task 4 block):

```go
import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	adaptTimer "github.com/4sp1/vipo-go/internal/adapter/state/timer"
	domlog "github.com/4sp1/vipo-go/internal/domain/state/log"
	domtimer "github.com/4sp1/vipo-go/internal/domain/timer"
)
```

Append to the same file:

```go
func eventAction(k domtimer.EventKind) domlog.Action {
	switch k {
	case domtimer.EventStarted:
		return domlog.ActionSessionStarted
	case domtimer.EventPaused:
		return domlog.ActionSessionPaused
	case domtimer.EventResumed:
		return domlog.ActionSessionResumed
	case domtimer.EventStopped:
		return domlog.ActionSessionStopped
	case domtimer.EventCancelled:
		return domlog.ActionSessionCancelled
	case domtimer.EventAnnounced:
		return domlog.ActionSessionAnnounced
	default:
		panic(fmt.Sprintf("unmapped event kind: %d", k))
	}
}

func nilAbleTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.Unix()
}

func pausesJSON(f domtimer.Facts) string {
	if len(f.Pauses) == 0 {
		return "[]"
	}
	b, err := json.Marshal(f.Pauses)
	if err != nil {
		// Facts pauses always marshal (plain times); failure is
		// impossible for facts produced by the domain machine.
		return "[]"
	}
	return string(b)
}

func (s *sessionStore) Commit(ctx context.Context, prev, next domtimer.Facts, events []domtimer.Event) error {
	slog.Debug("sqlite: SessionCommit",
		"from_status", int(prev.Status), "to_status", int(next.Status), "events", len(events))

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx,
		`UPDATE sessions SET
			status = ?, started_at = ?, duration_ms = ?, pauses = ?, last_change = ?
		 WHERE id = 1
		 AND status = ?
		 AND (last_change IS NULL OR last_change = ?)`,
		int(next.Status),
		nilAbleTime(next.StartedAt),
		next.Duration.Milliseconds(),
		pausesJSON(next),
		nilAbleTime(next.LastChange),
		int(prev.Status),
		nilAbleTime(prev.LastChange),
	)
	if err != nil {
		return fmt.Errorf("cas update sessions: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("rows affected: %w", err)
	}
	if affected != 1 {
		return adaptTimer.ErrCompareFailed
	}

	for _, ev := range events {
		payloadBytes, err := json.Marshal(domtimer.BuildPayload(next, ev))
		if err != nil {
			return fmt.Errorf("marshal payload: %w", err)
		}
		if _, err := tx.ExecContext(ctx,
			"INSERT INTO log_entries (action, session, payload, timestamp) VALUES (?, ?, ?, ?)",
			int(eventAction(ev.Kind)), int(domlog.SessionWork), string(payloadBytes), ev.At.Unix(),
		); err != nil {
			return fmt.Errorf("insert mirrored entry: %w", err)
		}
	}

	return tx.Commit()
}
```

(`nilAbleTime` binds Go `nil` for zero times, which `database/sql`
writes as SQL NULL; the CAS variant clause covers the seeded row whose
`last_change` is NULL.)

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/port/state/sqlite/ -run TestSessionStoreCommit -v`
Expected: PASS

- [ ] **Step 5: Commit with caveman-commit**

Message: `feat(sqlite): cas commit mirrored to log entries`
Sequence: mktemp + Read + Write, then `jj describe --stdin < path && rm path && jj new`

---

### Task 6: full suite and sub-plan completion

**Files:** (no code modifications expected)

- [ ] **Step 1: Run the full suite and vet**

Run: `go build ./... && go test ./... && go vet ./...`
Expected: all green; `TestStorageEmitsDebugDiagnostics` stays green
(`Snapshot`/`Commit` emit `slog.Debug` with the `sqlite:` prefix).

- [ ] **Step 2: Fix detractors properly if anything fails (no placeholders)**

- [ ] **Step 3: Commit with caveman-commit (only if fixes were needed)**

Message: `fix(sqlite): sessions persistence review fallout`
Sequence: mktemp + Read + Write, then `jj describe --stdin < path && rm path && jj new`

- [ ] **Step 4: Tick the 02 checkbox in 00-index.md in a separate commit**

Edit `docs/plans/20261209_issue-33_v2-timer-authority/00-index.md`: change
`- [ ] 02-persistence` to `- [x] 02-persistence`. Then mktemp + Read +
Write + `jj describe --stdin < path && rm path && jj new` with message
`docs(plans): mark 02-persistence done in v2-timer-authority`.
