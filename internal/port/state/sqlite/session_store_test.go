package sqlite

import (
	"context"
	"errors"
	"testing"
	"time"

	adaptLog "github.com/4sp1/vipo-go/internal/adapter/state/log"
	adaptTimer "github.com/4sp1/vipo-go/internal/adapter/state/timer"
	domlog "github.com/4sp1/vipo-go/internal/domain/state/log"
	domtimer "github.com/4sp1/vipo-go/internal/domain/timer"
)

func ptrOf[T any](v T) *T { return &v }

func setupSessionTestDB(t *testing.T) *DB {
	t.Helper()
	db, err := New(t.TempDir() + "/sessions.db")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := db.Migrate(context.Background()); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestSessionStoreSnapshotIdleSeed(t *testing.T) {
	db := setupSessionTestDB(t)
	store := db.SessionStore()

	f, err := store.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if f.Status != domtimer.StatusIdle || f.Duration != 0 || len(f.Pauses) != 0 {
		t.Fatalf("facts = %+v, want idle zero facts", f)
	}
	if !f.StartedAt.IsZero() || !f.LastChange.IsZero() {
		t.Fatalf("started/last change = (%v %v), want zero", f.StartedAt, f.LastChange)
	}
}

func TestSessionStoreSnapshotRoundTrip(t *testing.T) {
	db := setupSessionTestDB(t)
	store := db.SessionStore()
	ctx := context.Background()

	start := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC).Truncate(time.Second)
	resume := start.Add(9 * time.Minute)
	want := domtimer.Facts{
		Status:    domtimer.StatusRunning,
		StartedAt: start,
		Duration:  25 * time.Minute,
		Pauses: []domtimer.PauseInterval{
			{PausedAt: start.Add(2 * time.Minute), ResumedAt: resume},
		},
		LastChange: resume,
	}
	if err := store.Commit(ctx, domtimer.Facts{StartedAt: start}, want, nil); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	got, err := store.Snapshot(ctx)
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if got.Status != want.Status || !got.StartedAt.Equal(want.StartedAt) || got.Duration != want.Duration {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if len(got.Pauses) != 1 || !got.Pauses[0].PausedAt.Equal(want.Pauses[0].PausedAt) ||
		!got.Pauses[0].ResumedAt.Equal(want.Pauses[0].ResumedAt) {
		t.Fatalf("pauses = %+v, want %+v", got.Pauses, want.Pauses)
	}
	if !got.LastChange.Equal(want.LastChange) {
		t.Fatalf("last change = %v, want %v", got.LastChange, want.LastChange)
	}
}

func TestSessionStoreCommitCASMirrorsEvents(t *testing.T) {
	db := setupSessionTestDB(t)
	store := db.SessionStore()
	logs := db.EventLog()
	ctx := context.Background()

	start := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC).Truncate(time.Second)
	idle := domtimer.Facts{StartedAt: start}
	next := domtimer.Facts{
		Status:     domtimer.StatusRunning,
		StartedAt:  start,
		Duration:   25 * time.Minute,
		LastChange: start,
	}
	events := []domtimer.Event{{Kind: domtimer.EventStarted, At: start}}

	if err := store.Commit(ctx, idle, next, events); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	got, err := store.Snapshot(ctx)
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if got.Status != domtimer.StatusRunning {
		t.Fatalf("status = %d", got.Status)
	}

	list, err := logs.ListEntries(ctx, adaptLog.ListParams{
		Action: ptrOf(domlog.ActionSessionStarted),
		Limit:  10,
	})
	if err != nil {
		t.Fatalf("ListEntries: %v", err)
	}
	if list.Total != 1 || len(list.Entries) != 1 {
		t.Fatalf("mirrored entries = (%d %d), want one", list.Total, len(list.Entries))
	}
	e := list.Entries[0]
	if !e.Timestamp.Equal(start) {
		t.Fatalf("mirror timestamp = %v, want logical %v", e.Timestamp, start)
	}
	if e.Payload["tallied"] != false {
		t.Fatalf("payload = %+v", e.Payload)
	}
	if _, ok := e.Payload["announced_end"]; !ok {
		t.Fatal("payload must be the fact tuple with announced_end")
	}
	if e.Session != domlog.SessionWork {
		t.Fatalf("mirror session = %d, want SessionWork", e.Session)
	}
}

func TestSessionStoreCommitCASRejectsStale(t *testing.T) {
	db := setupSessionTestDB(t)
	store := db.SessionStore()
	ctx := context.Background()

	start := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC).Truncate(time.Second)
	idle := domtimer.Facts{StartedAt: start}
	running := domtimer.Facts{
		Status:     domtimer.StatusRunning,
		StartedAt:  start,
		Duration:   25 * time.Minute,
		LastChange: start,
	}
	if err := store.Commit(ctx, idle, running, nil); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	stale := domtimer.Facts{StartedAt: start}
	err := store.Commit(ctx, stale,
		domtimer.Facts{Status: domtimer.StatusRunning, StartedAt: start, LastChange: start},
		nil)
	if !errors.Is(err, adaptTimer.ErrCompareFailed) {
		t.Fatalf("err = %v, want ErrCompareFailed", err)
	}
}
