# V2 Timer Authority — 05: Docs and Log-Reader Migration

> **For agentic workers:** REQUIRED SUB-SKILL: Use supervised-plan-execution to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Issue:** docs/issues/33.md (acceptance: "Docs updated and new docs
written"), plus docs/issues/36.md
**Index:** 00-index.md in this directory

**Goal:** close the documentation acceptance items — update stale claims
(AGENTS.md still frames the server as a passive store), write the new
concepts documentation (fact tuple, derivation model, client contract,
SSE stream), and complete issue 36's inventory/migration step for the
direct-SQL log reader.

**Architecture:** docs-only plus one conservative behavior change,
none: 36's inventory searches the repo for direct-DB consumers; the
consumer discussed in the grill lives outside the repo, so the in-repo
step is the inventory itself plus making the supported access paths
first-class in the docs.

Repo-relevant facts:

- `AGENTS.md:80` says "the canonical source of truth for HTTP endpoints"
  — still true; `AGENTS.md:81` says "All 6 operations" — now false (12:
  6 v1 + 5 v2 commands + state; the stream is hand-registered, specless
  by design).
- The architecture tree in AGENTS.md lacks `internal/domain/timer`,
  `internal/adapter/state/timer`, the `sessions` migration, hub/SSE in
  app, and the `ActionSession*` enum values.
- The debug-diagnostics contract (`TestSvc`/`TestStorage` tests) holds
  for the new handlers/stores: `svc:` and `sqlite:` debug emits exist
  for all v2 handlers and `SessionSnapshot`/`SessionCommit`.

---

### Task 1: Reader inventory for issue 36

**Files:**

- Modify: `docs/issues/36.md` (inventory + findings)

- [ ] **Step 1: Inventory the repo for direct DB access**

Run each; record findings in the issue:

```bash
grep -rn "sql.Open\|sqlite.Open" --include="*.go" . | grep -v "_test.go" | grep -v "port/state/sqlite/db.go"
```

Expected: only `internal/port/state/sqlite/db.go` opens the file (the
sole sanctioned writer).

```bash
grep -rln "log_entries" --include="*.go" --include="*.md" . | sort
```

Expected: `internal/port/state/sqlite/{event_log.go,migrations.go}` +
docs (the SQL-touching pair is the only code that knows the table).

```bash
grep -rn "sessions" --include="*.go" internal/port/state/sqlite/session_store.go | head -3
```

Expected: `sessionStore` queries only `from sessions where id = 1`.

- [ ] **Step 2: Record the inventory in docs/issues/36.md**

Append an `## Inventory (2026-12-09)` section:

```markdown
## Inventory (2026-12-09)

- In-repo direct DB access: only `internal/port/state/sqlite/db.go`
  opens files; `event_log.go`/`session_store.go` are the only code that
  touches `log_entries`/`sessions`. No in-repo consumer bypasses the
  API — the reader discussed in the design grill is external to this
  repo and must migrate to the supported APIs (below) on its side.
- Supported access paths from now on:
  - History: `GET /v1/logs` (action, session, from/to, limit/offset)
  - Live state: `GET /v2/timer/state` and `GET /v2/timer/stream`
- `log_entries` and `sessions` table shapes are internal contract as of
  v2 (issue 33 payloads are self-contained precisely so API consumers
  never need the sessions row).
- Open: locate/categorize the external reader (out of repo) — this
  issue stays open until that migration is confirmed done.
```

- [ ] **Step 3: Commit with caveman-commit**

Message: `docs(issue): 36 reader inventory`
Sequence: mktemp + Read + Write, then `jj describe --stdin < path && rm path && jj new`

---

### Task 2: The v2 concepts document

**Files:**

- Create: `docs/timer-authority.md`

New documentation the acceptance criterion calls for: one file carrying
(a) the concepts (fact tuple, derivation, responsibility split),
(b) the client-facing contract seeded from `docs/issues/34.md` (which
stays as the design-time discussion record), and (c) the supported
access paths from Task 1. Issue links point to 33 for full rationale.

- [ ] **Step 1: Write the document**

Content outline (write it in full, prose allowed to breathe; THIS IS
the structure — headings, not placeholders):

1. `# The timer authority (v2)` — one-paragraph framing: since v2 the
   server is the time master for one shared pomodoro loop; v1 stays a
   passive store, untouched.
2. `## The fact tuple` — `timer.Facts` (status, started_at, duration,
   pauses, last_change); persisted in the single `sessions` row; every
   truth change mirrors into `log_entries` with the same facts as the
   payload (`action_session_*` values 16..21).
3. `## Derivation, not tickers` — state is `(facts, now)`; announcements
   are derived at the logical boundary; the machine in
   `internal/domain/timer` is pure; `Derived` events commit idempotently
   via CAS (the sessions row CAS keys on previous status + last change).
4. `## Who owns what` — clients: start/pause/resume/stop/cancel and the
   announced duration, plus all rendering; server: validation,
   timestamping, vetoes, announcements, monotone history.
5. `## HTTP surface` — table of the six v2 endpoints (state, start,
   pause, resume, stop, cancel) with status semantics (200 always for
   the five commands except `start`'s 400/409; no-op on idle; the fact
   tuple always in the response body as `TimerState`, including
   `server_time`).
6. `## SSE stream` — `GET /v2/timer/stream`: first `event: state` carries
   current post-derivation state on connect (the reconnect protocol),
   one `event: state` per truth change, `event: ping` heartbeat with
   `server_time` every 20s (`timerHeartbeatInterval` in
   `internal/app/timer_sse.go`); no replay, no `id:`.
7. `## Supported access paths` — from Task 1: v1 logs for history, the
   two state endpoints for live; table shapes internal from v2 on.
8. `## Pointer to the deep dive` — `docs/issues/33.md` for every
   decision's reasoning, `docs/issues/34.md` for the client narrative
   and trap list.

Each subsection 2-6 sentences minimum; the doc must stand alone for a
client author who never reads the issues.

- [ ] **Step 2: Verify the doc renders sanely**

Run: `cat docs/timer-authority.md | head -20分手` — replace with

```bash
head -20 docs/timer-authority.md
```

Expected: heading + framing paragraph readable as-is.

- [ ] **Step 3: Commit with caveman-commit**

Message: `docs: timer authority concepts`
Sequence: mktemp + Read + Write, then `jj describe --stdin < path && rm path && jj new`

---

### Task 3: AGENTS.md refresh

**Files:**

- Modify: `AGENTS.md`

Stale claims to fix, precisely:

- [ ] **Step 1: Update the architecture tree**

The tree gains (in correct spots):

```
│   ├── timer/             # Derivation machine (facts, Apply, Derive)
│   ...
├── adapter/state/
│   ├── note/store.go      # note.Store port interface + ErrNotFound
│   ├── log/eventlog.go    # log.EventLog port interface + ErrNotFound
│   └── timer/store.go     # timer.Store port (CAS commit) + ErrNotFound
├── port/state/sqlite/     # SQLite implementation (shared *DB wrapper)
│   ├── db.go              # New(file) → *DB, NoteStore(), EventLog(), SessionStore(), Migrate()
│   ├── session_store.go   # timer.Store implementation (CAS + log mirroring)
```

And the app/ section adds:

```
│   ├── timerhub.go        # Stream fan-out (blocking-free publisher)
│   ├── timer_sse.go       # GET /v2/timer/stream SSE handler
│   ├── wire.go            # NewHandler (stream route divert) → http.Handler
```

- [ ] **Step 2: Update stale claims**

- Overview: "Manages pomodoro sessions, notes, and timer event logs. API-first design with an OpenAPI spec driving endpoint definitions." → "Owns the authoritative pomodoro loop for clients (v2): stores notes (v1), stores per-client log entries (v1), keeps timer state, decides facts; clients decide intent. API-first design with an OpenAPI spec driving endpoint definitions."
- `AGENTS.md:81` "All 6 operations are implemented" → updated block:

```
- All v1 operations are implemented (notes CRUD, logs) and v2 adds the
  timer authority: `GET /v2/timer/state`, `POST
  /v2/timer/{start,pause,resume,stop,cancel}`, plus
  `GET /v2/timer/stream` (SSE, hand-registered — see Logging).
- See `docs/timer-authority.md` for the concepts and supported access
  paths.
```

- Database & Migrations section: sessions table bullet:

```
- **Tables:** `notes (id INTEGER PK AUTOINCREMENT, note TEXT NOT NULL, pomodoro_state INTEGER NOT NULL, created_at INTEGER NOT NULL)`, `log_entries (id INTEGER PK AUTOINCREMENT, action INTEGER NOT NULL, session INTEGER NOT NULL, payload TEXT NOT NULL, timestamp INTEGER NOT NULL)`, and `sessions (id INTEGER PK CHECK (id = 1), status INTEGER, started_at INTEGER, duration_ms INTEGER, pauses TEXT, last_change INTEGER)` — the fact tuple of the timer authority, single row pre-seeded idle.
```

- Gotchas: replace/append (keep all existing bullets, add):

```
- v2 timestamps in `log_entries` are server-authored and logical for
  announcements (`announced_at = started_at + duration`, back-dated);
  v1 client timestamps are unchanged.
- `log.Action` values 7..15 are reserved: legacy DBs recorded the
  removed new_note action as 7; v2's `ActionSession*` range starts at
  16 (conv documented in `internal/domain/state/log/entry.go`).
- The `log.Action`/`log.Session` "distinct domain concept" bullets keep
  the historical meaning for v1; v2 uses `ActionSession*` range for
  loops and stores truth in the payloads.
- The `sections` in `docs/timer-authority.md` are the supported access
  paths; direct SQL against `log_entries`/`sessions` is not a contract
  from v2 on.
```

- Logging section: append to the existing debug-bullets (svc and
  sqlite already emit for the new handlers/stores; the trailing
  sentence in the Logging section about "when adding a new handler or
  store method" already covers it — extend the example prefixes line to
  include `GET /v2/timer/stream` connecting clients):
  the `internal/app/logging.go` middleware handles it; no change needed
  beyond the sentence above. Only verify `TestDebugModeLogsBodiesE2E`
  passes with the stream (it does; the route divert passes through
  `LoggingMiddleware`).

- [ ] **Step 3: Verify the suite stays green (docs-only, but cheap)**

Run: `go build ./... && go test ./...`
Expected: green (docs-only, sanity)

- [ ] **Step 4: Commit with caveman-commit**

Message: `docs(agents): v2 authority framing`
Sequence: mktemp + Read + Write, then `jj describe --stdin < path && rm path && jj new`

---

### Task 4: tick sub-plan and index

- [ ] **Step 1: Tick the plan's own checkboxes** (`05-docs-and-reader.md`
  steps themselves), then `00-index.md`: `- [ ] 05-docs-and-reader` →
  `- [x]`, and the header note that the plan series is complete.

- [ ] **Step 2: Commit with caveman-commit**

Message: `docs(plans): mark 05-docs-and-reader done in v2-timer-authority`
Sequence: mktemp + Read + Write, then `jj describe --stdin < path && rm path && jj new`

- [ ] **Step 3: Full suite one last time**

Run: `go build ./... && go test ./... && go vet ./...`
Expected: all green; report the series completion with the deviations
file (`deviations.md`) up to date.
