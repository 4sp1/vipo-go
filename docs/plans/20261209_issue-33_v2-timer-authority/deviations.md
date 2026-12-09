# Deviations from the original sub-plan

## 01-domain-machine

1. **`Payload` constructor renamed `BuildPayload`** (Task 7). Go does not
   allow a package-level func with the same name as the `Payload` type;
   the plan's `func Payload(...) Payload` could not compile. Updated the
   tests accordingly.
2. **Task 4's `Start`/`Apply` skeleton landed during Task 3's
   implementation.** The Task 3 committed the initial `machine.go`
   containing the `Start` case of `Apply` and the error vars (code the
   plan placed in Task 4 Step 3). Task 4 then added its tests on top.
   Code content matches the plan exactly; only the commit boundaries
   shifted (Task 4's commit carries the tests, not the implementation).
3. **`Facts` gained `LastChange` retained on stop/cancel.** Task 6's plan
   note said idle facts keep `StartedAt`/`Duration` for display; the
   implementation also keeps `LastChange` (time of the leaving command),
   which Task 8's clean run validated.

## 02-persistence

1. **Session action values start at 16, not 7.** The pre-existing
   converter test pins raw `7` as rejected (`new_note_removed`) — that
   value recorded the removed new_note action in legacy DBs, so reusing
   7..12 for v2 would silently reinterpret historical rows. The v2 range
   is now `iota + 16` (16..21) in `action.go`-style types
   (`internal/domain/state/log/entry.go`); plan and 00-index updated.
2. **Commit landed with Task 4, not Task 5.** Task 4's round-trip test
   already calls `Commit`, so its implementation (CAS update + mirrored
   events) entered the `feat(sqlite): session snapshot and cas commit`
   change; Task 5 then committed the CAS-rejection and mirror-integrity
   tests separately.
3. **`adaptTimer.ErrNotFound` is currently unreferenced by the sqlite
   store** (the seeded row always exists; the read path surfaces SQL
   errors wrapped instead). Kept on the port for the interface contract
   planned for 03's HTTP layer.
