# Client contract — vipo-go v2 timer authority

Normative spec for any client (CLI, menu bar, web) connecting to vipo-go. This
supersedes `docs/issues/34.md` (narrative rationale — read it for background
via `docs/timer-authority.md` and `docs/issues/33.md`). Everything here is
verified against the current implementation; unresolved server decisions are
listed in [Open server decisions](#open-server-decisions).

## Versioning cross-reference

The wire schemas documented here are the generated types of `openapi.json`
(spec version `2.0.0`). The spec follows full semver: major bumps signal
breaking changes, minor bumps additive endpoints/fields, patch bumps doc
edits. When this doc and the spec disagree, the spec's schema wins.

Mechanics verified against `internal/app/timer_sse.go` (2026-12-16). Verify
doc claims against code at handoff time; sections marked "verified" cite
either the code step or an inferred invariant.

## 1. Scope and identity model

- One server holds **one global pomodoro loop**. All `/v2/timer/*` endpoints
  act on it; there are no client identities, no per-client sessions.
- Any command from any client is truth for everyone connected. Isolation
  would be a new v2 feature; do not emulate it client-side.
- Clients decide **intent**; the server owns **truth** and the **announcement
  moment**. Clients own only rendering and any automation above commands.

## 2. Endpoints

### 2.1 Commands — `POST /v2/timer/{start,pause,resume,stop,cancel}`

| Command | Body | Valid from | Effect |
|---|---|---|---|
| `start` | `{"duration_ms": N}`, N > 0 | idle only | arms the phase; N ≤ 0 → 400 `invalid_timer_duration` |
| `pause` | none | any | freezes the clock; idempotent |
| `resume` | none | any | restarts flowing time; idempotent |
| `stop` | none | any | ends the phase **tallied** |
| `cancel` | none | any | ends the phase **untallied** (still logged) |

Responses (verified in `internal/svc/timer.go` and
`internal/app/apperr/wire.go`):

- Success (`200`) returns the full `TimerState` (§3.1) — use it to resync.
- `start` while a phase is active returns **`409`** with
  `{"code": "timer_not_idle", "message": ...}`. The body carries **only** an
  `Error` — no `TimerState`. To see current state after a rejection, call
  `GET /v2/timer/state` (the server team's prose claimed the state was
  returned; the wire does not do that).
- All other commands are no-ops (HTTP 200, frozen/irrelevant body of current
  state) when applied against an applicable-but-already-held state: pause
  while paused, resume while running/idle, stop/cancel while idle. Treat no-op
  responses as sync points, never as errors.
- `stop` is a first-class outcome: a phase stopped after 30 s of a 25-min
  announcement is a tallied 30-s pomodoro, not a failure. `cancel` is equally
  first-class except the phase is untallied.
- No other non-success statuses are mapped (`timeout`/`compare` failures map
  to 500 plain-text).

### 2.2 Snapshot — `GET /v2/timer/state`

Returns the current derived `TimerState` (§3.1). Use it when (a) booting, (b)
the stream goes stale (§5), (c) a 409 told you the state moved. There is no
history endpoint for v2 events; use `GET /v1/logs` for history (§3.4).

### 2.3 Stream — `GET /v2/timer/stream` (SSE)

Hand-written; purposely not in the generated OpenAPI schema. Wire format
(verified, `internal/app/timer_sse.go`):

- `event: state` — data line with a `TimerState` object (§3.1).
  Emitted on every truth change and **as the first event after each accepted
  connection** (this is the entire sync protocol — see §5).
- `event: ping` — data line `{"server_time": "<RFC3339>"}` at (roughly) 20 s
  intervals (`timerHeartbeatInterval`). The value is a code constant, not a
  contract; treat pings as a minimum signal for disconnect detection and as
  calibration refreshers.
- `: heartbeat` comment lines — SSE comments from the buffering layer; ignore.
- **No `id:` lines, no `Retry:` hint, no replay, no `Last-Event-ID`.** The
  stream emits only `event: state` / `event: ping` (plus those comments); any
  other event name would be a future server feature, not something to
  tolerate as a client.
- Transport headers: only `Cache-Control: no-cache` is guaranteed. There is
  no `Retry` header and no server-side keepalive tuning beyond the pings and
  the comments — you must implement read-timeout-based disconnect detection.

## 3. Data model

### 3.1 Fact tuple — `TimerState`

(Verified against `internal/port/oapi/oapi_types.gen.go` and
`internal/port/oapi/http/translate.go`.)

```json
{
  "status": "idle|running|paused|overtime|overtime_paused",
  "duration_ms": 1500000,
  "pauses": [{"paused_at": "RFC3339", "resumed_at": "RFC3339 | absent"}],
  "started_at": "RFC3339 | absent when idle",
  "announced_end": "RFC3339 | absent while idle",
  "last_change": "RFC3339 | absent when idle since run",
  "server_time": "RFC3339 (present on every event/response)"
}
```

- **All times are RFC3339 UTC strings truncated to whole seconds.** Unix
  seconds is the *storage* unit; the *wire* is RFC3339. Parse accordingly;
  calibration only needs better-than-a-second fidelity.
- Only `duration_ms` and `pauses` are guaranteed present; the other fields
  are omitted when their facts are zero (verified against `translate.go`,
  which nils them).
- The 34.md doc listed `announced_duration` as a field: **it does not exist
  on the wire**. Derive it when needed from `duration_ms` (identical value).
- Whenever `started_at` is present, so is `announced_end`, always computed
  as `started_at + duration_ms` (`translate.go:158-159`) — including in
  overtime. Use it for countdown and overtime rendering directly.

### 3.2 Countdown arithmetic (client-side)

```
effective_elapsed(now) = (now − started_at) − Σ(pauses overlapping [start, now])
remaining(now)         = announced_end − (now − paused_total(now))
overtime_elapsed(now)  = max(0, effective_elapsed(now) − announced_duration)
```

- Only `running`/`overtime` flow; `paused`/`overtime_paused` show the frozen
  remaining time and never cross `announced_end`.
- `remaining` may go negative only up to the brief window in which the last
  batch of stream events arrives; clamp display at `overtime` per §4 when
  over the announced end.

### 3.3 Clock calibration per event

- From every event (including the first stream event and every ping), set
  `offset = event.server_time − local_receipt_time` and render
  `server_now = local_now − offset`.
- Trust only your own *deltas* against the calibrated server clock; never
  trust your local absolute clock for the numbers.
- Pings double as calibration refreshers — use them.

### 3.4 History — `GET /v1/logs`

- The stream is current-state only: a pause that already resumed, or an
  announcement missed while offline, is invisible except through tracking.
- Use `/v1/logs` with filters `action`, `session`, `from`/`to`,
  `limit`/`offset`. V2 truth changes appear as actions 16–21
  (`ActionSessionStarted`…`ActionSessionAnnounced`). **Value 7 is a legacy
  landmine** (pre-v2 `new_note`); exclude any action in the 7–15 band.
- The server is the only tallied/authoritative record — never tally counts
  client-side. Derive display-side numbers only.

## 4. The announcement, overtime, and intent

- The server owns the announcement, not the stop: when effective elapsed
  time crosses the announced end, the server broadcasts a transition to
  `overtime` at the **logical** timestamp `announced_end = started_at +
  duration_ms` (back-dated, *not* broadcast-at time).
- The phase **keeps running** until someone issues `stop` (tallied) or
  `cancel` (untallied). Nothing stops the clock by itself.
- After every completion the loop is **idle**; getting back in requires an
  explicit client `start`. The server never predicts intent and never
  auto-arms a break. If your product needs auto-armed breaks, implement it
  client-side as a `start` command after seeing the announcement; it will be
  logged as your intent.

## 5. Disconnects and reconnects

Disconnects are expected; don't build elaborate retry layers.

1. **While disconnected**, your local arithmetic from the last fact tuple
   keeps working. Mark rendering visually stale once drift exceeds your
   confidence window (§6).
2. **On reconnect**, the first `event: state` you receive — that is the current
   fact tuple plus server time. Recompute everything from it; do not replay;
   do not send `Last-Event-ID`; nothing remains to make up for the gap (an
   announcement that happened during the gap already shows as `overtime`
   with the back-dated logical timestamps).
3. **Do not treat the stream as lossless.** Events are dropped silently:
   subscribers get a bounded buffer (4 slots, non-blocking publisher,
   `internal/app/timerhub.go`), so a slow or stalled reader silently keeps
   rendering stale facts until the next change/ping — which can be up to a
   heartbeat late. This *is* the fallback in §6. **Staleness rule: if
   calibrated `server_now` outpaces the newest event's `last_change` by more
   than one heartbeat interval and there is suspected buffered-but-not-yet-seen
   work, call `GET /v2/timer/state`.** (Concrete bound is an [open server
   decision](#open-server-decisions) — this is a safe default.)
4. **Commands you formed pre-disconnect** may arrive against changed state.
   Except `start` (rejected with 409), they come back as 200 no-ops carrying
   the current state: read, sync, move on. Fold the 409 path (§2.1) into the
   same resync flow.

## 6. Time resolution, staleness, and confidence

- All timestamps are second-resolution (RFC3339/UTC on the wire). Do not
  expect or rely on sub-second ordering in logs; keep your calibration
  target at definitely better than ~1 s.
- Heartbeat cadence is a **code constant, not a contract** — confirmed value
  is `timerHeartbeatInterval` = 20 s.
  Recommend: detect disconnect via **read timeout** (`readTimeout` such as
  1.5–2× the interval), not by calendar-count pings alone.
- Until [§Open server decisions](#open-server-decisions) is resolved, use
  this staleness-confidence policy: if calibrated `server_now` exceeds the
  newest known event (`last_change` or ping `server_time`) by more than
  ~2 heartbeat intervals while `status != idle`, refresh via
  `GET /v2/timer/state`.

## 7. Trap list (client MUST NOTs)

- **MUST NOT tally locally.** Derive display numbers from the fact tuple;
  the counted truth lives on the server and in `/v1/logs`.
- **MUST NOT auto-arm breaks from the stream**; make explicit
  `start` commands. This is logged as the client's own intent.
- **MUST NOT expect a "tick" or "seconds left" field.** Contractual; it will
  never be added.
- **MUST NOT treat `stop` as "give up"** or `cancel` as "erase it" — both
  are first-class, logged outcomes.
- **MUST NOT call `start` while any phase is active** (overtime included).
  There is no shortcut; leave the phase explicitly first.
- **MUST NOT rely on sub-second fidelity** anywhere.
- **MUST NOT build per-client isolation tricks** or replay/`Last-Event-ID`
  logic — neither exists by design.
- **MUST NOT treat idle-conflicting (`409`) or no-op responses as errors.**
  All must resync and proceed.
- **MUST NOT read the SQLite database** (tables `log_entries`/`sessions`).
  Known access paths are `/v2/timer/state`, `/v2/timer/stream`, `/v1/notes`
  CRUD, and `/v1/logs` (see `docs/issues/36.md`).

## 8. Open server decisions

Outstanding; none block the mechanics above except §5's exact staleness
bound. Once each is answered, updates to this doc do not require a new
version; they update the answer in place.

1. **Staleness bound for the drop-buffer fallback**: confirm or set a rule
   (e.g. "check-in poll after N heartbeats of no activity"). §5/§6 policies
   use a self-decided default.
2. **Schema documentation of the stream**: keep `/v2/timer/stream` and
   `event: ping` out of `openapi.json` in perpetuity means this doc is the
   single hand-maintained contract; be deliberate about that tradeoff, and
   keep this doc ahead of the code (§2.3's real-world numbers came from code
   reading).
3. **409 response shape**: currently `Error` only. Decide whether the server
   should return `TimerState` alongside (matching 34.md's narrative) or keep
   client-side `GET /state` (matching the code and this doc). Current answer
   in this doc: keep as-is, client refetches.
4. **Authentication** (`docs/issues/35.md`): undefined. Clients should be
   built behind a mockable auth boundary now to avoid retrofit costs.

## 9. Design background (the why, condensed)

Each client rule above neutralizes a failure mode from the old client-owned
world: disagreeing tallies, phases erased by client crashes, "did it finish
while I was offline?". The server derives state lazily from immutable facts
exactly so disconnects can never corrupt anything (issue 33, "Derived state
instead of a ticker"). If you feel like implementing logic that duplicates
the server (auto-arm, tallies on stream events, tick counting), stop and ask
whether the fact tuple already answers it.
