# feat: v2 timer authority

Implements `docs/issues/33.md`

## Summary

Until now every client was its own time master: each ran its timer
locally and merely reported events, so the server stored but never
decided, and multiple clients disagreed about what the current session
was. v2 makes vipo-go the authoritative time master for **one shared
pomodoro loop** while keeping clients in charge of intent and rendering:
the server owns a derivation state machine over an immutable fact tuple,
accepts five intent commands, announces phase ends lazily (never with a
ticker, so disconnects and restarts can only defer writes, never corrupt
them), and streams truth changes over SSE. v1 is byte-for-byte
untouched; the whole design history (including rejected alternatives
and the mermaid state machine) lives in `docs/issues/33.md`, the
operational summary in `docs/timer-authority.md`.

## Changes

- `internal/domain/timer` (new): pure, stdlib-only machine — `Facts`
  (status, started_at, duration, pause intervals, last_change),
  `EffectiveElapsed`/`PausedTotal` (paused time never counts), `Derive`
  (idempotent lazy announcement back-dated to the logical boundary,
  overtime region), `Apply` for `start` (idle-only, positive duration,
  409-shaped errors) / `pause` / `resume` (idempotent, interval
  bookkeeping) / `stop` (tallied regardless of elapsed length — the
  "reset (tallied) + start" flow) / `cancel` (untallied, still logged),
  plus the self-contained `Payload` fact tuple mirrored into logs.
- `internal/adapter/state/timer` (new): `Store` port — `Snapshot` +
  CAS `Commit` (`ErrCompareFailed` on stale writes, resolved by
  re-reading).
- `migrations/20261209120000_create_sessions.sql` (new): single-row
  `sessions` table (`CHECK (id = 1)`), pre-seeded idle; the fact tuple
  lives in one cheap row while every truth change mirrors into
  `log_entries` in the same transaction
  (`internal/port/state/sqlite/session_store.go`).
- `internal/domain/state/log`: `ActionSession*` enum values 16..21 —
  starting at 16 because raw 7 recorded the removed `new_note` action in
  legacy DBs; v1 converter rejects-unknown semantics unchanged.
- `openapi.json`: `TimerStatus`/`TimerPauseInterval`/`TimerState`
  schemas, `GET /v2/timer/state`, `POST /v2/timer/{start,pause,resume,
  stop,cancel}`; oapi-codegen regenerated. Responses always carry the
  post-command fact tuple with `server_time`.
- `internal/svc`: timer command behavior — every handler derives
  (committing overdue announcements first, one CAS-race retry), applies,
  commits, and answers with state; late or idle-state commands resolve
  as idempotent no-ops per the design; only `start`-on-non-idle is a
  409 conflict.
- `internal/app`: `timerHub` fan-out (non-blocking, order-preserving
  broadcast), a `subscribingStore` decorator so every successful commit
  publishes (failed/CAS-lost commits publish nothing),
  `svc.SnapshotTimerFacts` export, and `GET /v2/timer/stream` — SSE with
  the current state as first event (the entire reconnect protocol; no
  replay), one `event: state` per transition, `event: ping` heartbeats
  (20s) carrying `server_time`; route hand-diverted in `NewHandler`
  before the generated router (SSE isn't expressible through
  oapi-codegen), v1 paths untouched.
- `internal/app/apperr`: `timer_not_idle` (409),
  `invalid_timer_duration` (400), `timer_not_implemented` (500 rollout
  stub) mapped through the existing `Wire` taxonomy.
- Docs: new `docs/timer-authority.md` (fact tuple, derivation, ownership
  split, HTTP/SSE surface, supported access paths); `AGENTS.md` overview/
  tree/tables/gotchas reframed (server = time master; `log_entries` and
  `sessions` shapes internal from v2 on); `docs/issues/36.md` inventory —
  no in-repo direct-SQL consumer exists, external reader migration stays
  open deliberately; auth stays deliberately unanswered in `35.md`.
- Tests: domain machine unit coverage (announcement boundary, paused
  immunity, overtime idempotence, tallied short sessions), converter
  range tests, migration seed test, CAS-rejection and mirror-integrity
  tests, svc command behavior against a fake store, hub race/ordering
  tests, subscribe-then-push and heartbeat SSE e2e over the real
  handler, v1 e2e untouched and green.
- Deviations are recorded per sub-plan in
  `docs/plans/20261209_issue-33_v2-timer-authority/deviations.md` (notably:
  Action range 16, hub cancel-without-close, `NewHandler` signature).

## Verification

`go build ./...`, `go test ./...` (including race-detector runs on the
new concurrency), and `go vet ./...` all pass at the final state;
`internal/app` SSE e2e drives connect → start → stream push through the
real strict handler over a migrated in-memory DB.

## Deliberately open

- Authentication/authorization for `/v2`: shipping unauthenticated by
  design; open questions collected in `docs/issues/35.md`.
- The direct-SQL log reader (issue 36) — **what is and is not done**:
  - Server side is fully implemented: `GET /v1/logs` already serves
    the v2 mirror entries (they are ordinary `log_entries` rows with
    `ActionSession*` actions 16..21 and the fact tuple as payload —
    `cancel` untallied, announcements back-dated), `GET
    /v2/timer/state` gives the one-shot live tuple, `GET
    /v2/timer/stream` the push stream; every truth change is mirrored
    in the same transaction as the sessions CAS, so the log API alone
    yields a complete history needing no other table. Table shapes
    (`log_entries`, `sessions`) are declared internal contract from
    v2 on.
  - The pending work is the reader, which lives **outside this repo**:
    it used to read the SQLite file directly and must switch its
    queries to `GET /v1/logs` (history/tally) and `GET /v2/timer/state`
    (live tuple). That migration cannot be done from here because the
    consumer's code is not in this repository — hence issue 33's log
    API criterion stays partially marked and 36.md stays open until
    the consumer confirms the switch. Migration note for the consumer:
    legacy rows with `action = 7` record the removed new_note action;
    v2 actions start at 16.
