# The timer authority (v2)

Since v2, vipo-go is the time master for **one shared pomodoro loop**.
Clients decide *intent* (when to start, pause, stop) and render time
locally; the server owns *truth* (validation, timestamps, ordering, and
the announcements nobody commanded). v1 remains exactly what it was — a
passive store of client-reported logs and notes — and is untouched by
everything below. The full design rationale lives in
`docs/issues/33.md`; this document is the operational summary.

## The fact tuple

All timer truth lives in one row of the `sessions` table — the immutable
fact tuple of `internal/domain/timer`:

- `status`: one of `idle`, `running`, `paused`, `overtime`,
  `overtime_paused`
- `started_at`, `duration_ms`: the running phase's origin and its
  client-announced length
- `pauses`: the clock-halt intervals (JSON); paused time does **not**
  count toward the announced duration
- `last_change`: the logical time of the latest truth change

Every truth change also mirrors an entry into `log_entries` whose payload
**is** the fact tuple (`started_at`, `announced_end`, `actual_end` when
the phase left, `duration_ms`, `tallied`), with the `ActionSession*` enum
range (values 16–21) declaring what happened. Entries are self-contained:
interpreting history never requires the sessions row.

## Derivation, not tickers

The server runs no timer goroutines. Phase state is a pure function of
`(facts, now)`, implemented in `internal/domain/timer` (stdlib-only):

- effective elapsed time = wall time since start minus paused time
- when the flowing clock crosses the announced end, the phase is
  **announced** — derived lazily at that moment, back-dated to the
  logical boundary, and persisted with a compare-and-swap on the
  previous facts' status and `last_change`
- the announcement does **not** stop the clock: the phase keeps running
  into `overtime` until a client says `stop` (tallied) or `cancel`
  (untallied — still logged)
- pause frees the machine from ever crossing an announced end:
  `running` → `paused` freezes remaining time exactly

Because derivations are idempotent, connecting clients, restarts, and
reconnects all land on the same truth without racing (a CAS loser simply
reads the winner's facts on its next snapshot).

## Who owns what

| Decision | Owner |
|---|---|
| start / pause / resume / stop / cancel, and the announced duration | **client** |
| validating commands against the machine | server |
| timestamps of every truth change | server |
| announcements (phase end) | server (derived) |
| remaining-time rendering, door-to-door countdown | **client** (local clock, calibrated per stream event) |

The server never auto-arms a phase; after every completion the loop is
`idle` and returning to a phase requires an explicit `start`. `start` on
a non-idle machine is rejected with HTTP 409 — one client cannot clobber
a phase another client is counting on.

## HTTP surface

| Endpoint | Semantics |
|---|---|
| `GET /v2/timer/state` | current, post-derivation fact tuple |
| `POST /v2/timer/start` (`{"duration_ms": n}`) | arms a phase; 409 `timer_not_idle` when one is active; 400 `invalid_timer_duration` for non-positive n |
| `POST /v2/timer/pause` | halts the clock; idempotent (no-op on paused/idle) |
| `POST /v2/timer/resume` | reopens the clock in the region it was paused in; idempotent |
| `POST /v2/timer/stop` | ends the phase **tallied** — any elapsed length counts, this is the "reset (tallied) + start" flow; idempotent on idle |
| `POST /v2/timer/cancel` | leaves the phase **untallied**, still logged; idempotent on idle |

Every response body is the `TimerState` fact tuple with a `server_time`
stamp the client uses for clock calibration. Late commands that were
legitimately formed before a disconnect are accepted as no-ops carrying
current state — responses are the sync channel, not errors.

## SSE stream

`GET /v2/timer/stream` carries truth changes only — the countdown is
never streamed:

1. on connect, an `event: state` with the current post-derivation tuple
   plus its `server_time`; this **is** the reconnect protocol — no
   replay, no `id:`
2. one `event: state` per truth change (committed via the hub wired to
   the session store decorator)
3. `event: ping` (plus an SSE comment line) every 20 s
   (`timerHeartbeatInterval` in `internal/app/timer_sse.go`) with fresh
   `server_time`, bounding clock drift during long phases

Clients compute `remaining = announced_end − server_now_effective` from
their last calibrated facts and render in their own clock.

## Supported access paths

- History: `GET /v1/logs` (action, session, `from`/`to`, limit/offset)
- Live state: `GET /v2/timer/state`, or `GET /v2/timer/stream` for push

From v2 on, the `log_entries` and `sessions` table shapes are internal.
Direct SQL against them is not a supported contract — see
`docs/issues/36.md` for the migration note that made this explicit.

## Pointer to the deep dive

`docs/issues/33.md` holds every decision and the reasoning that produced
it (including the rejected alternatives and the state machine diagram in
`docs/issues/assets/`); `docs/issues/34.md` is the client-author
narrative with the trap list. This file intentionally summarizes — read
those before changing the machine.
