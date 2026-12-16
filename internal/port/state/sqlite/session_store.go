package sqlite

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

type sessionStore struct {
	db *sql.DB
}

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
