# PR: HTTP access log severity by status, default level settled at warn

Source plan: `docs/plans/20261128_http_access_info_level.md`
Issue: `docs/issues/27.md` (serve debug logging)

## Summary

HTTP access lines are now severity-classified by response status (2xx → Info,
4xx → Warn, 5xx → Error) instead of the hard-coded Warn that existed only so
the line was visible at the warn default.

The plan also proposed moving the CLI log-level default from `warn` to `info`.
During acceptance-criteria review of issue 27 we found the issue spec requires
`warn` as the default ("Default level is `warn`"), so Task 2 was **not**
implemented as spelled; the default stays `warn` and the test expectation was
corrected to match the spec.

## Changes

- `internal/app/logging.go`: `http access` line uses a status-derived level
  (`slog.Log` with `LevelInfo/Error/Warn`); request/response bodies remain
  debug-only (anti-leak split unchanged).
- `internal/app/logging_test.go`: status-by-status severity assertions
  (`TestAccessLogLevelByStatus`), access-metadata assertions updated, anti-leak
  coverage at the shipped default.
- `cmd/vipo-server/main.go` + `main_test.go`: default level confirmed as
  `warn` (flag defaults and `resolveLogLevel` fallback); doc update in
  `docs/issues/27.md` recording implementation status.

## Deliberate deviation from the plan

Plan Task 2 ("CLI default warn → info") is rejected here in favor of the
issue-27 spec. Status-derived severity keeps the plan's noise-management goals
intact: `--log-level=info` still shows 2xx access lines when wanted, and 4xx/5xx
surface at the `warn` default. If the info default is wanted later, it should be
decided in a follow-up issue that also amends `docs/issues/27.md`.

## Testing

- `go test ./...` all packages pass; `go vet ./...` clean.
- Anti-leak tests verify bodies never appear above debug level at the new
  severity mapping.
- `TestResolveLogLevel` covers flag combination rules, all four levels, and the
  `warn` default.

## Non-goals (unchanged)

No `--log-format` flag, no log-file output, no request IDs, no body truncation,
no driver wrapper (deferred to `docs/issues/28.md`).
