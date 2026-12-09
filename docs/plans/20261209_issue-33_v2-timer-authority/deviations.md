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
