# V2 Timer Authority — Index

The server becomes the authoritative time master for one shared pomodoro
loop (`/v2`), while `/v1` stays byte-for-byte untouched. Design decisions
and their full reasoning live in `docs/issues/33.md` (decided legend) with
`34.md` (client contract), `35.md` (auth, out of scope here), and `36.md`
(log reader, folded into 05).

Sub-plans (execution order):

- [x] 01-domain-machine — pure derivation state machine in `internal/domain/timer`
- [x] 02-persistence — `sessions` migration, Action enum growth, SessionStore + CAS + mirroring
- [x] 03-commands-api — `/v2` command handlers + `GET /v2/timer/state` via oapi
- [x] 04-sse-stream — broadcaster, SSE handler, heartbeats, first-event sync
- [ ] 05-docs-and-reader — docs update/new docs + issue 36 log-reader migration

Concurrent-eligible batches: none — each sub-plan depends on the previous
(01 defines the fact types 02 persists, 03 wires 02's store into handlers,
04 broadcasts 03's truth changes, 05 documents shipped reality).

Why this order and split: the machine is pure and testable first; storage
gives commands a CAS target; the API then exposes it; streaming rides on
the truth-change events the commands already produce; docs land last to
describe what exists. Same-file edits stay within a batch (each sub-plan
here touches disjoint file sets with the previous one, except `docs/` in 05
which is last by design).

## Sequel decisions folded in

- Action values grow as new contiguous enum values after the existing
  `ActionStart..ActionSelect` (iota 0..6): `ActionSessionStarted`,
  `ActionSessionPaused`, `ActionSessionResumed`, `ActionSessionStopped`,
  `ActionSessionCancelled`, `ActionSessionAnnounced` (7..12). The storage
  boundary rejects out-of-range integers per existing converter rules.
- SSE envelope: `event:` names + JSON `data:` fact tuple; no `id:`
  (no replay). Heartbeat every 20s carrying server time.
- Commands: `POST /v2/timer/{start,pause,resume,stop,cancel}`, JSON bodies,
  responses 200 with the fact tuple (no-ops included); errors through the
  existing `Error{code,message}` schema and `apperr.Wire()` mapping.
