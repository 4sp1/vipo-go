# Success Access Logs at Info Level Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use supervised-plan-execution to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make HTTP access log severity reflect response status (2xx → Info, 4xx → Warn, 5xx → Error) and move the CLI log-level default from `warn` to `info`, so successful requests are visible at the default config without being labeled as warnings.

**Architecture:** The middleware in `internal/app/logging.go` currently emits the single `http access` line at a hard-coded `slog.Warn` (a workaround to be visible at the warn default). We replace the hard-coded level with a status-derived level and lower the CLI default. Body payloads stay at `Debug` — the anti-leak boundary is unchanged, so the existing anti-leak tests remain valid and get updated only to assert against the new Info default.

**Tech Stack:** Go stdlib `log/slog`, `net/http`; Cobra CLI flags; existing tests via `testing`.

**Background (why not Info-everything):** With the hard-coded Warn removed, level becomes meaningful: a 2xx access line at Info is normal operation noise you can silence with `--log-level=warn` again if desired; 4xx/5xx still_surface at warn/error defaults. No other `slog.Info` call sites exist in the codebase (verified), and the sqlite driver and stdlib emit no slog output, so lowering the default adds only the access line.

---

### Task 1: Status-based access log level in middleware

**Files:**
- Modify: `internal/app/logging.go:55`
- Modify: `internal/app/logging_test.go` (add `context` import if needed; update/extend tests)

- [ ] **Step 1: Write the failing tests**

Add to `internal/app/logging_test.go` a new test after `TestMiddlewareLogsUnmatchedRoutesAtWarnLevel`:

```go
func TestAccessLogLevelByStatus(t *testing.T) {
	cases := []struct {
		name       string
		status     int
		write      func(w http.ResponseWriter)
		wantLevel  string
	}{
		{"success", http.StatusOK, func(w http.ResponseWriter) {
			w.WriteHeader(http.StatusOK)
		}, "level=INFO"},
		{"client error", http.StatusBadRequest, func(w http.ResponseWriter) {
			http.Error(w, `{"code":"invalid_request","message":"boom"}`, http.StatusBadRequest)
		}, "level=WARN"},
		{"server error", http.StatusInternalServerError, func(w http.ResponseWriter) {
			http.Error(w, "boom", http.StatusInternalServerError)
		}, "level=ERROR"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			buf, restore := captureLogging(t)
			defer restore()

			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				tc.write(w)
			})
			req := httptest.NewRequest(http.MethodGet, "/notes", nil)
			rec := httptest.NewRecorder()
			LoggingMiddleware(next).ServeHTTP(rec, req)

			out := buf.String()
			if !strings.Contains(out, tc.wantLevel) {
				t.Errorf("status %d: want %s access line, got:\n%s", tc.status, tc.wantLevel, out)
			}
		})
	}
}
```

Then modify `TestMiddlewareLogsAccessMetadata` to also assert the 201 line is Info:

```go
	out := buf.String()
	if !strings.Contains(out, `level=INFO`) {
		t.Errorf("successful access log must be INFO, got:\n%s", out)
	}
	for _, want := range []string{
		`msg="http access"`,
		`method=POST`,
		`path=/notes`,
		`status=201`,
		`duration_ms=`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("access log missing %q, got:\n%s", want, out)
		}
	}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/app/ -run 'TestAccessLogLevelByStatus|TestMiddlewareLogsAccessMetadata' -v`
Expected: FAIL — access lines are currently `level=WARN` for all statuses.

- [ ] **Step 3: Implement status-derived level**

In `internal/app/logging.go`, add `context` to the import block:

```go
import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"time"
)
```

Replace the hard-coded Warn call (lines 55–60):

```go
		level := slog.LevelInfo
		switch {
		case status >= 500:
			level = slog.LevelError
		case status >= 400:
			level = slog.LevelWarn
		}
		slog.Log(context.Background(), level, "http access",
			"method", r.Method,
			"path", r.URL.Path,
			"status", status,
			"duration_ms", time.Since(start).Milliseconds(),
		)
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/app/ -run 'TestAccessLogLevelByStatus|TestMiddlewareLogsAccessMetadata|TestMiddlewareLogsUnmatchedRoutesAtWarnLevel|TestMiddlewareBodiesAtDebugOnly' -v`
Expected: PASS. Note `TestMiddlewareLogsUnmatchedRoutesAtWarnLevel` passes unchanged: 404 ≥ 400 → Warn, matching its assertion.

- [ ] **Step 5: Commit with caveman-commit**

Use `caveman-commit` rules for a message like:

```
feat(app): log access line severity by response status

Visibility at the warn-everything default is no longer needed once
the CLI default moves to info; 2xx=Info, 4xx=Warn, 5xx=Error.
```

Commit sequence from `core-commands`:
1. `mktemp`
2. Read the temp file (required even though empty)
3. Write the commit message to the temp file
4. `jj describe --stdin < "/tmp/tmp.XXXXXX" && rm "/tmp/tmp.XXXXXX" && jj new`

---

### Task 2: CLI default log level warn → info

**Files:**
- Modify: `cmd/vipo-server/main.go:77,117` (flag defaults), `main.go:134` (implicit default), `main.go:132` (`--debug=false` result)
- Test: `cmd/vipo-server/main_test.go:46-48`

- [ ] **Step 1: Update the failing test expectations**

In `cmd/vipo-server/main_test.go`, change the table rows:

```go
		{"defaults", false, false, false, "", slog.LevelInfo, false},
		{"debug flag only", true, true, false, "", slog.LevelDebug, false},
		{"debug flag false", true, false, false, "", slog.LevelInfo, false},
```

(`{"defaults"}` and `{"debug flag false"}` change `slog.LevelWarn` → `slog.LevelInfo`; other rows unchanged.)

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./cmd/vipo-server/ -run TestResolveLogLevel -v`
Expected: FAIL — `resolveLogLevel` still returns Warn for defaults.

- [ ] **Step 3: Update flag defaults and resolveLogLevel**

In `cmd/vipo-server/main.go`, both flag definitions (`serve` at line 77, `migrate` at line 117):

```go
	cmd.Flags().String("log-level", "info", "Log level (debug|info|warn|error)")
```

In `resolveLogLevel`, `--debug=false` with no `--log-level` now falls through to the same default as no flags at all — one consistent default. Replace lines 128–137:

```go
	if debugChanged {
		if debug {
			return slog.LevelDebug, nil
		}
		return slog.LevelInfo, nil
	}
	value := "info"
	if levelChanged {
		value = lvl
	}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./cmd/vipo-server/ -v`
Expected: PASS, including `TestResolveLogLevel` and `TestMigrateSubcommand`.

- [ ] **Step 5: Commit with caveman-commit**

```
feat(cli): default log level should be info

Access lines are now severity-classified; info default makes
successful requests visible out of the box.
```

Commit sequence from `core-commands` (mktemp → Read → Write → `jj describe --stdin < path && rm path && jj new`).

---

### Task 3: Anti-leak coverage at the new default

**Files:**
- Modify: `internal/app/logging_test.go:105-125` (the "warn default hides bodies but keeps metadata" subtest of `TestMiddlewareBodiesAtDebugOnly`)

- [ ] **Step 1: Rewrite the default-level anti-leak test**

The subtest named `warn default hides bodies but keeps metadata` currently sets `Level: slog.LevelWarn`. The new default is Info; show that at Info (the shipped default) the access line appears and bodies do not. Replace the subtest:

```go
	t.Run("info default shows access line, hides bodies", func(t *testing.T) {
		var buf bytes.Buffer
		prev := slog.Default()
		slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo})))
		defer slog.SetDefault(prev)

		next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(respPayload))
		})
		req := httptest.NewRequest(http.MethodPost, "/notes", strings.NewReader(reqPayload))
		rec := httptest.NewRecorder()
		LoggingMiddleware(next).ServeHTTP(rec, req)

		out := buf.String()
		if !strings.Contains(out, `msg="http access"`) || !strings.Contains(out, `level=INFO`) {
			t.Errorf("info: access line missing, got:\n%s", out)
		}
		if strings.Contains(out, strconv.Quote(reqPayload)) || strings.Contains(out, strconv.Quote(respPayload)) {
			t.Errorf("info: body content leaked, got:\n%s", out)
		}
	})
```

Also add a warn-default sibling right after it to keep proving noise-silencing works:

```go
	t.Run("warn default silences 2xx access line", func(t *testing.T) {
		var buf bytes.Buffer
		prev := slog.Default()
		slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})))
		defer slog.SetDefault(prev)

		next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusCreated)
		})
		req := httptest.NewRequest(http.MethodGet, "/notes", nil)
		rec := httptest.NewRecorder()
		LoggingMiddleware(next).ServeHTTP(rec, req)

		if out := buf.String(); strings.Contains(out, `msg="http access"`) {
			t.Errorf("warn: 2xx access line should be filtered, got:\n%s", out)
		}
	})
```

- [ ] **Step 2: Run the full test suite**

Run: `go test ./...` and `go vet ./...`
Expected: all PASS, vet clean. The e2e test at `internal/app/e2e_test.go:534` sets Debug explicitly, so it is unaffected.

- [ ] **Step 3: Commit with caveman-commit**

```
test(app): cover anti-leak at info default

Info is the new shipped default; assert bodies stay Debug-only
and warn still silences 2xx lines.
```

Commit sequence from `core-commands` (mktemp → Read → Write → `jj describe --stdin < path && rm path && jj new`).
